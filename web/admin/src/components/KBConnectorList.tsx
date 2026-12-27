import { Alert, Button, Skeleton, Table } from 'antd'
import { useQuery } from '@tanstack/react-query'
import { listConnectors, type KBConnector } from '@/api/kb'

function sourceConfig(source: KBConnector): string {
  if (source.connector_kind === 'markdown_folder') {
    try {
      const config = JSON.parse(source.config_json)
      if (typeof config?.root_path === 'string') return config.root_path
    } catch {
      // 旧配置可能不是 JSON，保留原文供查看。
    }
  }
  return source.config_json
}

export function KBConnectorList({ userID, workspaceID, kbID }: {
  userID: string; workspaceID: string; kbID: string
}) {
  const query = useQuery({
    queryKey: ['kb-connectors', userID, workspaceID, kbID],
    queryFn: ({ signal }) => listConnectors(workspaceID, kbID, signal),
    retry: false, refetchOnMount: 'always',
  })
  return <section aria-label="资料来源">
    <div className="page-heading">
      <Button size="small" onClick={() => void query.refetch()} loading={query.isFetching}>刷新来源</Button>
    </div>
    {query.isError ? <Alert type="error" showIcon message="无法读取资料来源，请确认访问权限后重试" />
      : !query.isFetchedAfterMount || query.isPending ? <Skeleton active />
      : <Table<KBConnector> rowKey="id" size="small" dataSource={query.data} pagination={false}
        locale={{ emptyText: '该知识库尚未绑定资料来源' }} columns={[
          { title: '来源类型', dataIndex: 'connector_kind', render: (kind: string) => kind === 'markdown_folder' ? 'Markdown 目录' : kind },
          { title: '来源配置', render: (_, source) => <code>{sourceConfig(source)}</code> },
          { title: '上次同步', dataIndex: 'last_sync_at', render: (value?: string) =>
            value ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : '暂无记录' },
        ]} />}
  </section>
}
