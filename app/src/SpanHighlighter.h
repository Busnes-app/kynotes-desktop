#pragma once

#include <QColor>
#include <QQmlEngine>
#include <QQuickTextDocument>
#include <QSyntaxHighlighter>
#include <QVariantList>

// Draws a block's bold, italic, links and so on over a plain-text TextEdit. The text itself stays
// plain, so what is typed and what is stored line up character by character.
class SpanHighlighter : public QSyntaxHighlighter
{
    Q_OBJECT
    QML_ELEMENT
    Q_PROPERTY(QQuickTextDocument *target READ target WRITE setTarget NOTIFY changed)
    Q_PROPERTY(QVariantList spans READ spans WRITE setSpans NOTIFY changed)
    Q_PROPERTY(QColor linkColour MEMBER m_link WRITE setLink NOTIFY changed)
    Q_PROPERTY(QColor softColour MEMBER m_soft WRITE setSoft NOTIFY changed)
    Q_PROPERTY(QString mono MEMBER m_mono NOTIFY changed)

public:
    explicit SpanHighlighter(QObject *parent = nullptr) : QSyntaxHighlighter(parent) {}
    QQuickTextDocument *target() const { return m_target; }
    void setTarget(QQuickTextDocument *target);
    QVariantList spans() const { return m_spans; }
    void setSpans(const QVariantList &spans);
    void setLink(const QColor &c);
    void setSoft(const QColor &c);

    // The text exactly as typed. TextEdit.text turns no-break spaces into spaces.
    Q_INVOKABLE QString raw() const;

Q_SIGNALS:
    void changed();

protected:
    void highlightBlock(const QString &text) override;

private:
    QQuickTextDocument *m_target = nullptr;
    QVariantList m_spans;
    QColor m_link, m_soft;
    QString m_mono;
};
