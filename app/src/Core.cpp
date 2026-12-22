#include "Core.h"

#include "Images.h"

#include <QClipboard>
#include <QGuiApplication>
#include <QDebug>
#include <QJsonDocument>
#include <QJsonObject>

Core *Core::instance()
{
    static Core core;
    return &core;
}

Core *Core::create(QQmlEngine *engine, QJSEngine *)
{
    Core *core = instance();
    core->m_engine = engine;
    QJSEngine::setObjectOwnership(core, QJSEngine::CppOwnership);
    return core;
}

Core::Core()
{
    m_process.setProcessChannelMode(QProcess::ForwardedErrorChannel);
    connect(&m_process, &QProcess::readyReadStandardOutput, this, &Core::read);
    connect(&m_process, &QProcess::finished, this, &Core::fail);
}

bool Core::start(const QStringList &extra)
{
    m_process.start(QCoreApplication::applicationDirPath() + QStringLiteral("/kynotes-core"), extra);
    if (!m_process.waitForStarted(10000)) {
        qCritical() << "kynotes-core did not start:" << m_process.errorString();
        return false;
    }
    return true;
}

void Core::stop()
{
    m_stopping = true;
    if (m_process.state() == QProcess::NotRunning)
        return;
    m_process.closeWriteChannel();
    if (!m_process.waitForFinished(8000))
        m_process.kill();
}

void Core::call(const QString &method, const QJSValue &params, const QJSValue &done)
{
    const qint64 id = ++m_next;
    QJsonObject request{{QStringLiteral("id"), id}, {QStringLiteral("method"), method}};
    if (params.isObject())
        request.insert(QStringLiteral("params"), QJsonObject::fromVariantMap(params.toVariant().toMap()));
    if (done.isCallable())
        m_waiting.insert(id, done);
    if (m_process.write(QJsonDocument(request).toJson(QJsonDocument::Compact) + '\n') < 0)
        fail();
}

void Core::read()
{
    m_buffer += m_process.readAllStandardOutput();
    qsizetype from = 0;
    for (qsizetype end; (end = m_buffer.indexOf('\n', from)) >= 0; from = end + 1) {
        const QJsonObject answer = QJsonDocument::fromJson(m_buffer.mid(from, end - from)).object();
        if (const QJsonObject ev = answer.value(QLatin1String("event")).toObject(); !ev.isEmpty()) {
            const auto text = [&ev](const char *key) { return ev.value(QLatin1String(key)).toString(); };
            Q_EMIT event(text("kind"), text("id"), text("to"), text("text"));
            continue;
        }
        QJSValue done = m_waiting.take(answer.value(QLatin1String("id")).toInteger());
        if (!done.isCallable() || !m_engine)
            continue;
        const QJsonValue error = answer.value(QLatin1String("error"));
        const QJSValue result = done.call({m_engine->toScriptValue(answer.value(QLatin1String("result")).toVariant()),
                                           error.isObject() ? m_engine->toScriptValue(error.toVariant()) : QJSValue(QJSValue::NullValue)});
        if (result.isError())
            qWarning() << "QML:" << result.toString() << result.property(QStringLiteral("stack")).toString();
    }
    m_buffer.remove(0, from);
}

void Core::fail()
{
    if (m_stopping)
        return;
    Q_EMIT runningChanged();
}

void Core::copy(const QString &text)
{
    m_copied = text;
    QGuiApplication::clipboard()->setText(text);
}

void Core::forget()
{
    m_waiting.clear();
    Pictures::clear();
    // Text copied with the keyboard is ours too; what another app copied since stays.
    QClipboard *clipboard = QGuiApplication::clipboard();
    if (clipboard->ownsClipboard() || (!m_copied.isEmpty() && clipboard->text() == m_copied))
        clipboard->clear();
    if (clipboard->ownsSelection())
        clipboard->clear(QClipboard::Selection);
    m_copied.clear();
}

bool Core::putPicture(const QString &id, const QString &base64)
{
    return Pictures::put(id, QByteArray::fromBase64(base64.toLatin1()));
}
