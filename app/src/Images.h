#pragma once

#include <QQuickImageProvider>

// image://icon/<name>/<rrggbb>: a bundled outline icon in one colour.
class Icons : public QQuickImageProvider
{
public:
    Icons() : QQuickImageProvider(Image) {}
    QImage requestImage(const QString &id, QSize *size, const QSize &requested) override;
};

// image://picture/<attachment ID>: an opened attachment, held in memory only.
class Pictures : public QQuickImageProvider
{
public:
    Pictures() : QQuickImageProvider(Image) {}
    QImage requestImage(const QString &id, QSize *size, const QSize &requested) override;
    // Decodes a bitmap format. False for anything else, SVG included.
    static bool put(const QString &id, const QByteArray &data);
    static void clear();
};
