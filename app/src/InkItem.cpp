#include "InkItem.h"

#include <QLineF>
#include <QPainter>
#include <QPainterPath>

InkItem::InkItem(QQuickItem *parent)
    : QQuickPaintedItem(parent)
{
    setAntialiasing(true);
}

void InkItem::setStrokes(const QVariantList &strokes)
{
    m_source = strokes;
    m_strokes.clear();
    m_live = {};
    qreal right = 0, bottom = 0;
    for (const QVariant &v : strokes) {
        const QVariantMap map = v.toMap();
        Stroke s{map.value(QStringLiteral("id")).toString(), map.value(QStringLiteral("tool")).toString(),
                 map.value(QStringLiteral("color")).toString(), map.value(QStringLiteral("size")).toDouble(), {}, {}};
        const QVariantList flat = map.value(QStringLiteral("points")).toList();
        for (qsizetype i = 0; i + 2 < flat.size(); i += 3) {
            s.points.append({flat[i].toDouble(), flat[i + 1].toDouble()});
            s.pressure.append(flat[i + 2].toDouble());
            right = qMax(right, s.points.last().x() + s.size);
            bottom = qMax(bottom, s.points.last().y() + s.size);
        }
        m_strokes.append(s);
    }
    m_extent = {right, bottom};
    Q_EMIT strokesChanged();
    update();
}

void InkItem::setColours(const QVariantMap &colours)
{
    m_colours = colours;
    Q_EMIT coloursChanged();
    update();
}

void InkItem::setZoom(qreal zoom)
{
    m_zoom = zoom;
    Q_EMIT zoomChanged();
    update();
}

void InkItem::setOrigin(const QPointF &origin)
{
    m_origin = origin;
    Q_EMIT originChanged();
    update();
}

void InkItem::paint(QPainter *painter)
{
    painter->scale(m_zoom, m_zoom);
    painter->translate(-m_origin);
    for (const Stroke &s : std::as_const(m_strokes))
        draw(painter, s);
    if (!m_live.points.isEmpty())
        draw(painter, m_live);
}

void InkItem::draw(QPainter *painter, const Stroke &s) const
{
    QColor colour = m_colours.value(s.colour, m_colours.value(QStringLiteral("ink"))).value<QColor>();
    if (s.points.isEmpty())
        return;
    if (s.tool == QLatin1String("highlighter")) {
        // One path, so that a stroke crossing itself does not get darker.
        colour.setAlphaF(0.35f);
        QPainterPath path(s.points.first());
        for (const QPointF &p : s.points)
            path.lineTo(p);
        if (s.points.size() == 1)
            path.lineTo(s.points.first() + QPointF(0.1, 0));
        painter->setPen(QPen(colour, s.size, Qt::SolidLine, Qt::RoundCap, Qt::RoundJoin));
        painter->setBrush(Qt::NoBrush);
        painter->drawPath(path);
        return;
    }
    // Width follows pressure as in the web editor: thinning 0.6 around the nominal size.
    const auto width = [&s](qreal pressure) { return s.size * (0.4 + 1.2 * pressure); };
    if (s.points.size() == 1) {
        painter->setPen(Qt::NoPen);
        painter->setBrush(colour);
        const qreal r = width(s.pressure.first()) / 2;
        painter->drawEllipse(s.points.first(), r, r);
        return;
    }
    for (qsizetype i = 1; i < s.points.size(); ++i) {
        painter->setPen(QPen(colour, width((s.pressure[i - 1] + s.pressure[i]) / 2), Qt::SolidLine, Qt::RoundCap));
        painter->drawLine(s.points[i - 1], s.points[i]);
    }
}

void InkItem::begin(const QString &tool, const QString &colour, qreal size, qreal x, qreal y, qreal pressure)
{
    m_live = {{}, tool, colour, size, {{x, y}}, {pressure}};
    update();
}

void InkItem::extend(qreal x, qreal y, qreal pressure)
{
    if (m_live.points.isEmpty() || QLineF(m_live.points.last(), {x, y}).length() < 0.7)
        return;
    m_live.points.append({x, y});
    m_live.pressure.append(pressure);
    update();
}

QVariantMap InkItem::finish()
{
    QVariantList flat;
    for (qsizetype i = 0; i < m_live.points.size(); ++i)
        flat << m_live.points[i].x() << m_live.points[i].y() << m_live.pressure[i];
    return {{QStringLiteral("tool"), m_live.tool}, {QStringLiteral("color"), m_live.colour}, {QStringLiteral("size"), m_live.size}, {QStringLiteral("points"), flat}};
}

void InkItem::cancel()
{
    m_live = {};
    update();
}

QStringList InkItem::at(qreal x, qreal y, qreal radius) const
{
    QStringList out;
    const QPointF p(x, y);
    for (const Stroke &s : m_strokes) {
        const qreal reach = radius + s.size / 2;
        for (qsizetype i = 0; i < s.points.size(); ++i) {
            const QPointF a = s.points[qMax<qsizetype>(i - 1, 0)], b = s.points[i], step = b - a;
            const qreal length = QPointF::dotProduct(step, step);
            const qreal t = length > 0 ? qBound(0.0, QPointF::dotProduct(p - a, step) / length, 1.0) : 0;
            if (QLineF(p, a + t * step).length() <= reach) {
                out << s.id;
                break;
            }
        }
    }
    return out;
}
