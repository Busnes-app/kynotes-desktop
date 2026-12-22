#pragma once

#include <QAbstractListModel>
#include <QQmlEngine>
#include <QVariantMap>

// A page's blocks for the editor. replace() changes only the rows that differ, so the block the
// user is typing in keeps its cursor.
class BlockModel : public QAbstractListModel
{
    Q_OBJECT
    QML_ELEMENT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)

public:
    using QAbstractListModel::QAbstractListModel;
    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    Q_INVOKABLE void replace(const QVariantList &blocks);
    Q_INVOKABLE QVariantMap get(int row) const { return row >= 0 && row < m_rows.size() ? m_rows[row] : QVariantMap(); }
    Q_INVOKABLE int find(const QString &path) const;

Q_SIGNALS:
    void countChanged();

private:
    QList<QVariantMap> m_rows;
};
