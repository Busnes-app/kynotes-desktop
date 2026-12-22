#pragma once

#include <QHash>
#include <QJSValue>
#include <QObject>
#include <QProcess>
#include <QQmlEngine>
#include <functional>

// The other end of kynotes-core: one child process, JSON lines both ways. The window holds no
// key, no session and no sync logic; it asks and shows.
class Core : public QObject
{
    Q_OBJECT
    QML_ELEMENT
    QML_SINGLETON
    Q_PROPERTY(bool running READ running NOTIFY runningChanged)

public:
    static Core *instance();
    static Core *create(QQmlEngine *engine, QJSEngine *);

    // Starts the core. extra are further command-line arguments (tests use a data directory).
    bool start(const QStringList &extra = {});
    // Closes the core's input and waits for it to write what is unsaved.
    void stop();
    bool running() const { return m_process.state() == QProcess::Running; }

    // Calls a method. done(result, error) gets error = null or {message, code}.
    Q_INVOKABLE void call(const QString &method, const QJSValue &params = {}, const QJSValue &done = {});

    // Drops what is left of an account: the answers still to come, the pictures and the clipboard.
    Q_INVOKABLE void forget();
    Q_INVOKABLE void copy(const QString &text);

    // Keeps a picture for image://picture/<id>, in memory only.
    Q_INVOKABLE bool putPicture(const QString &id, const QString &base64);

Q_SIGNALS:
    void event(const QString &kind, const QString &id, const QString &to, const QString &text);
    void runningChanged();

private:
    Core();
    void read();
    void fail();

    QProcess m_process;
    QByteArray m_buffer;
    QHash<qint64, QJSValue> m_waiting;
    qint64 m_next = 0;
    QString m_copied; // what copy() put on the clipboard
    QQmlEngine *m_engine = nullptr;
    bool m_stopping = false;
};
