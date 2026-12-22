#pragma once

#include <QColor>
#include <QFont>
#include <QObject>
#include <QQmlEngine>
#include <QSettings>

// The suite's colours, copied from ky-ui (src/themes.js, src/tokens.css), and this window's
// choice among them. ky-ui is the source of truth: change it there first.
class Theme : public QObject
{
    Q_OBJECT
    QML_ELEMENT
    QML_SINGLETON
#define COLOUR(name) Q_PROPERTY(QColor name READ name NOTIFY changed)
    COLOUR(bg)
    COLOUR(panel)
    COLOUR(panelHover)
    COLOUR(ink)
    COLOUR(inkStrong)
    COLOUR(inkMuted)
    COLOUR(accent)
    COLOUR(accentSoft)
    COLOUR(line)
    COLOUR(fieldBorder)
    COLOUR(sidebar)
    COLOUR(buttonText)
    COLOUR(danger)
    COLOUR(success)
    COLOUR(warning)
#undef COLOUR
    Q_PROPERTY(bool dark READ dark NOTIFY changed)
    Q_PROPERTY(QString pair READ pair WRITE setPair NOTIFY changed)
    Q_PROPERTY(QString mode READ mode WRITE setMode NOTIFY changed)
    Q_PROPERTY(QVariantList pairs READ pairs CONSTANT)
    Q_PROPERTY(qreal scale READ scale NOTIFY scaleChanged)
    Q_PROPERTY(QString sans READ sans CONSTANT)
    Q_PROPERTY(QString mono READ mono CONSTANT)
    Q_PROPERTY(QString brand READ brand CONSTANT)
    Q_PROPERTY(QString appName READ appName CONSTANT)
    Q_PROPERTY(QString accountName READ accountName CONSTANT)
    Q_PROPERTY(QString version READ version CONSTANT)
    Q_PROPERTY(QString operatorLine READ operatorLine CONSTANT)
    Q_PROPERTY(QString eulaUrl READ eulaUrl CONSTANT)
    Q_PROPERTY(QString privacyUrl READ privacyUrl CONSTANT)

public:
    explicit Theme(QObject *parent = nullptr);

    QColor bg() const { return hex(0); }
    QColor panel() const { return hex(1); }
    QColor ink() const { return hex(2); }
    QColor inkStrong() const { return hex(3); }
    QColor accent() const { return hex(4); }
    QColor accentSoft() const { return hex(5); }
    QColor line() const { return hex(6); }
    QColor sidebar() const { return hex(7); }
    QColor buttonText() const { return hex(8); }
    QColor panelHover() const;
    QColor inkMuted() const;
    QColor fieldBorder() const;
    QColor danger() const;
    QColor success() const;
    QColor warning() const;

    bool dark() const;
    QString pair() const;
    void setPair(const QString &id);
    QString mode() const;
    void setMode(const QString &mode);
    // The pairs this build offers: [{id, name}].
    QVariantList pairs() const;

    qreal scale() const;
    QString sans() const;
    QString mono() const;
    QString brand() const;
    QString appName() const;
    QString accountName() const;
    QString version() const;
    QString operatorLine() const;
    QString eulaUrl() const;
    QString privacyUrl() const;

    // A length that follows the user's font size.
    Q_INVOKABLE int px(qreal at100) const { return qRound(at100 * scale()); }
    // A section's colour (web styles.css --section-*), and ink's.
    Q_INVOKABLE QColor section(const QString &name) const;
    Q_INVOKABLE QString icon(const QString &name, const QColor &colour) const;

Q_SIGNALS:
    void changed();
    void scaleChanged();

protected:
    bool eventFilter(QObject *watched, QEvent *event) override;

private:
    QColor hex(int column) const;
    QSettings m_settings;
};
