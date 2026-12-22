#include "Brand.h"
#include "Core.h"
#include "Images.h"
#include "Setup.h"

#include <KDBusService>
#include <KLocalizedQmlContext>
#include <KLocalizedString>
#include <QGuiApplication>
#include <QQmlApplicationEngine>
#include <QQuickWindow>

int main(int argc, char *argv[])
{
    QGuiApplication app(argc, argv);
    setUpApplication();

    // One window per user: a second launch raises the first.
    KDBusService service(KDBusService::Unique);

    Core::instance()->start();
    QObject::connect(&app, &QGuiApplication::aboutToQuit, Core::instance(), &Core::stop);

    QQmlApplicationEngine engine;
    setUpEngine(&engine);
    QObject::connect(&engine, &QQmlApplicationEngine::objectCreationFailed, &app, [] { QCoreApplication::exit(1); }, Qt::QueuedConnection);
    engine.loadFromModule("com.kysecurity.notes", "Main");

    QObject::connect(&service, &KDBusService::activateRequested, &engine, [&engine] {
        const auto roots = engine.rootObjects();
        auto *window = roots.isEmpty() ? nullptr : qobject_cast<QQuickWindow *>(roots.constFirst());
        if (!window)
            return;
        window->setWindowStates(window->windowStates() & ~Qt::WindowMinimized);
        window->show();
        window->raise();
        window->requestActivate();
    });
    return app.exec();
}
