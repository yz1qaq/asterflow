import { useState } from 'react'
import { PlusOutlined } from '@ant-design/icons'
import { Alert, App, Button, Collapse, Empty, Form, Input, Modal, Select, Skeleton, Table, Tag } from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { Link, Redirect } from 'wouter'
import { listAgents } from '@/api/agents'
import { getWorkspaceContext, getWorkspaceSelectionError } from '@/api/iam'
import { createSkill, createSkillVersion, listSkills, listSkillVersions, publishSkill, subscribeSkill, type SkillVersion } from '@/api/skills'
import { ResourceHeading } from '@/components/ResourceBrowser'
import { isSessionValid, useAuthStore } from '@/store/authStore'
import './SkillsPage.css'

type Draft = { category: string; header: string; body: string }

const initialDraft: Draft = {
  category: 'orders',
  header: 'name: order_exception_triage\ndescription: 排查订单履约异常\nallowed-tools:\n  - get_order',
  body: '## 排查步骤\n\n1. 使用 `get_order` 查询订单状态。\n2. 根据查询结果说明异常原因。',
}

export function SkillsPage({ skillID }: { skillID?: string }) {
  const session = useAuthStore()
  if (!isSessionValid(session) || !session.user || !session.token) return <Redirect to="/login" />
  if (!session.workspaceId) return <section><ResourceHeading id="skills-heading" title="技能管理" />
    <Empty description="请先选择工作空间"><Link href="/workspaces">前往选择空间</Link></Empty></section>
  return <WorkspaceSkills key={[session.token, session.workspaceId, skillID].join('/')} skillID={skillID} token={session.token}
    workspaceID={session.workspaceId} userID={session.user.id} />
}

function joinSkillMD(draft: Draft) {
  return `---\n${draft.header.trim()}\n---\n${draft.body ?? ''}`
}

function WorkspaceSkills({ token, workspaceID, userID, skillID }: { token: string; workspaceID: string; userID: string; skillID?: string }) {
  const cache = useQueryClient()
  const { message } = App.useApp()
  const [open, setOpen] = useState(false)
  const key = ['skills', userID, workspaceID]
  const scope = useQuery({
    queryKey: ['workspace-context', userID, workspaceID],
    queryFn: async ({ signal }) => {
      const context = await getWorkspaceContext(workspaceID, signal)
      if (context.user_id !== userID) throw new Error('当前身份已变化，请重新登录')
      return context
    },
    retry: false, refetchOnMount: 'always',
  })
  const role = scope.isFetchedAfterMount && scope.isSuccess ? scope.data.workspace_role : undefined
  const writable = role === 'owner' || role === 'admin' || role === 'editor'
  const list = useQuery({ queryKey: key, queryFn: ({ signal }) => listSkills(workspaceID, signal),
    enabled: !!role, retry: false, refetchOnMount: 'always' })
  const create = useMutation({
    mutationFn: (draft: Draft) => createSkill(workspaceID, {
      category: draft.category.trim(), skill_md: joinSkillMD(draft),
    }),
    onSuccess: ({ skill, version }) => {
      void cache.invalidateQueries({ queryKey: key })
      const current = useAuthStore.getState()
      if (current.token !== token || current.workspaceId !== workspaceID) return
      setOpen(false)
      void message.success(`${skill.name} · v${version.version} 草稿已创建`)
    },
    onError: error => {
      if (isAxiosError(error) && error.response?.status === 403) void scope.refetch()
    },
  })
  return <section aria-labelledby="skills-heading">
    <ResourceHeading id="skills-heading" title={skillID ? (role && list.data?.find(item => item.id === skillID)?.name || '技能详情') : '技能管理'} workspaceID={workspaceID} role={role} />
    {scope.isError ? <Alert type="error" showIcon message={getWorkspaceSelectionError(scope.error)}
      action={<Link href="/workspaces">重新选择空间</Link>} /> : !role ? <Skeleton active /> : skillID
      ? <SkillVersions workspaceID={workspaceID} userID={userID} skillID={skillID} writable={writable}
          onForbidden={() => void scope.refetch()} />
      : <>
      {writable && <div className="page-heading"><Button type="primary" icon={<PlusOutlined />}
        onClick={() => { create.reset(); setOpen(true) }}>新建技能</Button></div>}
      {list.isError ? <Alert type="error" showIcon message="无法读取技能列表"
        action={<Button onClick={() => void list.refetch()}>重试</Button>} />
        : <Table rowKey="id" size="small" loading={list.isPending} dataSource={list.data}
          locale={{ emptyText: '当前空间暂无技能' }} pagination={{ pageSize: 10, hideOnSinglePage: true }}
          columns={[
            { title: '名称', dataIndex: 'name', render: (name, skill) => <Link href={`/skills/${skill.id}`}>{name}</Link> },
            { title: '分类', dataIndex: 'category', render: value => value || '—' },
            { title: '创建时间', dataIndex: 'created_at', render: value => new Date(value).toLocaleString('zh-CN', { hour12: false }) },
          ]} />}
    </>}
    {open && writable && <DraftEditor title="新建技能" initial={initialDraft} showCategory
      pending={create.isPending} error={create.error} onClose={() => setOpen(false)}
      onSave={draft => create.mutate(draft)} />}
  </section>
}

function DraftEditor({ title, initial, showCategory = false, pending, error, onClose, onSave }: {
  title: string; initial: Draft; showCategory?: boolean; pending: boolean; error: unknown
  onClose: () => void; onSave: (draft: Draft) => void
}) {
  const [form] = Form.useForm<Draft>()
  const preview = Form.useWatch('body', form) ?? initial.body
  const detail = isAxiosError(error) && error.response?.status === 400 ? error.response.data?.error : undefined
  return <Modal title={title} width={940} open okText={showCategory ? '保存草稿' : '保存为新草稿'}
    cancelText="取消" confirmLoading={pending} onCancel={() => { if (!pending) onClose() }}
    onOk={() => form.submit()}>
    <Form form={form} layout="vertical" initialValues={initial}
      onFinish={draft => { if (!pending) onSave(draft) }}>
      {showCategory && <Form.Item label="分类" name="category"><Input /></Form.Item>}
      <div className="skill-edit-grid"><div>
        <Form.Item label="声明（YAML）" name="header" rules={[{ required: true, whitespace: true, message: '请输入技能声明' }]}>
          <Input.TextArea rows={6} spellCheck={false} />
        </Form.Item>
        <Form.Item label="正文（Markdown）" name="body"><Input.TextArea rows={9} /></Form.Item>
      </div><div><div className="skill-preview-label">正文预览</div>
        <article className="skill-preview" aria-label="正文预览">
          <ReactMarkdown remarkPlugins={[remarkGfm]} disallowedElements={['img']}>{preview}</ReactMarkdown>
        </article>
      </div></div>
      {!!error && <Alert type="error" showIcon message={typeof detail === 'string' ? detail : '保存失败，请检查权限或稍后重试'} />}
    </Form>
  </Modal>
}

// PostgreSQL 保存的是解析后的 JSON。编辑时恢复 ParseSkill 使用的 YAML 键名。
function editableHeader(raw: string) {
  const declaration = JSON.parse(raw)
  if (!declaration || typeof declaration !== 'object' || Array.isArray(declaration)) {
    throw new Error('invalid declaration')
  }
  const yamlKeys: Record<string, string> = {
    allowed_tools: 'allowed-tools', allowed_kbs: 'allowed-kbs',
    disable_model_invocation: 'disable-model-invocation',
  }
  return Object.entries(declaration)
    .map(([key, value]) => `${yamlKeys[key] ?? key}: ${JSON.stringify(value)}`).join('\n') || '{}'
}

function formatDeclaration(raw: string) {
  try { return JSON.stringify(JSON.parse(raw), null, 2) }
  catch { return raw }
}

function publishError(error: unknown) {
  const response = isAxiosError(error) ? error.response : undefined
  if (response?.status === 400) {
    const detail = response.data?.error
    return typeof detail === 'string' && detail ? detail.replace(/^invalid skill: /, '') : '请检查技能声明和正文'
  }
  if (response?.status === 403) return '没有发布权限，请检查当前空间角色'
  if (response?.status === 404) return '当前空间找不到这个技能版本'
  return '无法确认发布结果，请刷新版本记录后重试'
}

function subscribeError(error: unknown) {
  const response = isAxiosError(error) ? error.response : undefined
  if (response?.data?.code === 'agent_dev_changed') {
    return 'dev 已被其他操作更新。再次提交将基于当前 dev 版本。'
  }
  if (response?.data?.code === 'skill_subscription_save_failed') {
    return '技能已绑定到 Agent，订阅记录保存失败。请对同一 Agent 重试。'
  }
  if (response?.status === 403) return '当前空间角色没有订阅权限'
  if (response?.status === 404) {
    return response.data?.error === 'agent environment is not bound'
      ? '该 Agent 尚未绑定 dev 版本'
      : '当前空间找不到所选技能版本、Agent 或其引用的资源'
  }
  if (response?.status === 400) {
    const detail = response.data?.error
    return typeof detail === 'string' && detail ? detail : '请检查 Agent 的技能及权限配置'
  }
  return '无法确认订阅结果，请对同一 Agent 重试'
}

function SubscribeDialog({ workspaceID, userID, skillID, version, onClose, onForbidden }: {
  workspaceID: string; userID: string; skillID: string; version: SkillVersion
  onClose: () => void; onForbidden: () => void
}) {
  const cache = useQueryClient()
  const { message } = App.useApp()
  const [agentID, setAgentID] = useState<string>()
  const agentsKey = ['agents', userID, workspaceID]
  const agents = useQuery({
    queryKey: agentsKey, queryFn: ({ signal }) => listAgents(workspaceID, signal),
    retry: false, refetchOnMount: 'always',
  })
  const available = agents.isSuccess && agents.isFetchedAfterMount ? agents.data : []
  const selected = available.find(agent => agent.id === agentID)
  const subscription = useMutation({
    mutationFn: (id: string) => subscribeSkill(workspaceID, skillID, version.id, id),
    onSettled: (_, __, id) => {
      // 接口可能已经提交 dev，再写订阅记录失败。两种结果都重新读取 Agent 状态。
      void cache.invalidateQueries({ queryKey: ['agent-versions', userID, workspaceID, id] })
      void cache.invalidateQueries({ queryKey: ['agent-envs', userID, workspaceID, id] })
    },
    onSuccess: (bound, id) => {
      const name = available.find(agent => agent.id === id)?.name ?? 'Agent'
      void message.success(`${name} 的 dev 已绑定技能 v${version.version}（Agent v${bound.version}）`)
      onClose()
    },
    onError: error => {
      if (isAxiosError(error) && error.response?.status === 403) onForbidden()
    },
    retry: false,
  })
  const agentListError = isAxiosError(agents.error) && agents.error.response?.status === 403
  return <Modal open title={`订阅技能 v${version.version}`} okText={subscription.isError ? '重试订阅' : '确认订阅'}
    cancelText="取消" confirmLoading={subscription.isPending} okButtonProps={{ disabled: !selected }}
    onCancel={() => { if (!subscription.isPending) onClose() }}
    onOk={() => { if (selected && !subscription.isPending) subscription.mutate(selected.id) }}>
    <Form layout="vertical">
      <Form.Item label="目标 Agent" htmlFor="skill-subscribe-agent">
        <Select id="skill-subscribe-agent" placeholder="选择当前工作空间的 Agent" showSearch optionFilterProp="label"
          value={agentID} loading={agents.isFetching} disabled={subscription.isPending || !available.length}
          options={available.map(agent => ({ value: agent.id, label: agent.name }))}
          onChange={id => { subscription.reset(); setAgentID(id) }} />
      </Form.Item>
    </Form>
    {agents.isError ? <Alert type="error" showIcon
      message={agentListError ? '当前角色无法查看 Agent 列表' : '无法读取 Agent 列表'}
      action={<Button onClick={() => void agents.refetch()}>重试</Button>} />
      : agents.isFetchedAfterMount && !available.length ? <Alert type="info" showIcon
        message="当前空间暂无 Agent" action={<Link href="/agents">前往 Agent 管理</Link>} />
      : <p>此技能将绑定到目标 Agent 的 dev 版本。已有会话继续使用创建时选定的版本。</p>}
    {subscription.isError && <Alert type="error" showIcon message={subscribeError(subscription.error)} />}
  </Modal>
}

function SkillVersions({ workspaceID, userID, skillID, writable, onForbidden }: {
  workspaceID: string; userID: string; skillID: string; writable: boolean; onForbidden: () => void
}) {
  const cache = useQueryClient()
  const { message } = App.useApp()
  const [editor, setEditor] = useState<{ version: number; draft: Draft } | null>(null)
  const [subscribing, setSubscribing] = useState<SkillVersion | null>(null)
  const [active, setActive] = useState<string[]>()
  const key = ['skill-versions', userID, workspaceID, skillID]
  const append = useMutation({
    mutationFn: (draft: Draft) => createSkillVersion(workspaceID, skillID, joinSkillMD(draft)),
    onSuccess: saved => {
      cache.setQueryData<SkillVersion[]>(key, current => [
        ...(current ?? []).filter(item => item.id !== saved.id), saved,
      ])
      void cache.invalidateQueries({ queryKey: key })
      setActive([saved.id])
      setEditor(null)
    },
    onError: error => {
      if (isAxiosError(error) && error.response?.status === 403) onForbidden()
    },
  })
  const publish = useMutation({
    mutationFn: (version: SkillVersion) => publishSkill(workspaceID, skillID, version.id),
    // 发布响应只有状态，重新读取当前技能的版本列表，保留正在展开的版本。
    onSuccess: () => cache.invalidateQueries({ queryKey: key }),
    onError: error => {
      if (isAxiosError(error) && error.response?.status === 403) onForbidden()
    },
  })
  function editVersion(version: SkillVersion) {
    try {
      const header = editableHeader(version.frontmatter_json)
      append.reset()
      setEditor({ version: version.version, draft: { category: '', header, body: version.body_md } })
    } catch {
      void message.error('无法读取此版本的声明')
    }
  }
  const versions = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => listSkillVersions(workspaceID, skillID, signal),
    retry: false, refetchOnMount: 'always',
  })
  const status = isAxiosError(versions.error) ? versions.error.response?.status : undefined
  const unavailable = status === 404 || status === 403 || status === 400
  const rows = [...(versions.data ?? [])].sort((a, b) => b.version - a.version)
  return <>
    <Link href="/skills">返回技能列表</Link>
    <h3>版本记录</h3>
    {versions.isError ? <Alert type="error" showIcon
      message={unavailable ? '当前空间无法查看此技能' : '无法读取技能版本'}
      action={unavailable ? undefined : <Button onClick={() => void versions.refetch()}>重试</Button>} />
      : !versions.isFetchedAfterMount ? <Skeleton active />
      : !rows.length ? <Empty description="暂无版本" />
      : <Collapse accordion activeKey={active ?? [rows[0].id]} onChange={keys => setActive(Array.isArray(keys) ? keys : [keys])} items={rows.map(version => ({
        key: version.id,
        label: <span>v{version.version} <Tag color={version.status === 'published' ? 'green' : 'default'}>
          {version.status === 'published' ? '已发布' : version.status === 'draft' ? '草稿' : version.status}
        </Tag></span>,
        children: <>
          {writable && <div className="skill-version-actions">
            {version.status === 'draft' && <Button type="primary" aria-label={`发布 v${version.version}`}
              loading={publish.isPending && publish.variables.id === version.id}
              disabled={publish.isPending}
              onClick={() => publish.mutate(version, {
                onSuccess: () => { void message.success(`v${version.version} 已发布`) },
              })}>发布</Button>}
            {version.status === 'published' && <Button type="primary" aria-label={`订阅 v${version.version} 到 Agent`}
              onClick={() => setSubscribing(version)}>订阅到 Agent</Button>}
            <Button aria-label={`基于 v${version.version} 追加草稿`}
              onClick={() => editVersion(version)}>基于此版本追加草稿</Button>
          </div>}
          {version.status === 'draft' && publish.isError && publish.variables.id === version.id &&
            <Alert className="skill-publish-error" type="error" showIcon message={publishError(publish.error)} />}
          <div className="skill-version-grid">
          <section><h4>声明（JSON）</h4><pre>{formatDeclaration(version.frontmatter_json)}</pre></section>
          <section><h4>正文</h4><article aria-label="版本正文">
            {version.body_md ? <ReactMarkdown remarkPlugins={[remarkGfm]} disallowedElements={['img']}>
              {version.body_md}
            </ReactMarkdown> : '暂无正文'}
          </article></section>
        </div></>,
      }))} />}
    {editor && writable && !versions.isError && <DraftEditor title={`基于 v${editor.version} 追加草稿`} initial={editor.draft}
      pending={append.isPending} error={append.error} onClose={() => setEditor(null)}
      onSave={draft => append.mutate(draft)} />}
    {subscribing && writable && <SubscribeDialog workspaceID={workspaceID} userID={userID}
      skillID={skillID} version={subscribing} onClose={() => setSubscribing(null)} onForbidden={onForbidden} />}
  </>
}
