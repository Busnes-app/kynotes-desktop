#pragma once

#include <QQmlEngine>
#include <QQuickPaintedItem>
#include <QVariantList>

// Draws a page's ink strokes, and the one being drawn.
class InkItem : public QQuickPaintedItem
{
    Q_OBJECT
    QML_ELEMENT
    Q_PROPERTY(QVariantList strokes READ strokes WRITE setStrokes NOTIFY strokesChanged)
    // Colour name -> colour, from Theme.inkColour().
    Q_PROPERTY(QVariantMap colours READ colours WRITE setColours NOTIFY coloursChanged)
    Q_PROPERTY(qreal zoom READ zoom WRITE setZoom NOTIFY zoomChanged)
    // The page point at the item's top left: the item covers the view, not the whole page.
    Q_PROPERTY(QPointF origin READ origin WRITE setOrigin NOTIFY originChanged)
    // How far the strokes reach, in page pixels.
    Q_PROPERTY(QSizeF extent READ extent NOTIFY strokesChanged)

public:
    explicit InkItem(QQuickItem *parent = nullptr);
    void paint(QPainter *painter) override;

    QVariantList strokes() const { return m_source; }
    void setStrokes(const QVariantList &strokes);
    QVariantMap colours() const { return m_colours; }
    void setColours(const QVariantMap &colours);
    qreal zoom() const { return m_zoom; }
    void setZoom(qreal zoom);
    QPointF origin() const { return m_origin; }
    void setOrigin(const QPointF &origin);
    QSizeF extent() const { return m_extent; }

    // The live stroke. Points are page pixels, pressure is 0 to 1.
    Q_INVOKABLE void begin(const QString &tool, const QString &colour, qreal size, qreal x, qreal y, qreal pressure);
    Q_INVOKABLE void extend(qreal x, qreal y, qreal pressure);
    // Ends the live stroke and returns it for the core, keeping it on screen until strokes change.
    Q_INVOKABLE QVariantMap finish();
    Q_INVOKABLE void cancel();
    // IDs of the strokes within radius of a point.
    Q_INVOKABLE QStringList at(qreal x, qreal y, qreal radius) const;

Q_SIGNALS:
    void strokesChanged();
    void coloursChanged();
    void zoomChanged();
    void originChanged();

private:
    struct Stroke {
        QString id, tool, colour;
        qreal size = 4;
        QList<QPointF> points;
        QList<qreal> pressure;
    };
    void draw(QPainter *painter, const Stroke &s) const;

    QVariantList m_source;
    QList<Stroke> m_strokes;
    Stroke m_live;
    QVariantMap m_colours;
    qreal m_zoom = 1;
    QPointF m_origin;
    QSizeF m_extent;
};
