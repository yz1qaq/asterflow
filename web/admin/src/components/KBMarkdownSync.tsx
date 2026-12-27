import { Alert, Button, Form, Input } from 'antd'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { syncMarkdownFolder } from '@/api/kb'

function syncErrorMessage(error: unknown) {
  if (isAxiosError(error)) {
    const status = error.response?.status
    const reason = error.response?.data?.error
    if (status === 400 && typeof reason === 'string') {
      if (reason.endsWith('directory does not exist')) return '服务器上找不到这个目录，请检查路径。'
      if (reason.endsWith('directory is not allowed')) return '目录超出允许范围，请选择已开放的目录。'
      if (reason.endsWith('expected a markdown directory')) return '请输入目录路径，不能选择单个文件。'
      if (reason.endsWith('no markdown directory configured')) return '服务端尚未配置可同步的目录。'
    }
    if (status === 403) return '当前角色无权同步目录。'
    if (status === 404) return '当前空间中找不到该知识库。'
  }
  return '未能确认同步结果，请查看文档列表后重试。'
}

export function KBMarkdownSync({ userID, workspaceID, kbID }: {
  userID: string; workspaceID: string; kbID: string
}) {
  const cache = useQueryClient()
  const sync = useMutation({
    mutationFn: (path: string) => syncMarkdownFolder(workspaceID, kbID, path),
    retry: false,
    onError: error => {
      if (isAxiosError(error) && error.response?.status === 403) {
        void cache.invalidateQueries({ queryKey: ['workspace-context', userID, workspaceID] })
      }
    },
    onSettled: () => {
      // 即使后续某篇投递失败，先前的文档记录也可能已写入。
      void cache.invalidateQueries({ queryKey: ['kb-documents', userID, workspaceID, kbID] })
      void cache.invalidateQueries({ queryKey: ['kb-ingest-jobs', userID, workspaceID, kbID] })
    },
  })

  return <section aria-label="同步 Markdown 目录" className="kb-markdown-sync">
    <Form<{ path: string }> layout="inline" disabled={sync.isPending}
      onValuesChange={() => sync.reset()}
      onFinish={({ path }) => { if (!sync.isPending) sync.mutate(path.trim()) }}>
      <Form.Item name="path" label="服务端目录"
        rules={[{ required: true, whitespace: true, message: '请输入服务端目录' }]}>
        <Input placeholder="例如 projects/refund" autoComplete="off" />
      </Form.Item>
      <Button type="primary" htmlType="submit" loading={sync.isPending}>同步目录</Button>
    </Form>
    {sync.data && <Alert type="success" role="status" showIcon message={
      `扫描 ${sync.data.listed} 篇 · 已投递 ${sync.data.ingested} 篇 · 跳过 ${sync.data.skipped} 篇`
    } />}
    {sync.isError && <Alert role="alert" type="error" showIcon message={syncErrorMessage(sync.error)} />}
  </section>
}
