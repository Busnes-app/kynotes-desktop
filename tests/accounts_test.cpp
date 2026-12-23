// Account A fills every part of the window, then ends; account B follows. Nothing of A may be left:
// not on screen, not in a hidden control, not on the clipboard, not in an answer that comes late.
#include "Core.h"
#include "Images.h"
#include "Setup.h"

#include <QClipboard>
#include <QDir>
#include <QGuiApplication>
#include <QJsonDocument>
#include <QQmlApplicationEngine>
#include <QQuickItem>
#include <QQuickWindow>
#include <QSettings>
#include <QStandardPaths>
#include <QtTest>

using namespace Qt::StringLiterals;

class AccountsTest : public QObject
{
    Q_OBJECT
    std::unique_ptr<QQmlApplicationEngine> m_engine;
    QQuickWindow *m_window = nullptr;

    QJSValue object(std::initializer_list<std::pair<QString, QString>> pairs)
    {
        QJSValue o = m_engine->newObject();
        for (const auto &[key, value] : pairs)
            o.setProperty(key, value);
        return o;
    }
    void tell(const char *method, const QString &name) { Core::instance()->call(QLatin1String(method), object({{u"name"_s, name}})); }

    template<typename Match> static QQuickItem *search(QQuickItem *from, const Match &match)
    {
        if (!from->isVisible())
            return nullptr;
        if (match(from))
            return from;
        for (QQuickItem *child : from->childItems())
            if (QQuickItem *found = search(child, match))
                return found;
        return nullptr;
    }
    template<typename Match> bool press(const Match &match, Qt::MouseButton button = Qt::LeftButton)
    {
        QQuickItem *item = nullptr;
        if (!QTest::qWaitFor([&] { return (item = search(m_window->contentItem(), match)) != nullptr; }, 5000))
            return false;
        QTest::qWait(60); // menus and dialogs settle
        QTest::mouseClick(m_window, button, {}, item->mapToScene(QPointF(item->width() / 2, item->height() / 2)).toPoint());
        QTest::qWait(60);
        return true;
    }
    bool tap(const char *name) { return press([&](QQuickItem *i) { return i->objectName() == QLatin1String(name); }); }
    bool tapText(const QString &text) { return press([&](QQuickItem *i) { return i->inherits("QQuickAbstractButton") && i->property("text").toString() == text; }); }
    // The button's accessible name: icon buttons have no text.
    bool tapLabel(const QString &text) { return press([&](QQuickItem *i) { return i->inherits("QQuickAbstractButton") && i->property("label").toString() == text; }); }
    void escape() { QTest::keyClick(m_window, Qt::Key_Escape); QTest::qWait(60); }

    static QString words(const QVariant &value)
    {
        QVariant v = value;
        if (v.metaType() == QMetaType::fromType<QJSValue>()) {
            const QJSValue js = v.value<QJSValue>();
            if (js.isCallable() || js.isQObject())
                return {};
            v = js.toVariant();
        }
        switch (v.typeId()) {
        case QMetaType::QString: return v.toString();
        case QMetaType::QUrl: return v.toUrl().toString();
        case QMetaType::QStringList:
        case QMetaType::QVariantList:
        case QMetaType::QVariantMap: return QString::fromUtf8(QJsonDocument::fromVariant(v).toJson());
        default: return {};
        }
    }
    // Every property of every object of the window that holds the name, hidden ones too.
    QStringList holding(const QString &name)
    {
        QStringList out;
        QSet<QObject *> seen;
        const auto look = [&](auto &&self, QObject *o) -> void {
            if (!o || seen.contains(o) || o == m_engine.get())
                return;
            seen << o;
            const QMetaObject *type = o->metaObject();
            for (int i = 0; i < type->propertyCount(); ++i) {
                const QMetaProperty p = type->property(i);
                const QVariant v = p.read(o);
                if (const QString text = words(v); text.contains(name, Qt::CaseInsensitive))
                    out << u"%1.%2: %3"_s.arg(QLatin1String(type->className()), QLatin1String(p.name()), text.simplified().left(80));
                if (p.metaType().flags() & QMetaType::PointerToQObject)
                    self(self, v.value<QObject *>());
                else if (v.metaType() == QMetaType::fromType<QJSValue>() && v.value<QJSValue>().isQObject())
                    self(self, v.value<QJSValue>().toQObject());
            }
            for (QObject *child : o->children())
                self(self, child);
            if (auto *item = qobject_cast<QQuickItem *>(o))
                for (QQuickItem *child : item->childItems())
                    self(self, child);
        };
        look(look, m_window);
        if (QGuiApplication::clipboard()->text().contains(name))
            out << u"clipboard"_s;
        return out;
    }
    void shot(const QString &name)
    {
        if (const QString dir = qEnvironmentVariable("KYNOTES_SCREENS"); !dir.isEmpty())
            QVERIFY(QDir().mkpath(dir) && m_window->grabWindow().save(dir + u"/notes-"_s + name + u".png"_s));
    }
    bool has(const char *type, const QString &name) { return !holding(name).filter(QLatin1String(type)).isEmpty(); }

    void signIn(const QString &name)
    {
        QQuickItem *button = nullptr;
        for (const auto &[field, text] : {std::pair("serverField", u"https://"_s + name + u".example.com"_s), std::pair("userField", name), std::pair("passwordField", u"secret"_s + name)}) {
            QVERIFY(QTest::qWaitFor([&] { return (button = search(m_window->contentItem(), [&](QQuickItem *i) { return i->objectName() == QLatin1String(field); })) != nullptr; }));
            button->setProperty("text", text);
        }
        QVERIFY(tap("signInButton"));
        QTRY_VERIFY(m_window->property("inside").toBool());
        QTRY_VERIFY(!m_window->property("pages").toList().isEmpty());
    }
    // Opens a page and leaves something of the account in every part that can hold it.
    void fill(const QString &name)
    {
        QVERIFY(tapText(name + u" page"_s));
        QTRY_VERIFY(has("Editor", name));
        QTRY_VERIFY(Pictures().requestImage(name, nullptr, {}).width() == 3);
        // Menus and what they lead to.
        QVERIFY(tapLabel(u"Show or hide subpages"_s));
        QVERIFY(tapLabel(u"Options for %1 page"_s.arg(name)));
        QVERIFY(tapText(u"Delete page"_s));
        QTRY_VERIFY(has("ConfirmSheet", name));
        escape();
        QVERIFY(tapLabel(u"Options for %1 section"_s.arg(name)));
        QVERIFY(tapText(u"Rename and colour"_s));
        QTRY_VERIFY(has("NameSheet", name));
        escape();
        QVERIFY(tap("pageMenu"));
        QVERIFY(tapText(u"Move to section…"_s));
        QTRY_VERIFY(has("PickSheet", name));
        escape();
        QVERIFY(tap("pageMenu"));
        QVERIFY(tapText(u"Attachments"_s));
        QVERIFY(tapText(name + u".png"_s));
        escape();
        escape();
        QVERIFY(has("FilesSheet", name));
        QVERIFY(tap("pageMenu"));
        QVERIFY(tapText(u"Share link"_s));
        QVERIFY(tapText(u"Create link"_s));
        QVERIFY(tapText(u"Copy link"_s));
        QVERIFY(has("ShareSheet", name) && has("clipboard", name));
        // A link being typed, a title being typed, and a message with a way back to the page.
        QObject *link = nullptr;
        for (QObject *o : m_window->findChildren<QObject *>())
            if (QByteArrayView(o->metaObject()->className()).startsWith("LinkSheet"))
                link = o;
        QVERIFY(link);
        QMetaObject::invokeMethod(link, "ask", Q_ARG(QVariant, QVariantMap()), Q_ARG(QVariant, u"https://%1.example.com"_s.arg(name)));
        escape();
        QVERIFY(has("LinkSheet", name));
        tell("conflict", {});
        QTRY_VERIFY(has("Toast", name));
        m_window->findChild<QObject *>(u"pageTitle"_s)->setProperty("text", name + u" draft"_s);
        m_window->setProperty("view", u"search"_s);
        QQuickItem *field = nullptr;
        QTRY_VERIFY((field = search(m_window->contentItem(), [](QQuickItem *i) { return i->objectName() == "searchField"_L1; })) != nullptr);
        field->setProperty("text", name);
        QTRY_VERIFY(has("SearchView", name + u" hit"_s));
    }
    // Questions whose answers come only after the next sign-in.
    void askLate(const QString &name)
    {
        for (const char *method : {"openPage", "search", "pageText", "files", "share", "fileData", "notebooks", "folders", "pages"})
            tell("hold", QLatin1String(method));
        QMetaObject::invokeMethod(m_window, "refresh", Q_ARG(QVariant, {}));
        QMetaObject::invokeMethod(m_window, "openPage", Q_ARG(QVariant, name + u"-page"_s), Q_ARG(QVariant, false));
        QVERIFY(tap("pageMenu"));
        QVERIFY(tapText(u"Copy text"_s));
        QVERIFY(tap("pageMenu"));
        QVERIFY(tapText(u"Share link"_s));
        QVERIFY(tapText(u"Create link"_s));
        escape();
        QVERIFY(tap("pageMenu"));
        QVERIFY(tapText(u"Attachments"_s));
        escape();
    }
    void nothingOf(const QString &name)
    {
        QCoreApplication::sendPostedEvents(nullptr, QEvent::DeferredDelete);
        QTest::qWait(300); // the search field asks after 180 ms
        const QStringList left = holding(name);
        QVERIFY2(left.isEmpty(), qPrintable(left.join(u'\n')));
        QCOMPARE(Pictures().requestImage(name, nullptr, {}).width(), 1);
    }

private Q_SLOTS:
    void initTestCase()
    {
        QStandardPaths::setTestModeEnabled(true);
        QSettings().clear();
        QVERIFY(Core::instance()->start());
        m_engine = std::make_unique<QQmlApplicationEngine>();
        setUpEngine(m_engine.get());
        m_engine->loadFromModule("com.kysecurity.notes", "Main");
        QVERIFY(!m_engine->rootObjects().isEmpty());
        m_window = qobject_cast<QQuickWindow *>(m_engine->rootObjects().constFirst());
        QVERIFY(m_window && QTest::qWaitForWindowExposed(m_window));
    }
    void signOutLeavesNothing()
    {
        signIn(u"alpha"_s);
        fill(u"alpha"_s);
        if (QTest::currentTestFailed())
            return;
        askLate(u"alpha"_s);
        QVERIFY(tap("signOutButton"));
        QVERIFY(tap("confirmAction"));
        QTRY_VERIFY(!m_window->property("inside").toBool());
        nothingOf(u"alpha"_s);
    }
    void lateAnswersAreDropped()
    {
        signIn(u"bravo"_s); // the answers for alpha come now
        nothingOf(u"alpha"_s);
        QVERIFY(has("Main", u"bravo notebook"_s));
        QCOMPARE(m_window->property("page").toString(), QString()); // nothing was opened for bravo
    }
    void anotherAccountWithoutSignOut()
    {
        fill(u"bravo"_s);
        if (QTest::currentTestFailed())
            return;
        tell("become", u"charlie"_s);
        QTRY_VERIFY(has("Main", u"charlie notebook"_s));
        nothingOf(u"bravo"_s);
    }
    // The server can call two people by one name, at one address.
    void anotherAccountWithTheSameName()
    {
        tell("alias", u"everybody"_s);
        tell("become", u"echo"_s);
        QTRY_VERIFY(has("Main", u"echo notebook"_s));
        fill(u"echo"_s);
        if (QTest::currentTestFailed())
            return;
        const QString name = m_window->property("info").value<QJSValue>().property(u"username"_s).toString();
        tell("become", u"foxtrot"_s);
        QTRY_VERIFY(has("Main", u"foxtrot notebook"_s));
        QCOMPARE(m_window->property("info").value<QJSValue>().property(u"username"_s).toString(), name);
        nothingOf(u"echo"_s);
        tell("alias", {});
        tell("become", u"charlie"_s);
        QTRY_VERIFY(has("Main", u"charlie notebook"_s));
    }
    // The core opens no file whose checksum it does not know: nothing here offers to.
    void aFileThatDoesNotOpenSaysWhy()
    {
        const auto shown = [&](const QString &text) {
            return search(m_window->contentItem(), [&](QQuickItem *i) { return i->property("text").toString() == text && i->height() > 0; }) != nullptr;
        };
        QVERIFY(tapText(u"charlie page"_s));
        QTRY_VERIFY(has("Editor", u"charlie"_s));
        QVERIFY(tap("pageMenu"));
        QVERIFY(tapText(u"Attachments"_s));
        QVERIFY(tapText(u"charlie.png"_s));
        QTRY_VERIFY(shown(u"Save to this device"_s) && shown(u"Show in the page"_s));
        escape();
        QVERIFY(tapText(u"charlie.jpg"_s));
        QTRY_VERIFY(shown(u"Remove attachment"_s));
        QVERIFY(!shown(u"Save to this device"_s) && !shown(u"Show in the page"_s));
        QQuickItem *why = search(m_window->contentItem(), [](QQuickItem *i) { return i->property("text").toString().contains("does not open here yet"_L1); });
        QVERIFY(why && !why->property("truncated").toBool());
        if (const QString dir = qEnvironmentVariable("KYNOTES_SCREENS"); !dir.isEmpty()) {
            for (const QSize size : {QSize(1280, 800), QSize(360, 720)}) {
                m_window->resize(size);
                QTest::qWait(400);
                QVERIFY(QDir().mkpath(dir) && m_window->grabWindow().save(dir + u"/notes-files-%1.png"_s.arg(size.width())));
            }
        }
    }
    // What a sign-out could not delete is said on the first page, before any form is opened, and
    // not to the next account.
    void aSignOutThatLeftSomethingSaysSo()
    {
        const auto said = [&] {
            return search(m_window->contentItem(), [&](QQuickItem *i) { return i->property("text").toString() == "Signed out, but something is left."_L1 && i->height() > 0; }) != nullptr;
        };
        escape();
        escape();
        m_window->resize(1280, 800);
        QTest::qWait(400);
        tell("stuck", {});
        QVERIFY(tap("signOutButton"));
        QVERIFY(tap("confirmAction"));
        QTRY_VERIFY(!m_window->property("inside").toBool());
        QTRY_VERIFY(said());
        QVERIFY(tap("useSelfHosted"));
        QVERIFY(said());
        signIn(u"delta"_s);
        QVERIFY(!said());
        QVERIFY(!has("Toast", u"Signed out"_s));
    }
    // A sign-out that is not finished is not a first page to sign in on.
    void anUnfinishedSignOutOffersNoSignIn()
    {
        const auto seen = [&](const char *name) { return search(m_window->contentItem(), [&](QQuickItem *i) { return i->objectName() == QLatin1String(name); }) != nullptr; };
        tell("jammed", {});
        QVERIFY(tap("signOutButton"));
        QVERIFY(tap("confirmAction"));
        QTRY_VERIFY(seen("finishSignOut"));
        QVERIFY(seen("coreProblem"));
        for (const char *way : {"serverField", "passwordField", "signInButton", "hostedSignIn", "useSelfHosted", "tryDemo"})
            QVERIFY2(!seen(way), way);
        for (const QSize size : {QSize(1280, 800), QSize(360, 720)}) {
            m_window->resize(size);
            QTest::qWait(400);
            shot(u"unfinished-%1"_s.arg(size.width()));
        }
        QVERIFY(tap("finishSignOut")); // still jammed
        QTest::qWait(100);
        QVERIFY(seen("finishSignOut"));
        tell("jammed", {});
        QVERIFY(tap("finishSignOut"));
        QTRY_VERIFY(seen("useSelfHosted") && !seen("finishSignOut"));
    }
    // The core cannot tell a replaced key from another person. The window asks, and sends the answer.
    void whoseAccountThisIs_data()
    {
        QTest::addColumn<QString>("button");
        QTest::addColumn<QString>("how");
        QTest::newRow("a replaced key") << u"confirmAlso"_s << u"mine"_s;
        QTest::newRow("another person") << u"confirmAction"_s << u"erase"_s;
    }
    void whoseAccountThisIs()
    {
        QFETCH(QString, button);
        QFETCH(QString, how);
        const auto field = [&](const char *name) { return search(m_window->contentItem(), [&](QQuickItem *i) { return i->objectName() == QLatin1String(name); }); };
        if (m_window->property("inside").toBool()) {
            QVERIFY(tap("signOutButton"));
            QVERIFY(tap("confirmAction"));
        }
        QVERIFY(tap("useSelfHosted"));
        QTRY_VERIFY(field("passwordField"));
        field("serverField")->setProperty("text", u"https://golf.example.com"_s);
        field("userField")->setProperty("text", u"golf"_s);
        field("passwordField")->setProperty("text", u"asks"_s);
        QVERIFY(tap("signInButton"));
        QTRY_VERIFY(field("confirmAlso"));
        QTest::qWait(300);
        shot(u"whose-account-%1"_s.arg(m_window->width()));
        escape(); // no answer: nothing happens
        QVERIFY(!m_window->property("inside").toBool() && !field("confirmAlso"));
        m_window->resize(1280, 800);
        QTest::qWait(300);
        QVERIFY(tap("signInButton"));
        QTRY_VERIFY(field("confirmAlso"));
        shot(u"whose-account-%1"_s.arg(m_window->width()));
        QVERIFY(tap(qPrintable(button)));
        QTRY_VERIFY(m_window->property("inside").toBool());
        QJSValue keep = m_engine->evaluate(u"(function(o) { return function(r) { o.objectName = r } })"_s);
        QObject answer;
        QQmlEngine::setObjectOwnership(&answer, QQmlEngine::CppOwnership);
        Core::instance()->call(u"how"_s, {}, keep.call({m_engine->newQObject(&answer)}));
        QTRY_COMPARE(answer.objectName(), how);
        QTRY_VERIFY(!field("confirmAlso"));
        QVERIFY(!has("ConfirmSheet", u"asks"_s));
    }
    void cleanupTestCase()
    {
        m_engine.reset();
        Core::instance()->stop();
    }
};

int main(int argc, char *argv[])
{
    QStandardPaths::setTestModeEnabled(true);
    QGuiApplication app(argc, argv);
    setUpApplication();
    AccountsTest test;
    return QTest::qExec(&test, argc, argv);
}

#include "accounts_test.moc"
