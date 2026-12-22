#include "Setup.h"

#include "Brand.h"
#include "Images.h"

#include <KLocalizedQmlContext>
#include <KLocalizedString>
#include <QFontDatabase>
#include <QGuiApplication>
#include <QIcon>
#include <QQmlEngine>
#include <QQuickStyle>

void setUpApplication()
{
    // The organisation domain and application name make the D-Bus name com.kysecurity.notes and
    // the settings path. They never change with the brand.
    QCoreApplication::setOrganizationDomain(QStringLiteral("kysecurity.com"));
    QCoreApplication::setOrganizationName(QStringLiteral(KY_APP_ID));
    QCoreApplication::setApplicationName(QStringLiteral("notes"));
    QCoreApplication::setApplicationVersion(QStringLiteral(KY_VERSION));
    QGuiApplication::setApplicationDisplayName(QStringLiteral(KY_NAME));
    QGuiApplication::setDesktopFileName(QStringLiteral(KY_APP_ID));
    QGuiApplication::setWindowIcon(QIcon(QStringLiteral(":/artwork/app.png")));
    KLocalizedString::setApplicationDomain(KY_APP_ID);
    if (QFontDatabase::addApplicationFont(QStringLiteral(":/fonts/SpaceGrotesk-VariableFont_wght.ttf")) < 0)
        qWarning("Space Grotesk did not load");
    QQuickStyle::setStyle(QStringLiteral("Basic"));
}

void setUpEngine(QQmlEngine *engine)
{
    KLocalization::setupLocalizedContext(engine);
    engine->addImageProvider(QStringLiteral("icon"), new Icons);
    engine->addImageProvider(QStringLiteral("picture"), new Pictures);
}
