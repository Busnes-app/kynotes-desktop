#include "InputHold.h"

#include <QDebug>
#include <QGuiApplication>
#include <QInputMethodEvent>
#include <QKeyEvent>
#include <QQuickWindow>

void InputHold::setHolding(bool holding)
{
    if (holding == m_holding)
        return;
    m_holding = holding;
    if (holding)
        qGuiApp->installEventFilter(this);
    else
        qGuiApp->removeEventFilter(this);
    Q_EMIT changed();
    if (!holding)
        replay();
}

void InputHold::later(const QJSValue &step)
{
    m_held.push_back({nullptr, step, nullptr});
    if (!m_holding)
        replay();
}

bool InputHold::eventFilter(QObject *target, QEvent *event)
{
    switch (event->type()) {
    case QEvent::KeyPress:
    case QEvent::KeyRelease:
        if (!qobject_cast<QQuickWindow *>(target))
            return false;
        break;
    case QEvent::InputMethod:
        if (target != QGuiApplication::focusObject())
            return false;
        break;
    default:
        return false;
    }
    m_held.push_back({std::unique_ptr<QEvent>(event->clone()), {}, target});
    event->accept();
    return true;
}

// One of the held keys can move blocks again: then the rest waits for that.
void InputHold::replay()
{
    if (m_replaying)
        return;
    m_replaying = true;
    while (!m_holding && !m_held.empty()) {
        Held next = std::move(m_held.front());
        m_held.pop_front();
        if (!next.event) {
            const QJSValue result = next.step.call();
            if (result.isError())
                qWarning() << "QML:" << result.toString();
        } else if (QObject *to = next.event->type() == QEvent::InputMethod ? QGuiApplication::focusObject() : next.window.data()) {
            QCoreApplication::sendEvent(to, next.event.get());
        }
    }
    m_replaying = false;
}
