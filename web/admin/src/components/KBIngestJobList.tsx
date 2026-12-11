import { useQuery } from '@tanstack/react-query'
import { Alert, Button, Skeleton, Table, Tag, Typography } from 'antd'
import { listIngestJobs, type KBIngestJob } from '@/api/kb'

const stages: Record<string, string> = {
  queued: '排队', parse: '解析', chunk: '切分', embed: '向量化', index: '索引', done: '已完成', superseded: '已有更新版本',
}

function formatTime(value?: string) {
  return value ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : '—'
}

export function KBIngestJobList({ userID, workspaceID, kbID }: {
  userID: string; workspaceID: string; kbID: string
}) {
  const query = useQuery({
    queryKey: ['kb-ingest-jobs', userID, workspaceID, kbID],
    queryFn: ({ signal }) => listIngestJobs(workspaceID, kbID, signal),
    retry: false, refetchOnMount: 'always',
  })
  const ready = query.isSuccess && query.isFetchedAfterMount
  return <section aria-label="摄取任务列表">
    <div className="page-heading">
      {ready && <span>共 {query.data.length} 条任务 · 已完成 {query.data.filter(job => job.stage === 'done').length} 条</span>}
      <Button size="small" onClick={() => void query.refetch()} loading={query.isFetching}>刷新任务</Button>
    </div>
    {query.isError ? <Alert type="error" showIcon message="无法读取摄取任务，请确认访问权限后重试" />
      : !ready ? <Skeleton active />
      : <Table<KBIngestJob> size="small" rowKey="id" dataSource={query.data}
        pagination={{ pageSize: 10, hideOnSinglePage: true }} locale={{ emptyText: '该知识库暂无摄取任务' }}
        columns={[
          { title: '文档 ID', dataIndex: 'doc_id', ellipsis: true },
          { title: '阶段', dataIndex: 'stage', render: (stage: string, job) =>
            <Tag color={job.error ? 'red' : stage === 'done' ? 'green' : 'blue'}>{stages[stage] ?? stage}</Tag> },
          { title: '重试次数', dataIndex: 'retries', width: 86 },
          { title: '错误信息', dataIndex: 'error', render: (error?: string) =>
            error ? <Typography.Text type="danger">{error}</Typography.Text> : '—' },
          { title: '开始时间', dataIndex: 'started_at', render: (value: string) => formatTime(value) },
          { title: '完成时间', dataIndex: 'finished_at', render: (value?: string) => formatTime(value) },
        ]} />}
  </section>
}
