#include "Theme.h"

#include "Brand.h"

#include <QEvent>
#include <QFontDatabase>
#include <QGuiApplication>
#include <QPalette>
#include <QStyleHints>
#include <array>

namespace
{
struct Half {
    std::array<const char *, 9> colours; // bg panel ink inkStrong accent accentSoft line sidebar buttonText
    const char *danger = nullptr;
    const char *success = nullptr;
    const char *panelHover = nullptr;
    const char *inkMuted = nullptr;
};
struct Pair {
    const char *id;
    const char *name;
    const char *brand; // nullptr: every build
    Half light, dark;
};

// #AARRGGBB where ky-ui uses rgba(): busnes lines are 22% and 24%, nord's soft accent 20%.
const std::array<Pair, 7> kPairs{{
    {"busnes-pair", "Busnes", "ky",
     {{"#f8f6f0", "#ffffff", "#566461", "#182326", "#bf3f18", "#fbf0ec", "#38182326", "#f2efe7", "#ffffff"}, nullptr, nullptr, "#f2efe7", "#566461"},
     {{"#182326", "#1f2b2e", "#b3bcb8", "#f2efe8", "#f5865f", "#2b2622", "#3df2efe8", "#1f2b2e", "#182326"}, nullptr, nullptr, "#2b383a", "#b3bcb8"}},
    {"heather-pair", "Heather", "krotri",
     {{"#f3f4f7", "#ffffff", "#4c5061", "#1b1e2b", "#5b4482", "#ece8f5", "#c8cbd6", "#e9ebf0", "#ffffff"}},
     {{"#1e212b", "#282c38", "#bcc1d4", "#eff1f7", "#baa6e3", "#35314a", "#43485c", "#232632", "#1e212b"}}},
    {"matter-pair", "Matter", nullptr,
     {{"#f5efe5", "#fff8ee", "#4c3d32", "#2d1f15", "#805a39", "#e2d0b8", "#d4c7b5", "#ede2d2", "#ffffff"}},
     {{"#1d1b19", "#292725", "#cfc6bb", "#f0e9df", "#c29a72", "#49392c", "#45403a", "#25221f", "#24170f"}}},
    {"keystone-pair", "Keystone", nullptr,
     {{"#f4f4f9", "#ffffff", "#4b4d63", "#181926", "#4c42b3", "#eae8fa", "#cacad9", "#ececf4", "#ffffff"}},
     {{"#13141f", "#1c1e2e", "#b5b8cf", "#eff0fa", "#a59eff", "#28284a", "#383a54", "#171927", "#13141f"}}},
    {"forest-pair", "Forest", nullptr,
     {{"#f3f6ef", "#fcfdf9", "#435342", "#203322", "#4b6b37", "#e2ebda", "#c5d0bc", "#e8eee1", "#ffffff"}, nullptr, "#00737a"},
     {{"#142018", "#1f2f24", "#c7dbc7", "#e3f0df", "#8faa74", "#3a5837", "#4f694f", "#18261c", "#12200f"}, nullptr, "#6ee0d0"}},
    {"damson-pair", "Damson", nullptr,
     {{"#f5f4f6", "#ffffff", "#504b57", "#1f1b24", "#882c5b", "#f6e5ee", "#cfc9d4", "#eceaef", "#ffffff"}, "#bd2315"},
     {{"#1d1d26", "#272733", "#c2bfd0", "#f2f0f7", "#e391c2", "#412a3b", "#454457", "#22222c", "#1d1d26"}, "#ff9173"}},
    {"nord-pair", "Nord", nullptr,
     {{"#eceff4", "#ffffff", "#4c566a", "#2e3440", "#4a6a94", "#dbe4ef", "#c5cdd9", "#e5e9f0", "#ffffff"}},
     {{"#2e3440", "#3b4252", "#d8dee9", "#eceff4", "#88c0d0", "#3388c0d0", "#4c566a", "#3b4252", "#0d0f14"}, "#ecc4c8", "#bcd4aa", "#434c5e"}},
}};

bool offered(const Pair &p)
{
    return !p.brand || qstrcmp(p.brand, KY_BRAND_ID) == 0;
}

const Pair &pairFor(QStringView id)
{
    const Pair *fallback = &kPairs[0];
    for (const Pair &p : kPairs) {
        if (!offered(p))
            continue;
        if (id == QLatin1String(p.id))
            return p;
        if (p.brand)
            fallback = &p; // the build's own pair, also for retired IDs
    }
    return *fallback;
}

// CSS color-mix(in srgb, a share, b).
QColor mix(const QColor &a, const QColor &b, float share)
{
    return QColor::fromRgbF(a.redF() * share + b.redF() * (1 - share), a.greenF() * share + b.greenF() * (1 - share),
                            a.blueF() * share + b.blueF() * (1 - share));
}

QColor rgb(const char *text)
{
    return QColor(QLatin1String(text));
}
}

Theme::Theme(QObject *parent)
    : QObject(parent)
{
    connect(QGuiApplication::styleHints(), &QStyleHints::colorSchemeChanged, this, &Theme::changed);
    qApp->installEventFilter(this);
}

bool Theme::eventFilter(QObject *watched, QEvent *event)
{
    if (watched == qApp && event->type() == QEvent::ApplicationFontChange)
        Q_EMIT scaleChanged();
    return QObject::eventFilter(watched, event);
}

static const Half &half(const Theme *t)
{
    const Pair &p = pairFor(t->pair());
    return t->dark() ? p.dark : p.light;
}

QColor Theme::hex(int column) const
{
    return rgb(half(this).colours[size_t(column)]);
}

QColor Theme::panelHover() const
{
    const char *own = half(this).panelHover;
    return own ? rgb(own) : mix(panel(), inkStrong(), 0.93f);
}

QColor Theme::inkMuted() const
{
    const char *own = half(this).inkMuted;
    return own ? rgb(own) : mix(ink(), panel(), 0.90f);
}

QColor Theme::fieldBorder() const
{
    return mix(inkStrong(), bg(), 0.60f);
}

QColor Theme::danger() const
{
    const char *own = half(this).danger;
    return rgb(own ? own : dark() ? "#ff8fb1" : "#a8174e");
}

QColor Theme::success() const
{
    const char *own = half(this).success;
    return rgb(own ? own : dark() ? "#86efac" : "#267442");
}

QColor Theme::warning() const
{
    return rgb(dark() ? "#ffd25e" : "#7a5f00");
}

bool Theme::dark() const
{
    const QString chosen = mode();
    if (chosen != QLatin1String("system"))
        return chosen == QLatin1String("dark");
    switch (QGuiApplication::styleHints()->colorScheme()) {
    case Qt::ColorScheme::Dark:
        return true;
    case Qt::ColorScheme::Light:
        return false;
    default:
        return QGuiApplication::palette().color(QPalette::Window).lightness() < 128;
    }
}

QString Theme::pair() const
{
    return QLatin1String(pairFor(m_settings.value(QStringLiteral("theme/pair")).toString()).id);
}

void Theme::setPair(const QString &id)
{
    m_settings.setValue(QStringLiteral("theme/pair"), id);
    Q_EMIT changed();
}

QString Theme::mode() const
{
    const QString saved = m_settings.value(QStringLiteral("theme/mode")).toString();
    return saved == QLatin1String("light") || saved == QLatin1String("dark") ? saved : QStringLiteral("system");
}

void Theme::setMode(const QString &mode)
{
    m_settings.setValue(QStringLiteral("theme/mode"), mode);
    Q_EMIT changed();
}

QVariantList Theme::pairs() const
{
    QVariantList out;
    for (const Pair &p : kPairs) {
        if (offered(p))
            out.append(QVariantMap{{QStringLiteral("id"), QLatin1String(p.id)}, {QStringLiteral("name"), QLatin1String(p.name)}});
    }
    return out;
}

qreal Theme::scale() const
{
    const qreal points = QGuiApplication::font().pointSizeF();
    return points > 0 ? qBound(0.8, points / 10.0, 2.0) : 1.0;
}

QString Theme::sans() const { return QStringLiteral("Space Grotesk"); }
QString Theme::mono() const { return QFontDatabase::systemFont(QFontDatabase::FixedFont).family(); }
QString Theme::brand() const { return QStringLiteral(KY_BRAND_ID); }
QString Theme::appName() const { return QStringLiteral(KY_NAME); }
QString Theme::accountName() const { return QStringLiteral(KY_ACCOUNT); }
QString Theme::version() const { return QStringLiteral(KY_VERSION); }
QString Theme::operatorLine() const { return QStringLiteral(KY_OPERATOR_LINE); }
QString Theme::eulaUrl() const { return QStringLiteral(KY_EULA_URL); }
QString Theme::privacyUrl() const { return QStringLiteral(KY_PRIVACY_URL); }

QColor Theme::section(const QString &name) const
{
    static const QHash<QString, QColor> colours{
        {QStringLiteral("orange"), rgb("#d9822b")}, {QStringLiteral("blue"), rgb("#3f7cc4")}, {QStringLiteral("green"), rgb("#4f9a5a")},
        {QStringLiteral("purple"), rgb("#8a63c4")}, {QStringLiteral("red"), rgb("#c4523f")},  {QStringLiteral("teal"), rgb("#2f9a95")},
        {QStringLiteral("yellow"), rgb("#c9a227")}};
    return colours.value(name, rgb("#8a877d"));
}

QString Theme::icon(const QString &name, const QColor &colour) const
{
    return QStringLiteral("image://icon/%1/%2").arg(name, colour.name(QColor::HexRgb).mid(1));
}
