#pragma once

#include <QJSValue>
#include <QObject>
#include <QPointer>
#include <QQmlEngine>
#include <deque>
#include <memory>

class QEvent;

// Holds the keyboard while blocks are moving. What is typed meanwhile, on a real or an on-screen
// keyboard, reaches the window afterwards, whole and in the order it came: replaced, deleted and
// pasted text as well as letters. So it lands where it would have landed on a faster machine.
class InputHold : public QObject
{
    Q_OBJECT
    QML_ELEMENT
    Q_PROPERTY(bool holding READ holding WRITE setHolding NOTIFY changed)

public:
    using QObject::QObject;
    bool holding() const { return m_holding; }
    void setHolding(bool holding);

    // Runs step in its place among the keys; at once when nothing is held.
    Q_INVOKABLE void later(const QJSValue &step);
    // Drops what is held: its page or its account is gone.
    Q_INVOKABLE void clear() { m_held.clear(); }

    bool eventFilter(QObject *target, QEvent *event) override;

Q_SIGNALS:
    void changed();

private:
    struct Held {
        std::unique_ptr<QEvent> event; // or
        QJSValue step;
        QPointer<QObject> window; // of a key; other input goes to whatever has the focus then
    };
    void replay();

    std::deque<Held> m_held;
    bool m_holding = false;
    bool m_replaying = false;
};
