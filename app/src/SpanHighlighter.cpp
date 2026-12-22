#include "SpanHighlighter.h"

#include <QTextDocument>

void SpanHighlighter::setTarget(QQuickTextDocument *target)
{
    m_target = target;
    setDocument(target ? target->textDocument() : nullptr);
    Q_EMIT changed();
}

void SpanHighlighter::setSpans(const QVariantList &spans)
{
    if (spans == m_spans)
        return;
    m_spans = spans;
    Q_EMIT changed();
    rehighlight();
}

void SpanHighlighter::setLink(const QColor &c)
{
    m_link = c;
    Q_EMIT changed();
    rehighlight();
}

void SpanHighlighter::setSoft(const QColor &c)
{
    m_soft = c;
    Q_EMIT changed();
    rehighlight();
}

QString SpanHighlighter::raw() const
{
    if (!document())
        return {};
    QString text = document()->toRawText();
    text.replace(QChar::ParagraphSeparator, QLatin1Char('\n'));
    text.replace(QChar::LineSeparator, QLatin1Char('\n'));
    return text;
}

void SpanHighlighter::highlightBlock(const QString &text)
{
    const int from = currentBlock().position();
    for (const QVariant &v : std::as_const(m_spans)) {
        const QVariantMap s = v.toMap();
        const int start = qMax(s.value(QStringLiteral("start")).toInt() - from, 0);
        const int end = qMin(s.value(QStringLiteral("end")).toInt() - from, int(text.size()));
        if (start >= end)
            continue;
        const auto on = [&s](const char *key) { return s.value(QLatin1String(key)).toBool(); };
        QTextCharFormat f;
        if (on("bold"))
            f.setFontWeight(QFont::Bold);
        if (on("italic"))
            f.setFontItalic(true);
        if (on("strike"))
            f.setFontStrikeOut(true);
        if (on("underline"))
            f.setFontUnderline(true);
        if (on("code")) {
            f.setFontFamilies({m_mono});
            f.setBackground(m_soft);
        }
        if (!s.value(QStringLiteral("href")).toString().isEmpty()) {
            f.setForeground(m_link);
            f.setFontUnderline(true);
        }
        if (!s.value(QStringLiteral("item")).toString().isEmpty())
            f.setBackground(m_soft);
        setFormat(start, end - start, f);
    }
}
