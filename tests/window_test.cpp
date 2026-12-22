// Drives the real window over the demo. With KYNOTES_SCREENS=<folder> it also writes the
// screenshots: 1280x800, 360x720 and 720x360, light and dark.
#include "Brand.h"
#include "Core.h"
#include "Setup.h"
#include "Theme.h"

#include <QDir>
#include <QGuiApplication>
#include <QQmlApplicationEngine>
#include <QQuickItem>
#include <QQuickWindow>
#include <QSettings>
#include <QStandardPaths>
#include <QTemporaryDir>
#include <QtTest>

using namespace Qt::StringLiterals;

static QStringList s_warnings;
static QtMessageHandler s_previous = nullptr;
static void onMessage(QtMsgType type, const QMessageLogContext &context, const QString &text)
{
    if (type != QtDebugMsg && type != QtInfoMsg && (text.contains("qml"_L1) || QByteArrayView(context.category).startsWith("qml")))
        s_warnings << text;
    s_previous(type, context, text);
}

class WindowTest : public QObject
{
    Q_OBJECT
    QTemporaryDir m_data;
    std::unique_ptr<QQmlApplicationEngine> m_engine;
    QQuickWindow *m_window = nullptr;
    Theme *m_theme = nullptr;

    static QQuickItem *search(QQuickItem *from, const QString &name)
    {
        if (from->objectName() == name && from->isVisible())
            return from;
        for (QQuickItem *child : from->childItems())
            if (QQuickItem *found = search(child, name))
                return found;
        return nullptr;
    }
    QQuickItem *find(const char *name)
    {
        QQuickItem *found = nullptr;
        (void)QTest::qWaitFor([&] { return (found = search(m_window->contentItem()->parentItem() ? m_window->contentItem()->parentItem() : m_window->contentItem(), QString::fromLatin1(name))) != nullptr; }, 5000);
        if (!found)
            qWarning() << "not on screen:" << name;
        return found;
    }
    QPoint centre(QQuickItem *item) { return item->mapToScene(QPointF(item->width() / 2, item->height() / 2)).toPoint(); }
    void tap(QQuickItem *item) { QTest::mouseClick(m_window, Qt::LeftButton, {}, centre(item)); }
    bool tap(const char *name)
    {
        QQuickItem *item = find(name);
        if (item)
            tap(item);
        return item;
    }
    QVariant prop(const char *name) { return m_window->property(name); }
    void resize(int w, int h)
    {
        m_window->resize(w, h);
        (void)QTest::qWaitFor([&] { return m_window->contentItem()->width() == w && m_window->contentItem()->height() == h; });
        QTest::qWait(50);
    }
    // Page rows by title, in the page list.
    QQuickItem *row(const QString &title)
    {
        QQuickItem *found = nullptr;
        const auto look = [&](auto &&self, QQuickItem *from) -> void {
            if (!found && from->isVisible() && from->property("text").toString() == title && from->inherits("QQuickAbstractButton"))
                found = from;
            for (QQuickItem *child : from->childItems())
                self(self, child);
        };
        (void)QTest::qWaitFor([&] { look(look, m_window->contentItem()); return found != nullptr; }, 5000);
        if (!found)
            qWarning() << "no row" << title;
        return found;
    }
    bool open(const QString &title)
    {
        QQuickItem *item = row(title);
        if (!item)
            return false;
        tap(item);
        const bool ok = QTest::qWaitFor([&] { return !prop("page").toString().isEmpty() && m_window->findChild<QQuickItem *>(u"pageTitle"_s)->property("text").toString() == title; });
        QTest::qWait(50);
        return ok;
    }
    // The i-th block's text field.
    QQuickItem *block(int i)
    {
        QQuickItem *item = nullptr;
        (void)QTest::qWaitFor([&] {
            QMetaObject::invokeMethod(find("blockList"), "itemAtIndex", Q_RETURN_ARG(QQuickItem *, item), Q_ARG(int, i));
            return item != nullptr;
        });
        return item ? item->property("input").value<QQuickItem *>() : nullptr;
    }
    int blocks() { return find("blockList")->property("count").toInt(); }
    // Every button that can be seen is large enough to touch and inside the window.
    void checkTargets()
    {
        QStringList bad;
        const QRectF frame(0, 0, m_window->width(), m_window->height());
        const auto look = [&](auto &&self, QQuickItem *from, QRectF clip) -> void {
            if (!from->isVisible())
                return;
            const QRectF at = from->mapRectToScene(QRectF(0, 0, from->width(), from->height()));
            if (from->clip())
                clip &= at;
            if (from->inherits("QQuickAbstractButton") && from->width() > 0) {
                const QString name = from->objectName() + u'/' + from->property("text").toString() + from->property("label").toString();
                if (at.width() < 43.5 || at.height() < 43.5)
                    bad << name + u" is %1x%2"_s.arg(at.width()).arg(at.height());
                if (at.left() < clip.left() - 1 || at.right() > clip.right() + 1)
                    bad << name + u" is cut at the side, %1..%2 in %3..%4"_s.arg(at.left()).arg(at.right()).arg(clip.left()).arg(clip.right());
            }
            for (QQuickItem *child : from->childItems())
                self(self, child, clip);
        };
        look(look, m_window->contentItem(), frame);
        QVERIFY2(bad.isEmpty(), qPrintable(bad.join("; "_L1)));
    }
    void shot(const QString &name)
    {
        const QString dir = qEnvironmentVariable("KYNOTES_SCREENS");
        if (dir.isEmpty())
            return;
        QTest::mouseMove(m_window, QPoint(1, 1));
        QTest::qWait(350); // animations
        QDir().mkpath(dir);
        QVERIFY(m_window->grabWindow().save(dir + "/notes-"_L1 + name + ".png"_L1));
    }
    void back(const QString &pane) { m_window->setProperty("view", u"notes"_s); m_window->setProperty("pane", pane); QTest::qWait(50); }

private Q_SLOTS:
    void initTestCase()
    {
        QStandardPaths::setTestModeEnabled(true);
        QSettings().clear();
        QVERIFY(m_data.isValid());
        QVERIFY(Core::instance()->start({u"-data"_s, m_data.path()}));
        m_engine = std::make_unique<QQmlApplicationEngine>();
        setUpEngine(m_engine.get());
        m_engine->loadFromModule("com.kysecurity.notes", "Main");
        QVERIFY(!m_engine->rootObjects().isEmpty());
        m_window = qobject_cast<QQuickWindow *>(m_engine->rootObjects().constFirst());
        QVERIFY(m_window);
        m_theme = m_engine->singletonInstance<Theme *>("com.kysecurity.notes", "Theme");
        QVERIFY(m_theme);
        QVERIFY(QTest::qWaitForWindowExposed(m_window));
    }

    void signInScreen()
    {
        for (const QSize size : {QSize(1280, 800), QSize(360, 720), QSize(720, 360)}) {
            resize(size.width(), size.height());
            QQuickItem *line = find("operatorLine");
            QVERIFY(line);
            QCOMPARE(line->property("text").toString().replace(QChar::Nbsp, u' '), QStringLiteral(KY_OPERATOR_LINE).replace(QChar::Nbsp, u' '));
            const QRectF at = line->mapRectToScene(QRectF(0, 0, line->width(), line->height()));
            QVERIFY(at.left() >= 0 && at.right() <= size.width());
            checkTargets();
        }
#ifdef KY_KROTRI
        // No server address in this build, and the button says that hosted sign-in is not there yet.
        resize(360, 720);
        QVERIFY(!search(m_window->contentItem(), u"serverField"_s));
        QQuickItem *button = find("hostedSignIn");
        QVERIFY(button && !button->isEnabled());
        QVERIFY(button->property("text").toString().contains("not available yet"_L1));
#else
        QVERIFY(find("serverField"));
#endif
        QVERIFY(QDir(m_data.path()).entryList({u"session*"_s}).isEmpty());
    }

    void demo()
    {
        resize(1280, 800);
        QVERIFY(tap("tryDemo"));
        QTRY_VERIFY(prop("inside").toBool());
        QCOMPARE(find("accountLine")->property("text").toString(), u"Demo mode"_s);
        QVERIFY(open(u"Welcome to %1"_s.arg(QStringLiteral(KY_NAME))));
        QCOMPARE(blocks(), 6);
        // Looking at a page is not an edit.
        QTest::qWait(200);
        QVERIFY(!find("undo")->isEnabled());
    }

    void typing()
    {
        QQuickItem *text = block(1);
        QVERIFY(text);
        tap(text);
        QTRY_VERIFY(text->hasActiveFocus());
        QTest::keyClick(m_window, Qt::Key_End, Qt::ControlModifier);
        const int before = blocks();
        for (const char c : QByteArray(" More")) { // at a human pace: the core answers between letters
            QTest::keyClick(m_window, c);
            QTest::qWait(40);
        }
        QVERIFY2(text->property("text").toString().endsWith("signing in. More"_L1), qPrintable(text->property("text").toString()));
        QTest::keyClick(m_window, Qt::Key_Return);
        QTRY_COMPARE(blocks(), before + 1);
        QTRY_VERIFY(block(2)->hasActiveFocus());
        for (const char c : QByteArray("bold"))
            QTest::keyClick(m_window, c);
        QTRY_COMPARE(block(2)->property("text").toString(), u"bold"_s);
        QTest::keyClick(m_window, Qt::Key_B, Qt::ControlModifier);
        QTRY_VERIFY(!block(2)->parentItem()->parentItem()->property("b_spans").toList().isEmpty());
        QVERIFY(block(2)->parentItem()->parentItem()->property("b_spans").toList().constFirst().toMap().value(u"bold"_s).toBool());
        // Backspace at the start joins the blocks again.
        QTest::keyClick(m_window, Qt::Key_Home);
        QTest::keyClick(m_window, Qt::Key_Backspace);
        QTRY_COMPARE(blocks(), before);
        QVERIFY(block(1)->property("text").toString().endsWith("Morebold"_L1));
        for (int i = 0; i < 8 && !block(1)->property("text").toString().endsWith("signing in."_L1); ++i) {
            QTest::keyClick(m_window, Qt::Key_Z, Qt::ControlModifier);
            QTest::qWait(60);
        }
        QVERIFY2(block(1)->property("text").toString().endsWith("signing in."_L1), qPrintable(block(1)->property("text").toString()));
    }

    void typingAhead() // letters typed before the core has split the block are not lost
    {
        const int before = blocks();
        tap(block(1));
        QTest::keyClick(m_window, Qt::Key_End, Qt::ControlModifier);
        const QString old = block(1)->property("text").toString();
        for (const char c : QByteArray("\rfast"))
            QTest::keyClick(m_window, c == '\r' ? Qt::Key_Return : Qt::Key(c - 'a' + Qt::Key_A));
        QTRY_COMPARE(blocks(), before + 1);
        QTRY_COMPARE(block(2)->property("text").toString(), u"fast"_s);
        QCOMPARE(block(1)->property("text").toString(), old);
        for (int i = 0; i < 4 && blocks() > before; ++i) {
            QTest::keyClick(m_window, Qt::Key_Z, Qt::ControlModifier);
            QTest::qWait(60);
        }
        QCOMPARE(blocks(), before);
    }

    void keyboardNewline() // an on-screen keyboard sends Enter as text
    {
        const int before = blocks();
        QQuickItem *text = block(1);
        tap(text);
        QTest::keyClick(m_window, Qt::Key_End, Qt::ControlModifier);
        QInputMethodEvent event;
        event.setCommitString(u"\n"_s);
        QCoreApplication::sendEvent(m_window->activeFocusItem(), &event);
        QTRY_COMPARE(blocks(), before + 1);
        QTest::keyClick(m_window, Qt::Key_Z, Qt::ControlModifier);
        QTRY_COMPARE(blocks(), before);
    }

    void drawing()
    {
        QVERIFY(open(u"Sketch: garden plan"_s));
        QQuickItem *ink = find("ink");
        QVERIFY(ink);
        const auto strokes = [&] { return ink->property("strokes").toList().size(); };
        const auto before = strokes();
        QCOMPARE(before, 4);
        QVERIFY(tap("penTool"));
        QTest::qWait(50);
        const QPoint from = ink->mapToScene(QPointF(120, 380)).toPoint();
        QTest::mousePress(m_window, Qt::LeftButton, {}, from);
        for (int i = 1; i < 12; ++i)
            QTest::mouseMove(m_window, from + QPoint(i * 6, i % 3 * 5));
        QTest::mouseRelease(m_window, Qt::LeftButton, {}, from + QPoint(72, 0));
        QTRY_COMPARE(strokes(), before + 1);
        const QVariantMap stroke = ink->property("strokes").toList().constLast().toMap();
        QCOMPARE(stroke.value(u"tool"_s).toString(), u"pen"_s);
        QVERIFY(stroke.value(u"points"_s).toList().size() >= 9);
        // A finger draws too.
        static QPointingDevice *finger = QTest::createTouchDevice();
        QTest::touchEvent(m_window, finger).press(1, from + QPoint(0, 40));
        for (int i = 1; i < 12; ++i)
            QTest::touchEvent(m_window, finger).move(1, from + QPoint(i * 6, 40));
        QTest::touchEvent(m_window, finger).release(1, from + QPoint(66, 40));
        QTRY_COMPARE(strokes(), before + 2);
    }

    void searching()
    {
        QVERIFY(tap("searchButton"));
        QVERIFY(find("searchField"));
        for (const char c : QByteArray("trail"))
            QTest::keyClick(m_window, c);
        QVERIFY(row(u"Weekend Packing List"_s));
        QTRY_VERIFY(!search(m_window->contentItem(), u"pageList"_s));
        tap(row(u"Weekend Packing List"_s));
        QTRY_COMPARE(find("pageTitle")->property("text").toString(), u"Weekend Packing List"_s);
        QCOMPARE(prop("view").toString(), u"notes"_s);
    }

    void createPage()
    {
        QVERIFY(tap("newPage"));
        QTRY_COMPARE(find("pageTitle")->property("text").toString(), QString()); // shows "Untitled page"
        QTRY_VERIFY(find("pageTitle")->hasActiveFocus());
        QTest::keyClick(m_window, Qt::Key_A, Qt::ControlModifier);
        for (const char c : QByteArray("Shopping"))
            QTest::keyClick(m_window, c);
        QTest::keyClick(m_window, Qt::Key_Return);
        QTRY_VERIFY(block(0)->hasActiveFocus());
        QVERIFY(row(u"Shopping"_s));
    }

    void narrowPanes()
    {
        resize(360, 720);
        back(u"nav"_s);
        checkTargets();
        QVERIFY(tap("folder-Getting started"));
        QTRY_COMPARE(prop("pane").toString(), u"pages"_s);
        checkTargets();
        QVERIFY(open(u"Welcome to %1"_s.arg(QStringLiteral(KY_NAME))));
        QCOMPARE(prop("pane").toString(), u"editor"_s);
        checkTargets();
        QVERIFY(tap("editorBack"));
        QTRY_COMPARE(prop("pane").toString(), u"pages"_s);
        QVERIFY(open(u"Sketch: garden plan"_s));
        QVERIFY(tap("penTool"));
        checkTargets();
        m_window->setProperty("view", u"settings"_s);
        QVERIFY(find("settingsScroll"));
        checkTargets();
        back(u"nav"_s);
    }

    // With the window made short, as an on-screen keyboard does, the cursor stays in sight.
    void keyboardKeepsCursor()
    {
        resize(360, 720);
        m_window->setProperty("pane", u"pages"_s);
        QVERIFY(open(u"Welcome to %1"_s.arg(QStringLiteral(KY_NAME))));
        QQuickItem *last = block(5);
        QVERIFY(last);
        tap(last);
        QTRY_VERIFY(last->hasActiveFocus());
        resize(360, 330);
        const QRectF cursor = last->mapRectToScene(last->property("cursorRectangle").toRectF());
        QQuickItem *list = find("blockList");
        const QRectF seen = list->mapRectToScene(QRectF(0, 0, list->width(), list->height()));
        QVERIFY2(cursor.top() >= seen.top() && cursor.bottom() <= seen.bottom(), qPrintable(u"cursor %1..%2 in %3..%4"_s.arg(cursor.top()).arg(cursor.bottom()).arg(seen.top()).arg(seen.bottom())));
        resize(360, 720);
        back(u"nav"_s);
    }

    void brandPairs()
    {
        const auto choices = [&] {
            QStringList ids;
            for (const QVariant &p : m_theme->property("pairs").toList())
                ids << p.toMap().value(u"id"_s).toString();
            return ids;
        }();
#ifdef KY_KROTRI
        QCOMPARE(m_theme->property("pair").toString(), u"heather-pair"_s);
        QVERIFY(choices.contains("heather-pair"_L1) && !choices.contains("busnes-pair"_L1));
#else
        QCOMPARE(m_theme->property("pair").toString(), u"busnes-pair"_s);
        QVERIFY(choices.contains("busnes-pair"_L1) && !choices.contains("heather-pair"_L1));
#endif
        QCOMPARE(choices.size(), 6);
        m_theme->setProperty("pair", u"ocean"_s); // retired
        QCOMPARE(m_theme->property("pair").toString(), choices.constFirst());
    }

    void screenshots()
    {
        if (qEnvironmentVariableIsEmpty("KYNOTES_SCREENS"))
            QSKIP("KYNOTES_SCREENS is not set");
        resize(1280, 800);
        // A fresh demo, without what the other tests typed.
        QVERIFY(tap("signOutButton"));
        QTRY_VERIFY(!prop("inside").toBool());
        struct Size { const char *name; int w, h; };
        const Size sizes[] = {{"desktop", 1280, 800}, {"phone", 360, 720}, {"landscape", 720, 360}};
        QVERIFY(tap("tryDemo"));
        QTRY_VERIFY(prop("inside").toBool());
        QVERIFY(open(u"Sketch: garden plan"_s));
                QVERIFY(!m_window->findChild<QQuickItem *>(u"undo"_s)->isEnabled());
        QVERIFY(tap("signOutButton"));
        QTRY_VERIFY(!prop("inside").toBool());
        const QString welcome = u"Welcome to %1"_s.arg(QStringLiteral(KY_NAME));
        for (const char *mode : {"light", "dark"}) {
            m_theme->setProperty("mode", QString::fromLatin1(mode));
            for (const Size &s : sizes) {
                resize(s.w, s.h);
                shot(u"%1-signin-%2"_s.arg(QLatin1String(s.name), QLatin1String(mode)));
            }
        }
        resize(1280, 800);
        QVERIFY(tap("tryDemo"));
        QTRY_VERIFY(prop("inside").toBool());
        for (const char *mode : {"light", "dark"}) {
            m_theme->setProperty("mode", QString::fromLatin1(mode));
            for (const Size &s : sizes) {
                const auto take = [&](const char *what) { shot(u"%1-%2-%3"_s.arg(QLatin1String(s.name), QLatin1String(what), QLatin1String(mode))); };
                resize(s.w, s.h);
                if (s.w < 980) {
                    back(u"nav"_s);
                    take("notebooks");
                    QVERIFY(tap("folder-Getting started"));
                    QVERIFY(row(welcome));
                    take("pages");
                }
                QVERIFY(open(welcome));
                take("editor");
                QVERIFY(tap("pageMenu"));
                take("menu");
                QTest::keyClick(m_window, Qt::Key_Escape);
                QTest::qWait(300);
                back(u"pages"_s);
                QVERIFY(open(u"Sketch: garden plan"_s));
                QVERIFY(tap("penTool"));
                take("drawing");
                m_window->setProperty("view", u"search"_s);
                QVERIFY(find("searchField"));
                for (const char c : QByteArray("trail"))
                    QTest::keyClick(m_window, c);
                QVERIFY(row(u"Weekend Packing List"_s));
                take("search");
                m_window->setProperty("view", u"settings"_s);
                QQuickItem *scroll = find("settingsScroll");
                QVERIFY(scroll);
                take("settings");
                scroll->setProperty("contentY", scroll->property("contentHeight").toReal() - scroll->height());
                take("settings-end");
                back(u"pages"_s);
            }
        }
    }

    void leaveDemo()
    {
        resize(1280, 800);
        back(u"nav"_s);
        QVERIFY(tap("signOutButton"));
        QTRY_VERIFY(!prop("inside").toBool());
        QVERIFY(find("tryDemo"));
        // Nothing of the demo was written.
        QVERIFY(QDir(m_data.path()).entryList(QDir::AllEntries | QDir::NoDotAndDotDot).isEmpty());
    }

    void cleanupTestCase()
    {
        m_engine.reset();
        Core::instance()->stop();
        QVERIFY2(s_warnings.isEmpty(), qPrintable(s_warnings.join(u'\n')));
    }
};

int main(int argc, char *argv[])
{
    QStandardPaths::setTestModeEnabled(true);
    QGuiApplication app(argc, argv);
    setUpApplication();
    s_previous = qInstallMessageHandler(onMessage);
    WindowTest test;
    return QTest::qExec(&test, argc, argv);
}

#include "window_test.moc"
