import { useState } from 'react'
import { PlusOutlined } from '@ant-design/icons'
import { Alert, App, Button, Empty, Form, Input, Modal, Skeleton, Table, Tabs, Tag } from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Redirect } from 'wouter'
import { isAxiosError } from 'axios'
import { getWorkspaceContext, getWorkspaceSelectionError } from '@/api/iam'
import { createKB, listKBs, type CreateKBInput } from '@/api/kb'
import { KBIngestJobList } from '@/components/KBIngestJobList'
import { KBDocumentList } from '@/components/KBDocumentList'
import { KBSearchPanel } from '@/components/KBSearchPanel'
import { KBMarkdownSync } from '@/components/KBMarkdownSync'
import { KBConnectorList } from '@/components/KBConnectorList'
import { ResourceHeading } from '@/components/ResourceBrowser'
import { isSessionValid, useAuthStore } from '@/store/authStore'

export function KBsPage({ kbID }: { kbID?: string }) {
  const session = useAuthStore()
  if (!isSessionValid(session) || !session.user || !session.token) return <Redirect to="/login" />
  if (!session.workspaceId) return <section>
    <ResourceHeading id="kbs-heading" title="知识库" />
    <Empty description="请先选择工作空间"><Link href="/workspaces">前往选择空间</Link></Empty>
  </section>
  return <WorkspaceKBs key={session.token + session.workspaceId} token={session.token}
    userID={session.user.id} workspaceID={session.workspaceId} kbID={kbID} />
}

const statuses: Record<string, string> = { active: '可用', indexing: '索引中', error: '异常' }

function WorkspaceKBs({ userID, workspaceID, token, kbID }: { userID: string; workspaceID: string; token: string; kbID?: string }) {
  const [open, setOpen] = useState(false)
  const [form] = Form.useForm<CreateKBInput>()
  const { message } = App.useApp()
  const cache = useQueryClient()
  const key = ['kbs', userID, workspaceID]
  const context = useQuery({
    queryKey: ['workspace-context', userID, workspaceID],
    queryFn: async ({ signal }) => {
      const result = await getWorkspaceContext(workspaceID, signal)
      if (result.user_id !== userID) throw new Error('当前身份已变化，请重新登录')
      return result
    },
    retry: false, refetchOnMount: 'always',
  })
  const role = context.isFetchedAfterMount && context.isSuccess
    ? context.data.workspace_role : undefined
  const writable = role === 'owner' || role === 'admin' || role === 'editor'
  const list = useQuery({ queryKey: key, queryFn: ({ signal }) => listKBs(workspaceID, signal),
    enabled: !!role, retry: false, refetchOnMount: 'always' })
  const create = useMutation({
    mutationFn: (input: CreateKBInput) => createKB(workspaceID, input),
    onSuccess: () => {
      void cache.invalidateQueries({ queryKey: key })
      const current = useAuthStore.getState()
      if (current.token !== token || current.workspaceId !== workspaceID) return
      setOpen(false)
      void message.success('知识库已创建')
    },
    onError: error => {
      if (isAxiosError(error) && error.response?.status === 403) void context.refetch()
    },
  })
  const selected = kbID && list.data?.find(base => base.id === kbID)
  return <section aria-labelledby="kbs-heading">
    <ResourceHeading id="kbs-heading" title="知识库" workspaceID={workspaceID} role={role} />
    {context.isError ? <Alert type="error" showIcon message={getWorkspaceSelectionError(context.error)}
      action={<Link href="/workspaces">重新选择空间</Link>} />
      : !role ? <Skeleton active />
      : kbID ? (
        list.isError ? <Alert type="error" showIcon message="无法读取知识库列表" action={<Button onClick={() => void list.refetch()}>重试</Button>} />
          : list.isPending || !list.isFetchedAfterMount ? <Skeleton active />
          : selected ? <section key={selected.id} aria-label={selected.name}>
            <Link href="/kbs">返回知识库列表</Link>
            <h3>{selected.name}</h3>
            <Tabs defaultActiveKey="connectors" items={[
              { key: 'connectors', label: '资料来源', children:
                <>
                  {writable && <KBMarkdownSync userID={userID} workspaceID={workspaceID} kbID={selected.id} />}
                  <KBConnectorList userID={userID} workspaceID={workspaceID} kbID={selected.id} />
                </> },
              ...(writable || role === 'member' ? [{ key: 'search', label: '检索对比', children:
                <KBSearchPanel workspaceID={workspaceID} kbID={selected.id} onForbidden={() => void context.refetch()} /> }] : []),
              { key: 'documents', label: '文档', children:
                <KBDocumentList userID={userID} workspaceID={workspaceID} kbID={selected.id} /> },
              { key: 'jobs', label: '摄取任务', children:
                <KBIngestJobList userID={userID} workspaceID={workspaceID} kbID={selected.id} /> },
            ]} />
          </section>
          : <Alert type="warning" showIcon message="当前空间中找不到该知识库" action={<Link href="/kbs">返回知识库列表</Link>} />
      )
      : <>
        {writable && <div className="page-heading"><Button type="primary" icon={<PlusOutlined aria-hidden="true" />} onClick={() => {
          create.reset(); setOpen(true)
        }}>新建知识库</Button></div>}
        {list.isError ? <Alert type="error" showIcon message="无法读取知识库列表"
          action={<Button onClick={() => void list.refetch()}>重试</Button>} />
          : <Table rowKey="id" size="small" loading={list.isPending} dataSource={list.data}
            pagination={{ pageSize: 10, hideOnSinglePage: true }} locale={{ emptyText: '当前空间暂无知识库' }}
            columns={[
              { title: '名称', dataIndex: 'name', render: (name: string, base) => <Link href={`/kbs/${base.id}`}>{name}</Link> },
              { title: '嵌入模型', dataIndex: 'embedding_model', render: (value: string) => value || '—' },
              { title: '状态', dataIndex: 'status', render: (value: string) =>
                <Tag color={({ active: 'green', indexing: 'blue', error: 'red' } as Record<string, string>)[value]}>{statuses[value] ?? value}</Tag> },
              { title: '创建时间', dataIndex: 'created_at', render: (value: string) => new Date(value).toLocaleString('zh-CN', { hour12: false }) },
            ]} />}
      </>}
    <Modal title="新建知识库" open={open && writable} okText="创建" cancelText="取消" confirmLoading={create.isPending}
      onOk={() => form.submit()} onCancel={() => { if (!create.isPending) setOpen(false) }} destroyOnHidden>
      <Form form={form} layout="vertical" preserve={false} initialValues={{ embedding_model: 'local' }}
        onFinish={values => {
          if (writable && !create.isPending) create.mutate({ name: values.name.trim(), embedding_model: values.embedding_model?.trim() })
        }}>
        <Form.Item label="名称" name="name" rules={[{ required: true, whitespace: true, message: '请输入知识库名称' }]}>
          <Input autoFocus placeholder="售后手册" />
        </Form.Item>
        <Form.Item label="嵌入模型" name="embedding_model"><Input /></Form.Item>
        {create.isError && <Alert showIcon type="error" message="创建失败，请确认空间权限和服务状态后重试" />}
      </Form>
    </Modal>
  </section>
}
