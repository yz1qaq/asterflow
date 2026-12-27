import axios from 'axios'
import { useEffect, useRef, useState } from 'react'
import { Alert, App, Badge, Button, Empty, Form, Input, InputNumber, Modal, Select, Skeleton, Space, Switch, Table, Typography } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { readStringField } from '@/components/ChatComposer'
import { ResourceBrowser, ResourceHeading } from '@/components/ResourceBrowser'
import { VersionEnvironmentTags } from '@/components/VersionEnvironmentTags'
import { Link, Redirect, useLocation } from 'wouter'
import { getWorkspaceContext, getWorkspaceSelectionError, isWorkspaceUnavailable } from '@/api/iam'
import {
  canDeleteAgents, canWriteAgents, createAgent, createAgentVersion, deleteAgent, listAgentEnvs, listAgentVersions, listAgents,
  newAgentDefaults, promoteAgentVersion, readAgentConfig, type Agent, type AgentVersion, type AgentVersionInput,
} from '@/api/agents'
import { canWriteConversations } from '@/api/conversations'
import { listWorkspaceProfileVersions } from '@/api/modelBindings'
import { listModelProfiles } from '@/api/modelProfiles'
import { listPrompts } from '@/api/prompts'
import { listKBs } from '@/api/kb'
import { listPublishedSkillOptions } from '@/api/skills'
import { listTools, listToolVersions } from '@/api/tools'
import { isSessionValid, useAuthStore } from '@/store/authStore'

type Scope = { userID: string; token: string; workspaceID: string }
type Request = <T>(signal: AbortSignal, run: () => Promise<T>) => Promise<T>
const contextKey = ({ userID, workspaceID }: Scope) => ['workspace-context', userID, workspaceID]
const agentsKey = ({ userID, workspaceID }: Scope) => ['agents', userID, workspaceID]
const versionsKey = ({ userID, workspaceID }: Scope, agentID: string) => ['agent-versions', userID, workspaceID, agentID]
const envsKey = ({ userID, workspaceID }: Scope, agentID: string) => ['agent-envs', userID, workspaceID, agentID]
const timeLabel = (value: string) => Number.isNaN(Date.parse(value)) ? '—' : new Date(value).toLocaleString('zh-CN', { hour12: false })
const ENVS = ['dev', 'staging', 'prod']
const TEMPLATE_NAMES: Record<string, string> = { general: '通用助手', customer_support: '客服助手', internal_copilot: '内部协作助手' }

function readableSnapshot(raw: string) {
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

function VersionPolicy({ version }: { version: AgentVersion }) {
  const config = readAgentConfig(version.snapshot_json)
  if (!config) return <Typography.Text type="secondary">快照异常</Typography.Text>
  const count = config.skill_version_ids?.length ?? 0
  return <span className="agent-policy">
    {config.allow_network ? '允许联网' : '禁止联网'} · {config.max_steps} 步{count > 0 && ` · ${count} 个技能`}
  </span>
}

function useFormRequest({ userID, token, workspaceID }: Scope) {
  const request = useRef<AbortController | null>(null)
  useEffect(() => {
    const controller = new AbortController()
    request.current = controller
    const abortIfScopeChanged = (state: ReturnType<typeof useAuthStore.getState>) => {
      if (!isSessionValid(state) || state.token !== token || state.user?.id !== userID || state.workspaceId !== workspaceID) {
        controller.abort()
      }
    }
    abortIfScopeChanged(useAuthStore.getState())
    const unsubscribe = useAuthStore.subscribe(abortIfScopeChanged)
    return () => { unsubscribe(); controller.abort() }
  }, [userID, token, workspaceID])
  return () => {
    const signal = request.current?.signal
    return signal && !signal.aborted && isSessionValid(useAuthStore.getState()) ? signal : undefined
  }
}

function getAgentError(error: unknown) {
  if (axios.isAxiosError<{ error?: unknown; code?: unknown }>(error)) {
    switch (error.response?.status) {
      case 401: return '登录已失效，请重新登录'
      case 403: return '当前空间权限不足，请重新确认空间权限'
      case 404: return 'Agent 或引用的版本不在当前空间'
      case 409:
        if (error.response.data?.code === 'agent_conversation_running') {
          return '此 Agent 还有会话正在生成，请等回复完成或停止生成后再删除。'
        }
        break
      case 400: {
        const detail = error.response.data?.error
        if (typeof detail === 'string' && detail.includes('tool has no published version')) return '所选工具需要先发布版本'
        if (typeof detail === 'string' && detail.includes('requires network')) return '所选技能需要联网，请开启联网或移除该技能'
        return typeof detail === 'string' ? detail.slice(0, 300) : '请检查名称、系统提示词或引用版本'
      }
    }
    if (!error.response || error.response.status >= 500) return '保存结果未确认，请刷新后重试'
  } else if (error instanceof Error) {
    return error.message
  }
  return '操作失败，请稍后重试'
}

export function AgentsPage() {
  const session = useAuthStore()
  const [, navigate] = useLocation()
  if (!isSessionValid(session) || !session.user || !session.token) return <Redirect to="/login" />
  return <section aria-labelledby="agents-heading">
    {session.workspaceId ? <WorkspaceAgents key={`${session.token}:${session.user.id}:${session.workspaceId}`}
      scope={{ userID: session.user.id, token: session.token, workspaceID: session.workspaceId }} />
      : <>
        <ResourceHeading id="agents-heading" title="Agent 管理" />
        <Empty description="请先选择工作空间"><Button type="primary" onClick={() => navigate('/workspaces')}>前往选择空间</Button></Empty>
      </>}
  </section>
}

function WorkspaceAgents({ scope }: { scope: Scope }) {
  const { message } = App.useApp()
  const [access, setAccess] = useState<'checking' | 'denied' | null>(null)
  const accessRef = useRef(false)
  const context = useQuery({ queryKey: contextKey(scope), retry: false, refetchOnMount: 'always',
    queryFn: async ({ signal }) => {
      const result = await getWorkspaceContext(scope.workspaceID, signal)
      if (result.user_id !== scope.userID) throw new Error('当前身份已变化，请重新登录')
      return result
    } })
  useEffect(() => {
    const current = useAuthStore.getState()
    if (context.isFetchedAfterMount && isWorkspaceUnavailable(context.error) && current.workspaceId === scope.workspaceID) {
      current.setWorkspace(null)
      void message.warning(getWorkspaceSelectionError(context.error))
    }
  }, [context.error, context.isFetchedAfterMount, scope.workspaceID, message])
  async function recheckAccess(deniedRole?: string) {
    if (accessRef.current) return
    accessRef.current = true
    setAccess('checking')
    try {
      const result = await context.refetch()
      setAccess(result.isSuccess && result.data.workspace_role === deniedRole ? 'denied' : null)
    } finally {
      accessRef.current = false
    }
  }
  const request: Request = async (signal, run) => {
    try {
      return await run()
    } catch (error) {
      if (!signal.aborted && axios.isAxiosError(error) && error.response?.status === 403) void recheckAccess(context.data?.workspace_role)
      throw error
    }
  }
  const heading = <ResourceHeading id="agents-heading" title="Agent 管理" workspaceID={scope.workspaceID}
    role={context.isFetchedAfterMount && context.isSuccess && !access ? context.data.workspace_role : undefined} />
  if (access === 'checking' || !context.isFetchedAfterMount || context.isPending) return <>{heading}<div aria-label="正在确认空间权限"><Skeleton active /></div></>
  if (access === 'denied' || context.isError) return <>{heading}<Alert role="alert" type="error" showIcon
    message={context.isError ? getWorkspaceSelectionError(context.error) : '当前无法访问 Agent，请重新确认空间权限'}
    action={<Button onClick={() => void recheckAccess()}>重新确认</Button>} /></>
  const writable = canWriteAgents(context.data.workspace_role)
  const deletable = canDeleteAgents(context.data.workspace_role)
  const chatAllowed = canWriteConversations(context.data.workspace_role)
  return <>
    {heading}
    <AgentPanel key={`${writable}:${deletable}`} scope={scope} writable={writable} deletable={deletable}
      chatAllowed={chatAllowed} request={request} />
  </>
}

function AgentPanel({ scope, writable, deletable, chatAllowed, request }: {
  scope: Scope; writable: boolean; deletable: boolean; chatAllowed: boolean; request: Request
}) {
  const { message } = App.useApp()
  const qc = useQueryClient()
  const { workspaceID } = scope
  const [selected, setSelected] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [appending, setAppending] = useState<{ agent: Agent; config: AgentVersionInput } | null>(null)
  const [publishing, setPublishing] = useState<AgentVersion | null>(null)
  const [toDelete, setToDelete] = useState<Agent | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const busyRef = useRef(false)
  const formSignal = useFormRequest(scope)
  const [form] = Form.useForm()
  const agents = useQuery({ queryKey: agentsKey(scope), retry: false, refetchOnMount: 'always',
    queryFn: ({ signal }) => request(signal, () => listAgents(workspaceID, signal)) })
  const prompts = useQuery({
    queryKey: ['agent-prompt-options', scope.userID, workspaceID],
    enabled: creating || Boolean(appending), retry: false, refetchOnMount: 'always',
    queryFn: ({ signal }) => request(signal, () => listPrompts(workspaceID, signal)),
  })
  const editingVersion = creating || Boolean(appending)
  const skills = useQuery({
    queryKey: ['agent-skill-options', scope.userID, workspaceID],
    enabled: writable && editingVersion, retry: false,
    queryFn: ({ signal }) => request(signal, () => listPublishedSkillOptions(workspaceID, signal)),
  })
  const selectedSkillIDs = Form.useWatch<string[]>('skill_version_ids', form) ?? []
  const allowNetwork = Form.useWatch<boolean>('allow_network', form)
  const selectedSkills = (skills.data ?? []).filter(option => selectedSkillIDs.includes(option.value))
  const skillTools = [...new Set(selectedSkills.flatMap(skill => skill.tools))]
  const skillKBs = [...new Set(selectedSkills.flatMap(skill => skill.kbs))]
  const needsNetwork = selectedSkills.some(skill => skill.requiresNetwork)
  const knowledgeBases = useQuery({
    queryKey: ['agent-kb-options', scope.userID, workspaceID],
    enabled: writable && editingVersion, retry: false,
    queryFn: ({ signal }) => request(signal, () => listKBs(workspaceID, signal)),
  })
  const tools = useQuery({
    queryKey: ['agent-bindable-tools', scope.userID, workspaceID],
    enabled: writable && editingVersion, retry: false,
    queryFn: ({ signal }) => request(signal, async () => {
      const entries = await listTools(workspaceID, signal)
      const options = await Promise.all(entries.map(async tool => {
        const versions = await listToolVersions(workspaceID, tool.id, signal)
        const latestPublished = versions.find(version => version.status === 'published')
        return latestPublished ? { value: tool.id, label: `${tool.name} · v${latestPublished.version}` } : null
      }))
      return options.filter(option => option !== null)
    }),
  })
  const profiles = useQuery({
    queryKey: ['agent-model-profiles', scope.userID, workspaceID],
    enabled: editingVersion, retry: false, refetchOnMount: 'always',
    queryFn: ({ signal }) => request(signal, () => listModelProfiles(workspaceID, signal)),
  })
  const modelVersions = useQuery({
    queryKey: ['agent-model-profile-versions', scope.userID, workspaceID],
    enabled: editingVersion, retry: false, refetchOnMount: 'always',
    queryFn: ({ signal }) => request(signal, () => listWorkspaceProfileVersions(workspaceID, signal)),
  })
  const profileNames = new Map(profiles.data?.map(profile => [profile.id, profile.name]))
  const modelOptions = profiles.isError || modelVersions.isError ? [] : (modelVersions.data ?? []).map(version => ({
    value: version.id,
    label: `${profileNames.get(version.profile_id) ?? version.profile_id} · v${version.version}`,
  }))
  const current = agents.isSuccess ? (agents.data.find(agent => agent.id === selected) ?? agents.data[0]) : undefined
  const versions = useQuery({ queryKey: versionsKey(scope, current?.id ?? ''), enabled: Boolean(current),
    retry: false, refetchOnMount: 'always', queryFn: ({ signal }) => request(signal, () => listAgentVersions(workspaceID, current!.id, signal)) })
  const envs = useQuery({ queryKey: envsKey(scope, current?.id ?? ''), enabled: Boolean(current),
    retry: false, refetchOnMount: 'always', queryFn: ({ signal }) => request(signal, () => listAgentEnvs(workspaceID, current!.id, signal)) })

  function openCreate() {
    setError('')
    setCreating(true)
  }
  function openAppend(agent: Agent) {
    // 接口按版本号倒序返回，追加从最新版本开始，和当前 dev/prod 指向无关。
    const latest = versions.data?.[0]
    const config = latest && readAgentConfig(latest.snapshot_json)
    if (!config) {
      void message.error('无法读取最新版本的快照，请刷新后重试')
      return
    }
    setError('')
    setAppending({ agent, config })
  }
  function openPublish(version: AgentVersion) { setError(''); setPublishing(version) }
  function closeModal() {
    if (busyRef.current) return
    setError(''); setCreating(false); setAppending(null); setPublishing(null)
  }
  async function run(action: (signal: AbortSignal) => Promise<unknown>) {
    if (busyRef.current) return null
    const signal = formSignal(); if (!signal) return null
    busyRef.current = true; setBusy(true); setError('')
    try {
      const result = await request(signal, () => action(signal))
      return signal.aborted ? null : result
    } catch (err) {
      if (!signal.aborted) setError(getAgentError(err))
      return null
    } finally {
      busyRef.current = false
      if (!signal.aborted) setBusy(false)
    }
  }
  async function save(values: AgentVersionInput & {
    name?: string; description?: string; template?: string; env?: string
  }) {
    if (!writable) return
    const previous = appending?.config
    const body = {
      // 只调执行策略时保留原有引用。用户改填字面量或模板时，清掉互斥的旧引用。
      system_prompt: values.system_prompt ?? '',
      system_prompt_id: values.system_prompt ? undefined : previous?.system_prompt_id,
      system_prompt_version_id: values.system_prompt ? undefined : previous?.system_prompt_version_id,
      user_prompt_id: values.user_prompt_id,
      user_prompt_version_id: values.user_prompt_id ? undefined : previous?.user_prompt_version_id,
      prompt_env: previous?.prompt_env,
      generation_config: previous?.generation_config,
      model_profile_version_id: values.model_profile_version_id,
      tool_ids: values.tool_ids,
      kb_ids: values.kb_ids,
      skill_version_ids: values.skill_version_ids,
      allow_network: values.allow_network,
      max_steps: values.max_steps,
    }
    if (creating) {
      const created = await run(signal => createAgent(workspaceID, { name: values.name ?? '', description: values.description, template: values.template, ...body }, signal))
      if (created) {
        const { agent } = created as { agent: Agent }
        qc.setQueryData<Agent[]>(agentsKey(scope), rows => [agent, ...(rows ?? []).filter(row => row.id !== agent.id)])
        setCreating(false); setSelected(agent.id)
        void message.success('Agent 与 v1 已创建')
        void qc.invalidateQueries({ queryKey: agentsKey(scope) })
      }
      return
    }
    if (appending) {
      const appended = await run(signal => createAgentVersion(workspaceID, appending.agent.id, body, signal))
      if (appended) {
        setAppending(null)
        void message.success(`v${(appended as AgentVersion).version} 已保存`)
        void qc.invalidateQueries({ queryKey: versionsKey(scope, appending.agent.id) })
      }
      return
    }
    if (publishing) {
      const values2 = await form.validateFields()
      const result = await run(() => promoteAgentVersion(workspaceID, publishing.agent_id, values2.env as string, publishing.id))
      if (result) {
        setPublishing(null)
        void message.success(`v${publishing.version} 已发布到 ${values2.env}`)
        void qc.invalidateQueries({ queryKey: envsKey(scope, publishing.agent_id) })
      }
    }
  }

  async function confirmDelete() {
    if (!deletable || !toDelete) return
    const { id } = toDelete
    const deleted = await run(async signal => {
      await deleteAgent(workspaceID, id, signal)
      return true
    })
    if (!deleted) return

    setToDelete(null)
    setSelected(value => value === id ? null : value)
    qc.setQueryData<Agent[]>(agentsKey(scope), rows => rows?.filter(row => row.id !== id))
    qc.removeQueries({ queryKey: versionsKey(scope, id), exact: true })
    qc.removeQueries({ queryKey: envsKey(scope, id), exact: true })
    qc.removeQueries({
      queryKey: ['conversation', scope.userID, workspaceID],
      predicate: query => (query.state.data as { conversation?: { agent_id: string } } | undefined)?.conversation?.agent_id === id,
    })
    void qc.invalidateQueries({ queryKey: agentsKey(scope) })
    void qc.invalidateQueries({ queryKey: ['chat-conversations', scope.userID, workspaceID] })
    void qc.invalidateQueries({ queryKey: ['conversations', scope.userID, workspaceID] })
    void message.success('Agent 已删除')
  }

  const actions = <Space size={6} wrap>
    <Button aria-label="刷新 Agent 列表" title="刷新 Agent 列表" icon={<ReloadOutlined />}
      loading={agents.isFetching} onClick={() => void agents.refetch()} />
    {writable && <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>新建 Agent</Button>}
  </Space>

  return <section aria-label="Agent 列表">
    {agents.isError ? <Alert role="alert" type="error" showIcon message={getAgentError(agents.error)}
      action={<Button onClick={() => void agents.refetch()}>重试</Button>} />
      : <ResourceBrowser label="Agent" items={(agents.data ?? []).map(agent => ({
        id: agent.id, name: agent.name, description: agent.description || TEMPLATE_NAMES[agent.template] || agent.template,
      }))} selectedId={current?.id} onSelect={setSelected} pageSize={10} actions={actions}
        loading={agents.isPending} emptyText="当前空间暂无 Agent">
        {current ? <section aria-label={`${current.name} 详情`}>
          <div className="resource-detail-heading">
            <div>
              <Typography.Title level={3}>{current.name}</Typography.Title>
              <div className="resource-detail-meta">
                {[TEMPLATE_NAMES[current.template] || current.template, `创建于 ${timeLabel(current.created_at)}`].filter(Boolean).join(' · ')}
              </div>
            </div>
            <Space wrap size={6}>
              {writable && <Button icon={<PlusOutlined />} disabled={!versions.isSuccess || versions.isFetching} onClick={() => openAppend(current)}>追加版本</Button>}
              {deletable && <Button danger aria-label={`删除 Agent ${current.name}`}
                onClick={() => { setError(''); setToDelete(current) }}>删除</Button>}
            </Space>
          </div>
          {current.description && <Typography.Paragraph>{current.description}</Typography.Paragraph>}
          {envs.isError && <Alert className="version-env-alert" role="alert" type="warning" showIcon message="无法读取发布环境"
            action={<Button size="small" onClick={() => void envs.refetch()}>重试</Button>} />}
          {versions.isError ? <Alert role="alert" type="error" showIcon message={getAgentError(versions.error)}
            action={<Button size="small" onClick={() => void versions.refetch()}>重试</Button>} />
            : <Table<AgentVersion> key={current.id} rowKey="id" size="small" dataSource={versions.data ?? []}
              loading={versions.isPending || envs.isPending} pagination={{ pageSize: 8, hideOnSinglePage: true }} scroll={{ x: 730 }}
              locale={{ emptyText: <Empty description="暂无版本" /> }}
              expandable={{
                columnTitle: '配置', columnWidth: 54,
                expandIcon: ({ expanded, onExpand, record }) => <Button type="link" size="small" aria-expanded={expanded}
                  aria-label={`${expanded ? '收起' : '查看'} v${record.version} 快照`}
                  onClick={event => onExpand(record, event)}>{expanded ? '收起' : '快照'}</Button>,
                expandedRowRender: row => <pre className="prompt-text">{readableSnapshot(row.snapshot_json)}</pre>,
              }}
              columns={[
                { title: '版本 / 环境', render: (_, row) => <VersionEnvironmentTags version={row.version} versionID={row.id}
                  bindings={envs.isSuccess ? envs.data : undefined} /> },
                { title: '模型', render: (_, row) => readStringField(row.snapshot_json, 'model_profile_version_id')
                  ? <Badge status="success" text="已配置" /> : <Badge status="default" text="未配置" /> },
                { title: '执行策略', render: (_, row) => <VersionPolicy version={row} /> },
                { title: '创建时间', dataIndex: 'created_at', render: timeLabel },
                Table.EXPAND_COLUMN,
                ...((writable || chatAllowed) ? [{ title: '操作', render: (_: unknown, row: AgentVersion) => <Space size={10}>
                  {chatAllowed && readStringField(row.snapshot_json, 'model_profile_version_id') &&
                    <Link href={`/chat?${new URLSearchParams({ agent_id: row.agent_id, agent_version_id: row.id })}`}>前往聊天</Link>}
                  {writable && <Button size="small" onClick={() => openPublish(row)}>发布</Button>}
                </Space> }] : []),
              ]} />}
        </section> : null}
      </ResourceBrowser>}
    {writable && <Modal title={creating ? '新建 Agent' : appending ? `追加版本到 ${appending.agent.name}` : publishing ? `发布 v${publishing.version}` : ''}
      width={editingVersion ? 740 : 480} centered destroyOnHidden
      open={creating || Boolean(appending) || Boolean(publishing)} onCancel={closeModal} onOk={() => form.submit()} okText={publishing ? '发布' : '保存'} cancelText="取消"
      confirmLoading={busy} cancelButtonProps={{ disabled: busy }} closable={!busy} keyboard={!busy} maskClosable={!busy}>
      {error && <Alert className="user-create-error" role="alert" type="error" showIcon message={error} />}
      <Form form={form} layout="vertical" onFinish={save} disabled={busy} preserve={false}
        onValuesChange={() => setError('')}
        initialValues={appending?.config ?? (creating ? newAgentDefaults : undefined)}
        className={editingVersion ? 'agent-version-editor' : undefined}>
        {creating && <>
          <Form.Item name="name" label="名称" rules={[{ required: true, message: '请输入名称' }]}><Input /></Form.Item>
          <Form.Item name="template" label="模板类型" initialValue="general">
            <Select options={Object.entries(TEMPLATE_NAMES).map(([value, label]) => ({ value, label }))} />
          </Form.Item>
          <Form.Item name="description" label="描述" className="full-row"><Input /></Form.Item>
        </>}
        {editingVersion && <Form.Item name="system_prompt" label="系统提示词（字面量）" className="full-row">
          <Input.TextArea rows={3} placeholder={appending?.config.system_prompt_id || appending?.config.system_prompt_version_id
            ? '已绑定提示词，填写后将替换原引用' : '例如：你是订单客服，回答要简洁。'} />
        </Form.Item>}
        {editingVersion && <Form.Item name="user_prompt_id" label="首轮用户模板">
          <Select allowClear loading={prompts.isFetching} placeholder={appending?.config.user_prompt_version_id ? '保留已绑定的模板版本' : '可选'}
            options={(prompts.isError ? [] : prompts.data ?? []).map(prompt => ({ value: prompt.id, label: prompt.name }))}
            notFoundContent={prompts.isError ? '无法读取提示词' : '暂无提示词'} />
        </Form.Item>}
        {editingVersion && <Form.Item name="model_profile_version_id" label="模型方案版本">
          <Select allowClear loading={profiles.isFetching || modelVersions.isFetching} placeholder="聊天需要选择模型方案"
            options={modelOptions} notFoundContent={profiles.isError || modelVersions.isError ? '无法读取模型方案' : '暂无模型方案版本'} />
        </Form.Item>}
        {editingVersion && <Form.Item name="tool_ids" label="绑定工具"
          tooltip="保存时固定所选工具的最新已发布版本"
          extra={tools.isError ? <Space>
            <Typography.Text type="danger">无法读取工具</Typography.Text>
            <Button type="link" size="small" onClick={() => void tools.refetch()}>重试</Button>
          </Space> : null}>
          <Select mode="multiple" showSearch optionFilterProp="label" placeholder="选择已发布工具"
            loading={tools.isFetching} disabled={busy || tools.isPending || tools.isError}
            options={tools.isError ? [] : tools.data ?? []} notFoundContent="当前空间暂无已发布工具" />
        </Form.Item>}
        {editingVersion && <Form.Item name="kb_ids" label="允许检索的知识库"
          extra={knowledgeBases.isError && <Button type="link" onClick={() => void knowledgeBases.refetch()}>加载失败，重试</Button>}>
          <Select mode="multiple" showSearch optionFilterProp="label" placeholder="选择当前空间的知识库"
            loading={knowledgeBases.isFetching} disabled={busy || knowledgeBases.isPending || knowledgeBases.isError}
            options={(knowledgeBases.data ?? []).map(kb => ({ value: kb.id, label: kb.name }))}
            notFoundContent="当前空间暂无知识库" />
        </Form.Item>}
        {editingVersion && <>
          <Form.Item name="skill_version_ids" label="已发布技能" className="full-row"
            extra={skills.isError && <Button type="link" onClick={() => void skills.refetch()}>技能加载失败，重试</Button>}>
            <Select mode="multiple" showSearch optionFilterProp="label" placeholder="选择技能版本"
              loading={skills.isFetching} disabled={busy || skills.isPending || skills.isError}
              options={skills.data ?? []} notFoundContent="当前空间暂无已发布技能" />
          </Form.Item>
          {(needsNetwork || skillTools.length > 0 || skillKBs.length > 0) &&
            <Alert className="full-row" showIcon type={needsNetwork && !allowNetwork ? 'warning' : 'info'}
              message={<Space wrap size={12}>
                {needsNetwork && <span>{allowNetwork ? '所选技能需要联网' : '请为所选技能开启联网'}</span>}
                {skillTools.length > 0 && <span>所需工具 · {skillTools.join('、')}</span>}
                {skillKBs.length > 0 && <span>所需知识库 · {skillKBs.map(id =>
                  knowledgeBases.data?.find(kb => kb.id === id)?.name ?? id).join('、')}</span>}
              </Space>} />}
          <Form.Item name="allow_network" label="允许联网" valuePropName="checked"
            tooltip="关闭时，运行时将拒绝 REST、MCP 和 A2A 工具调用。">
            <Switch checkedChildren="开启" unCheckedChildren="关闭" />
          </Form.Item>
          <Form.Item name="max_steps" label="最大步数" tooltip="每轮对话允许模型生成的次数，包括最终回答。"
            rules={[{ required: true, type: 'integer', min: 1, max: 50, message: '请输入 1 到 50 之间的整数' }]}>
            <InputNumber placeholder="1–50" />
          </Form.Item>
        </>}
        {publishing && <Form.Item name="env" label="目标环境" rules={[{ required: true, message: '请选择环境' }]} initialValue="dev">
          <Select options={ENVS.map(value => ({ value, label: value }))} />
        </Form.Item>}
      </Form>
    </Modal>}
    {deletable && <Modal title={toDelete ? `删除 ${toDelete.name}？` : '删除 Agent'}
      open={toDelete !== null} okText="永久删除" cancelText="取消" okButtonProps={{ danger: true }}
      onOk={() => void confirmDelete()} onCancel={() => { if (!busyRef.current) setToDelete(null) }}
      confirmLoading={busy} cancelButtonProps={{ disabled: busy }} closable={!busy} keyboard={!busy} maskClosable={false}>
      <Typography.Paragraph>将永久删除此 Agent 的所有版本，以及所有成员与它的会话、消息和工具调用记录。</Typography.Paragraph>
      {error && <Alert role="alert" type="error" showIcon message={error} />}
    </Modal>}
  </section>
}
