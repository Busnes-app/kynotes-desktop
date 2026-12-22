#include "BlockModel.h"

namespace
{
const QList<QByteArray> kRoles{"path", "depth", "type", "text", "spans", "editable", "level", "checked", "ordinal", "language", "url", "name"};
}

int BlockModel::rowCount(const QModelIndex &parent) const
{
    return parent.isValid() ? 0 : int(m_rows.size());
}

QHash<int, QByteArray> BlockModel::roleNames() const
{
    QHash<int, QByteArray> out;
    for (int i = 0; i < kRoles.size(); ++i)
        out.insert(Qt::UserRole + i, "b_" + kRoles[i]);
    return out;
}

QVariant BlockModel::data(const QModelIndex &index, int role) const
{
    const int column = role - Qt::UserRole;
    if (!index.isValid() || index.row() >= m_rows.size() || column < 0 || column >= kRoles.size())
        return {};
    const QByteArray &name = kRoles[column];
    const QVariant value = m_rows[index.row()].value(QString::fromLatin1(name));
    if (value.isValid())
        return value;
    if (name == "checked" || name == "editable")
        return false;
    if (name == "depth" || name == "level" || name == "ordinal")
        return 0;
    if (name == "spans")
        return QVariantList();
    return QString();
}

void BlockModel::replace(const QVariantList &blocks)
{
    QList<QVariantMap> next;
    next.reserve(blocks.size());
    for (const QVariant &b : blocks)
        next.append(b.toMap());

    // Rows that differ sit between an equal start and an equal end. Paths shift with position, so
    // the end is compared without them and then refreshed.
    const auto same = [](QVariantMap a, QVariantMap b) {
        a.remove(QStringLiteral("path"));
        b.remove(QStringLiteral("path"));
        return a == b;
    };
    const qsizetype shorter = qMin(m_rows.size(), next.size());
    qsizetype head = 0, tail = 0;
    while (head < shorter && m_rows[head] == next[head])
        ++head;
    while (tail < shorter - head && same(m_rows[m_rows.size() - 1 - tail], next[next.size() - 1 - tail]))
        ++tail;
    const qsizetype before = m_rows.size() - head - tail, after = next.size() - head - tail;
    const qsizetype kept = qMin(before, after);
    const bool resized = before != after;
    if (after > before) {
        beginInsertRows({}, int(head + kept), int(head + after - 1));
        m_rows = next;
        endInsertRows();
    } else if (before > after) {
        beginRemoveRows({}, int(head + kept), int(head + before - 1));
        m_rows = next;
        endRemoveRows();
    } else {
        m_rows = next;
    }
    if (kept > 0)
        Q_EMIT dataChanged(index(int(head)), index(int(head + kept - 1)));
    if (tail > 0)
        Q_EMIT dataChanged(index(int(m_rows.size() - tail)), index(int(m_rows.size() - 1)));
    if (resized)
        Q_EMIT countChanged();
}

int BlockModel::find(const QString &path) const
{
    for (int i = 0; i < m_rows.size(); ++i) {
        if (m_rows[i].value(QStringLiteral("path")).toString() == path)
            return i;
    }
    return -1;
}
