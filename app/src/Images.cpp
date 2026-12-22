#include "Images.h"

#include <QBuffer>
#include <QCache>
#include <QFile>
#include <QImageReader>
#include <QMutex>
#include <QPainter>
#include <QRegularExpression>
#include <QSvgRenderer>

QImage Icons::requestImage(const QString &id, QSize *size, const QSize &requested)
{
    const QSize out = requested.isValid() && !requested.isEmpty() ? requested.boundedTo(QSize(512, 512)) : QSize(24, 24);
    if (size)
        *size = out;
    QImage image(out, QImage::Format_ARGB32_Premultiplied);
    image.fill(Qt::transparent);
    static const QRegularExpression pattern(QStringLiteral("^([a-z-]+)/([0-9a-f]{6})$"));
    const auto match = pattern.match(id);
    const QString path = QStringLiteral(":/icons/%1.svg").arg(match.captured(1));
    if (!match.hasMatch() || !QFile::exists(path)) {
        qWarning("no icon %s", qPrintable(id));
        return image;
    }
    QSvgRenderer svg(path);
    QPainter painter(&image);
    painter.setRenderHint(QPainter::Antialiasing);
    svg.render(&painter, QRectF(QPointF(), QSizeF(out)));
    painter.setCompositionMode(QPainter::CompositionMode_SourceIn);
    painter.fillRect(image.rect(), QColor(QLatin1Char('#') + match.captured(2)));
    return image;
}

static QMutex s_lock;
static QCache<QString, QImage> s_pictures(128 * 1024); // KiB

bool Pictures::put(const QString &id, const QByteArray &data)
{
    static const QList<QByteArray> formats{"png", "jpeg", "jpg", "gif", "webp", "bmp"};
    QBuffer buffer;
    buffer.setData(data);
    buffer.open(QIODevice::ReadOnly);
    QImageReader reader(&buffer);
    reader.setAutoTransform(true);
    const QSize full = reader.size();
    if (!formats.contains(reader.format()) || !full.isValid() || qint64(full.width()) * full.height() > 100'000'000)
        return false;
    if (full.width() > 2048 || full.height() > 2048)
        reader.setScaledSize(full.scaled(2048, 2048, Qt::KeepAspectRatio));
    QImage image = reader.read();
    if (image.isNull())
        return false;
    const QMutexLocker lock(&s_lock);
    const qsizetype cost = image.sizeInBytes() / 1024 + 1;
    s_pictures.insert(id, new QImage(std::move(image)), cost);
    return true;
}

void Pictures::clear()
{
    const QMutexLocker lock(&s_lock);
    s_pictures.clear();
}

QImage Pictures::requestImage(const QString &id, QSize *size, const QSize &requested)
{
    const QMutexLocker lock(&s_lock);
    const QImage *found = s_pictures.object(id);
    QImage image = found ? *found : QImage(1, 1, QImage::Format_ARGB32);
    if (!found)
        image.fill(Qt::transparent);
    if (size)
        *size = image.size();
    return requested.width() > 0 && requested.width() < image.width() ? image.scaledToWidth(requested.width(), Qt::SmoothTransformation) : image;
}
