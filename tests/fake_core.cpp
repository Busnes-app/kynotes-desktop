// Stands in for kynotes-core in accounts_test: any name signs in, and everything an account shows
// carries that name. "hold" keeps back the answers to a method until the next sign-in and gives
// them then, which the real core never does; the window must not depend on that. After "stuck" a
// sign-out ends the account and reports a problem, and the first page is that of a hosted brand;
// after "jammed" that sign-out is not finished. After "alias" the server calls everybody by one name.
// A password "asks" is answered with the question whose account this is.
#include <QBuffer>
#include <QCoreApplication>
#include <QImage>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <iostream>
#include <string>

using namespace Qt::StringLiterals;

static QString s_who, s_former, s_problem, s_alias, s_how;
static bool s_stuck = false, s_jammed = false, s_unfinished = false;
static int s_session = 0;
static QStringList s_hold;
static QList<QJsonObject> s_late;

static void say(const QJsonObject &o) { std::cout << QJsonDocument(o).toJson(QJsonDocument::Compact).constData() << std::endl; }
static void event(const char *kind, const QString &id = {}, const QString &to = {}, const QString &text = {})
{
    say({{u"event"_s, QJsonObject{{u"kind"_s, QLatin1String(kind)}, {u"id"_s, id}, {u"to"_s, to}, {u"text"_s, text}}}});
}
static QJsonObject block(int at, const char *type, const QString &text, const QString &url = {})
{
    return {{u"path"_s, u"0.%1"_s.arg(at)}, {u"depth"_s, 0}, {u"box"_s, 0}, {u"type"_s, QLatin1String(type)}, {u"text"_s, text}, {u"spans"_s, QJsonArray()}, {u"editable"_s, url.isEmpty()}, {u"url"_s, url}, {u"name"_s, text}};
}

static QJsonValue answer(const QString &method, const QJsonObject &p)
{
    const QString who = s_who, page = who + u"-page"_s;
    if (method == "state"_L1) {
        QJsonObject state{{u"brand"_s, u"ky"_s}, {u"hosted"_s, s_stuck}, {u"signedIn"_s, !who.isEmpty()}, {u"demo"_s, false}, {u"username"_s, s_alias.isEmpty() ? who : s_alias}, {u"problem"_s, s_problem}, {u"unfinished"_s, s_unfinished}};
        if (!who.isEmpty()) {
            state.insert(u"session"_s, s_session);
            state.insert(u"origin"_s, u"https://%1.example.com"_s.arg(s_alias.isEmpty() ? who : s_alias));
            state.insert(u"status"_s, QJsonObject{{u"online"_s, true}, {u"unsent"_s, 0}, {u"refused"_s, 0}, {u"lastSync"_s, u"2026-01-01T00:00:00Z"_s}});
        }
        return state;
    }
    if (method == "notebooks"_L1)
        return QJsonArray{QJsonObject{{u"id"_s, who + u"-book"_s}, {u"name"_s, who + u" notebook"_s}, {u"canWrite"_s, true}, {u"canDelete"_s, true}, {u"problem"_s, who + u" warning"_s}}};
    if (method == "folders"_L1)
        return QJsonArray{QJsonObject{{u"id"_s, who + u"-section"_s}, {u"type"_s, u"section"_s}, {u"title"_s, who + u" section"_s}, {u"color"_s, u"blue"_s}, {u"group"_s, QString()}, {u"depth"_s, 0}, {u"pages"_s, 1}}};
    if (method == "pages"_L1)
        return QJsonArray{QJsonObject{{u"id"_s, page}, {u"title"_s, who + u" page"_s}, {u"snippet"_s, who + u" snippet"_s}, {u"level"_s, 0}, {u"children"_s, true}, {u"problem"_s, QString()}},
            QJsonObject{{u"id"_s, page + u"2"_s}, {u"title"_s, who + u" subpage"_s}, {u"snippet"_s, QString()}, {u"level"_s, 1}, {u"children"_s, false}, {u"problem"_s, QString()}}};
    if (method == "openPage"_L1 || method == "edit"_L1)
        return QJsonObject{{u"id"_s, page}, {u"notebook"_s, who + u"-book"_s}, {u"section"_s, who + u"-section"_s}, {u"title"_s, who + u" page"_s}, {u"canWrite"_s, true}, {u"problem"_s, QString()},
            {u"view"_s, QJsonObject{{u"canvas"_s, false}, {u"readOnly"_s, QString()}, {u"boxes"_s, QJsonArray()}, {u"strokes"_s, QJsonArray()},
                {u"blocks"_s, QJsonArray{block(0, "paragraph", who + u" text"_s), block(1, "image", who + u" picture"_s, u"attachment://"_s + who)}}}}};
    if (method == "search"_L1)
        return QJsonArray{QJsonObject{{u"notebook"_s, who + u"-book"_s}, {u"notebookName"_s, who}, {u"section"_s, who}, {u"sectionTitle"_s, who}, {u"page"_s, page}, {u"title"_s, who + u" hit"_s}, {u"snippet"_s, who}}};
    if (method == "files"_L1)
        return QJsonArray{QJsonObject{{u"id"_s, who + u"-file"_s}, {u"name"_s, who + u".png"_s}, {u"type"_s, u"image/png"_s}, {u"size"_s, 7}},
            QJsonObject{{u"id"_s, who + u"-web"_s}, {u"name"_s, who + u".jpg"_s}, {u"type"_s, u"image/jpeg"_s}, {u"size"_s, 7}, {u"problem"_s, u"This file does not open here yet. Open it in the web app, or attach it here again."_s}}};
    if (method == "share"_L1)
        return QJsonObject{{u"url"_s, u"https://example.com/share/"_s + who + u"#key"_s}};
    if (method == "pageText"_L1)
        return QJsonObject{{u"text"_s, who + u" page text"_s}};
    if (method == "unsent"_L1)
        return QJsonObject{{u"count"_s, 0}};
    if (method == "colleagues"_L1 || method == "shares"_L1)
        return QJsonArray();
    if (method == "fileData"_L1) {
        QImage image(3, 3, QImage::Format_RGB32);
        image.fill(Qt::red);
        QByteArray png;
        QBuffer buffer(&png);
        image.save(&buffer, "png");
        return QJsonObject{{u"data"_s, QString::fromLatin1(png.toBase64())}};
    }
    if (method == "signIn"_L1) {
        s_who = p.value(u"username"_s).toString();
        s_how = p.value(u"how"_s).toString();
        ++s_session;
        s_problem.clear();
    } else if (method == "stuck"_L1)
        s_stuck = true;
    else if (method == "jammed"_L1)
        s_jammed = !s_jammed;
    else if (method == "alias"_L1)
        s_alias = p.value(u"name"_s).toString();
    else if (method == "how"_L1)
        return s_how;
    else if (method == "become"_L1) { // another account without a sign-out between
        s_who = p.value(u"name"_s).toString();
        ++s_session;
        event("session");
    } else if (method == "signOut"_L1) {
        s_who.clear();
        if (s_stuck)
            s_problem = u"Signed out, but something is left."_s;
        s_unfinished = s_jammed;
    } else if (method == "hold"_L1)
        s_hold << p.value(u"name"_s).toString();
    else if (method == "conflict"_L1)
        event("conflict", who, who + u"-copy"_s, who + u" was changed elsewhere"_s);
    return QJsonObject();
}

int main(int argc, char *argv[])
{
    QCoreApplication app(argc, argv);
    for (std::string line; std::getline(std::cin, line);) {
        const QJsonObject q = QJsonDocument::fromJson(QByteArray::fromStdString(line)).object();
        const QString method = q.value(u"method"_s).toString(), before = s_who;
        const QJsonObject params = q.value(u"params"_s).toObject();
        if (method == "signIn"_L1 && params.value(u"password"_s).toString() == "asks"_L1 && params.value(u"how"_s).toString().isEmpty()) {
            say({{u"id"_s, q.value(u"id"_s)}, {u"error"_s, QJsonObject{{u"code"_s, u"identity"_s}, {u"message"_s, u"This account now has another encryption key."_s}}}});
            event("session");
            continue;
        }
        QJsonObject a{{u"id"_s, q.value(u"id"_s)}, {u"result"_s, answer(method, params)}};
        if (method == "signOut"_L1 && s_stuck)
            a = {{u"id"_s, q.value(u"id"_s)}, {u"error"_s, QJsonObject{{u"message"_s, s_problem}}}};
        if (s_hold.contains(method)) {
            s_late << a;
            continue;
        }
        say(a);
        if (method == "signOut"_L1)
            s_former = before;
        else if (method == "state"_L1 && s_who.isEmpty() && !s_former.isEmpty()) { // the window is between two accounts
            event("conflict", s_former, s_former + u"-copy"_s, s_former + u" was changed elsewhere"_s);
            s_former.clear();
        }
        if (method == "signIn"_L1) {
            s_hold.clear();
            for (const QJsonObject &late : std::as_const(s_late))
                say(late);
            s_late.clear();
        }
    }
}
