import { useQuery } from '@tanstack/react-query'
import { Alert, Button, Skeleton, Table, Tag } from 'antd'
import { listDocuments, type KBDocument } from '@/api/kb'

const statusLabels: Record<string, string> = { pending: '待处理', processed: '已处理', error: '处理失败' }
const statusColors: Record<string, string> = { processed: 'green', error: 'red' }

export function KBDocumentList({ userID, workspaceID, kbID }: {
  userID: string; workspaceID: string; kbID: string
}) {
  const query = useQuery({
    queryKey: ['kb-documents', userID, workspaceID, kbID],
    queryFn: ({ signal }) => listDocuments(workspaceID, kbID, signal),
    retry: false, refetchOnMount: 'always',
  })
  return <section aria-label="文档列表">
    <div className="page-heading">
      <Button size="small" onClick={() => void query.refetch()} loading={query.isFetching}>刷新文档</Button>
    </div>
    {query.isError ? <Alert type="error" showIcon message="无法读取文档列表，请确认访问权限后重试" />
      : query.isPending || !query.isFetchedAfterMount ? <Skeleton active />
      : <Table<KBDocument> rowKey="id" size="small" dataSource={query.data}
        pagination={{ pageSize: 10, hideOnSinglePage: true }} locale={{ emptyText: '该知识库暂无文档记录' }}
        columns={[
          { title: '来源路径', dataIndex: 'source_uri', ellipsis: true },
          { title: '来源类型', dataIndex: 'source_type', render: (type: string) =>
            ({ connector: '连接器', upload: '上传' } as Record<string, string>)[type] ?? type },
          { title: '分级', dataIndex: 'classification' },
          { title: '处理状态', dataIndex: 'status', render: (status: string) =>
            <Tag color={statusColors[status]}>{statusLabels[status] ?? status}</Tag> },
          { title: '摄取时间', dataIndex: 'ingested_at', render: (time?: string) =>
            time ? new Date(time).toLocaleString('zh-CN', { hour12: false }) : '—' },
        ]} />}
  </section>
}
