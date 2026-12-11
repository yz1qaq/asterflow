import axios from 'axios'
import { useCallback, useEffect, useRef, useState, type ComponentProps } from 'react'
import { ApiOutlined, CodeOutlined, MenuFoldOutlined, MenuUnfoldOutlined, PlayCircleOutlined, PlusOutlined, ReloadOutlined, SearchOutlined, ToolOutlined } from '@ant-design/icons'
import { Alert, App, Button, Empty, Form, Input, Modal, Popconfirm, Select, Skeleton, Space, Switch, Table, Tabs, Tag, Typography } from 'antd'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Redirect } from 'wouter'
import { getWorkspaceContext, getWorkspaceSelectionError, isWorkspaceUnavailable } from '@/api/iam'
import {
  createTool, createToolVersion, listTools, listToolVersions, publishToolVersion, testTool, TOOL_SOURCES,
  type CreateToolInput, type CreateToolVersionInput, type Tool, type ToolSource, type ToolTestRun, type ToolVersion,
} from '@/api/tools'
import { isSessionValid, useAuthStore } from '@/store/authStore'
import './ToolsPage.css'

type Scope = { userID: string; workspaceID: string; token: string }

const endpointExamples: Record<ToolSource, string> = {
  rest_api: '{"url":"https://api.example.com/orders","method":"POST"}',
  mcp_server: JSON.stringify({ transport: 'streamable_http', url: '', tool_name: 'get_order' }, null, 2),
  internal_sdk: JSON.stringify({ sdk_name: 'search_knowledge_base' }, null, 2),
  code_execution: '{}',
  a2a: '{"card_url":"https://api.example.com/.well-known/agent-card.json"}',
}

const kbSearchSchema = JSON.stringify({
  type: 'object',
  properties: {
    kb_id: { type: 'string', description: '要检索的知识库 ID' },
    query: { type: 'string', minLength: 1, description: '检索问题' },
    top_k: { type: 'integer', minimum: 1, maximum: 50 },
  },
  required: ['kb_id', 'query'],
}, null, 2)

function accessDenied(error: unknown) {
  return axios.isAxiosError(error) && error.response?.status === 403
}

function toolError(error: unknown) {
  if (axios.isAxiosError<{ error?: unknown; code?: unknown }>(error)) {
    switch (error.response?.status) {
      case 403: return '当前空间权限不足'
      case 404: return '未找到工具，请刷新工具列表'
      case 409:
        return error.response.data?.code === 'tool_version_conflict'
          ? '已有更新的版本，请关闭表单并基于最新版本重新创建'
          : '当前空间已存在同名工具'
      case 400: {
        const detail = error.response.data?.error
        if (typeof detail === 'string') {
          if (detail.includes('query or fragment')) return '端点 URL 不能包含查询参数或片段，请在鉴权配置中填写凭据'
          if (detail.includes('endpoint origin changed')) return '端点来源已更改，请填写新凭据，或填 {} 清空鉴权'
          if (!detail.includes('auth_config')) return detail.slice(0, 260)
        }
        return '请检查工具配置'
      }
    }
  }
  return error instanceof Error && !axios.isAxiosError(error) ? error.message : '请求结果未确认，请刷新列表后重试'
}

const jsonObjectRule = {
  async validator(_: unknown, value?: string) {
    if (!value?.trim()) return
    try {
      const parsed: unknown = JSON.parse(value)
      if (parsed !== null && typeof parsed === 'object' && !Array.isArray(parsed)) return
    } catch {
      // 语法错误和类型不符使用同一条字段提示。
    }
    throw new Error('请输入有效的 JSON 对象')
  },
}

function formatJSON(value: string) {
  if (!value) return '{}'
  try {
    return JSON.stringify(JSON.parse(value), null, 2)
  } catch {
    return value
  }
}

function useToolWriteRequest({ userID, token, workspaceID }: Scope) {
  const request = useRef<AbortController | null>(null)
  const inScope = useCallback((state: ReturnType<typeof useAuthStore.getState>) =>
    isSessionValid(state) && state.token === token && state.user?.id === userID && state.workspaceId === workspaceID,
  [token, userID, workspaceID])

  useEffect(() => {
    const unsubscribe = useAuthStore.subscribe(state => {
      if (!inScope(state)) request.current?.abort()
    })
    return () => { unsubscribe(); request.current?.abort() }
  }, [inScope])

  return {
    begin: () => {
      if (request.current || !inScope(useAuthStore.getState())) return undefined
      const controller = new AbortController()
      request.current = controller
      return controller
    },
    finish: (controller: AbortController) => {
      if (request.current === controller) request.current = null
    },
  }
}

export function ToolsPage() {
  const session = useAuthStore()
  if (!isSessionValid(session) || !session.user || !session.token) return <Redirect to="/login" />
  const { user, token, workspaceId } = session
  return <section className="tools-page" aria-label="工具管理">
    {workspaceId
      ? <WorkspaceTools key={JSON.stringify([user.id, workspaceId, token])} scope={{ userID: user.id, workspaceID: workspaceId, token }} />
      : <><div className="page-heading"><Typography.Title level={2}>工具管理</Typography.Title></div>
          <Empty description="请先选择工作空间"><Link href="/workspaces">前往选择空间</Link></Empty></>}
  </section>
}

function WorkspaceTools({ scope }: { scope: Scope }) {
  const { userID, workspaceID, token } = scope
  const { message } = App.useApp()
  const [access, setAccess] = useState<'checking' | 'denied' | null>(null)
  const accessCheck = useRef(false)
  const context = useQuery({
    queryKey: ['workspace-context', userID, workspaceID], retry: false, refetchOnMount: 'always',
    queryFn: async ({ signal }) => {
      const result = await getWorkspaceContext(workspaceID, signal)
      if (result.user_id !== userID) throw new Error('当前身份已变化，请重新登录')
      return result
    },
  })
  const unavailable = context.isFetchedAfterMount && isWorkspaceUnavailable(context.error)
  useEffect(() => {
    const state = useAuthStore.getState()
    if (unavailable && state.token === token && state.workspaceId === workspaceID) {
      state.setWorkspace(null)
      void message.warning('该空间已不存在或你已无权访问，请重新选择空间')
    }
  }, [message, token, unavailable, workspaceID])

  const refetchContext = context.refetch
  const currentRole = context.data?.workspace_role
  const recheckRole = useCallback(async (rejected = true) => {
    if (accessCheck.current) return
    accessCheck.current = true
    setAccess('checking')
    try {
      // 操作被拒绝后，先隐藏列表和表单，重新确认服务端记录的空间角色。
      const result = await refetchContext()
      setAccess(rejected && result.isSuccess && result.data.workspace_role === currentRole ? 'denied' : null)
    } finally {
      accessCheck.current = false
    }
  }, [currentRole, refetchContext])

  if (access === 'checking' || !context.isFetchedAfterMount || context.isPending) return <Skeleton active />
  if (access === 'denied' || context.isError) return <Alert showIcon type="error"
    message={context.isError ? getWorkspaceSelectionError(context.error) : '工具访问被拒绝，请重新确认空间权限'}
    action={<Button onClick={() => void recheckRole(false)}>重新确认</Button>} />

  const role = context.data.workspace_role
  const writable = ['owner', 'admin', 'editor'].includes(role)
  return <ToolRegistry key={role} scope={scope} role={role} writable={writable} recheckRole={recheckRole} />
}

function ToolRegistry({ scope, role, writable, recheckRole }: {
  scope: Scope; role: string; writable: boolean; recheckRole: () => void
}) {
  const { userID, workspaceID } = scope
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [selectedID, setSelectedID] = useState<string>()
  const [creating, setCreating] = useState(false)
  const [saving, setSaving] = useState(false)
  const [submitError, setSubmitError] = useState<string>()
  const writeRequest = useToolWriteRequest(scope)
  const toolsKey = ['tools', userID, workspaceID]
  const tools = useQuery({ queryKey: toolsKey, retry: false, refetchOnMount: 'always',
    queryFn: ({ signal }) => listTools(workspaceID, signal) })
  const [search, setSearch] = useState('')
  const [catalogOpen, setCatalogOpen] = useState(true)
  const term = search.trim().toLowerCase()
  const visible = (tools.data ?? []).filter(item =>
    [item.name, item.description, TOOL_SOURCES[item.source_type]].some(value => value.toLowerCase().includes(term)))
  // 搜索只筛选左侧目录；显式选择另一个工具才切换详情和正在执行的请求。
  const selected = tools.data?.find(item => item.id === selectedID) ?? tools.data?.[0]
  const denied = tools.isFetchedAfterMount && !tools.isFetching && accessDenied(tools.error)
  useEffect(() => {
    if (denied) recheckRole()
  }, [denied, recheckRole])

  async function register(input: CreateToolInput) {
    if (!writable || !creating) return
    const controller = writeRequest.begin()
    if (!controller) return
    setSaving(true)
    setSubmitError(undefined)
    try {
      const item = await createTool(workspaceID, input, controller.signal)
      await queryClient.cancelQueries({ queryKey: toolsKey, exact: true })
      if (controller.signal.aborted) return

      // POST 返回主记录。选中它后，版本组件再向后端读取初始草稿。
      queryClient.setQueryData<Tool[]>(toolsKey, (current = []) => [item, ...current.filter(tool => tool.id !== item.id)])
      setSearch('')
      setSelectedID(item.id)
      setCreating(false)
      void queryClient.invalidateQueries({ queryKey: toolsKey, exact: true })
      void message.success('工具已注册')
    } catch (error) {
      if (controller.signal.aborted) return
      if (accessDenied(error)) {
        setCreating(false)
        recheckRole()
        void message.error(toolError(error))
      } else {
        setSubmitError(toolError(error))
      }
    } finally {
      writeRequest.finish(controller)
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  if (!tools.isFetchedAfterMount || denied) return <Skeleton active />

  return <>
    <div className="page-heading tools-heading">
      <div className="tools-heading-context">
        <Typography.Title level={2}>工具管理</Typography.Title>
        <div className="tools-scope">
          <span>当前空间</span>
          <Typography.Text title={workspaceID} copyable={{ text: workspaceID }}>
            {workspaceID.slice(0, 8)}
          </Typography.Text>
          <span className="tools-role">{role}</span>
        </div>
      </div>
      {writable && <Button type="primary" icon={<PlusOutlined />} onClick={() => {
        setSubmitError(undefined); setCreating(true)
      }}>注册工具</Button>}
    </div>
    <div className={`tool-workbench${catalogOpen ? '' : ' is-catalog-closed'}`}>
      <aside className="tool-catalog" aria-label="工具目录">
        <Button className="catalog-toggle" type="text" title={catalogOpen ? '收起工具目录' : '展开工具目录'}
          aria-label={catalogOpen ? '收起工具目录' : '展开工具目录'} aria-expanded={catalogOpen}
          aria-controls="tool-catalog-contents" onClick={() => setCatalogOpen(open => !open)}
          icon={catalogOpen ? <MenuFoldOutlined /> : <MenuUnfoldOutlined />} />
        <div id="tool-catalog-contents" hidden={!catalogOpen}>
          <div className="tool-catalog-title">
            <h3>工具目录 <span>{tools.data?.length ?? 0}</span></h3>
            <Button type="text" aria-label="刷新工具" title="刷新工具" icon={<ReloadOutlined />}
              loading={tools.isFetching} onClick={() => void tools.refetch()} />
          </div>
          <Input aria-label="搜索工具" prefix={<SearchOutlined />} allowClear
            placeholder="搜索工具名称或类型" value={search} onChange={e => setSearch(e.target.value)} />
          {tools.isError ? <Alert showIcon type="error" message={toolError(tools.error)} /> :
            <div className="tool-catalog-list">
              {term && visible.length === 0 && <p className="tool-search-empty" role="status">没有匹配的工具</p>}
              {visible.map(item => <button key={item.id} type="button" className="tool-entry"
                aria-pressed={selected?.id === item.id} onClick={() => setSelectedID(item.id)}>
                <span className="tool-glyph" aria-hidden="true">{item.source_type === 'code_execution' ? <CodeOutlined /> :
                  item.source_type === 'rest_api' ? <ApiOutlined /> : <ToolOutlined />}</span>
                <span className="tool-entry-label"><strong>{item.name}</strong><small>{TOOL_SOURCES[item.source_type]}{item.sensitive ? ' · 敏感' : ''}</small></span>
              </button>)}
            </div>}
        </div>
      </aside>
      <div className="tool-inspector">
        {!tools.isError && selected
          ? <ToolVersions key={selected.id} scope={scope} tool={selected} writable={writable} recheckRole={recheckRole} />
          : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={tools.isError ? '工具目录未加载' :
            '当前空间还没有工具'} />}
      </div>
    </div>
    {writable && creating && <CreateToolModal saving={saving} error={submitError} onSave={register}
      onClose={() => { setCreating(false); setSubmitError(undefined) }} />}
  </>
}

function ToolVersions({ scope, tool, writable, recheckRole }: {
  scope: Scope; tool: Tool; writable: boolean; recheckRole: () => void
}) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [baseVersion, setBaseVersion] = useState<ToolVersion>()
  const [publishing, setPublishing] = useState<string>()
  const [publishError, setPublishError] = useState<string>()
  const [saving, setSaving] = useState(false)
  const [submitError, setSubmitError] = useState<string>()
  const writeRequest = useToolWriteRequest(scope)
  const versionsKey = ['tool-versions', scope.userID, scope.workspaceID, tool.id]
  const versions = useQuery({ queryKey: versionsKey,
    retry: false, refetchOnMount: 'always', queryFn: ({ signal }) => listToolVersions(scope.workspaceID, tool.id, signal) })
  const latest = versions.data?.[0]
  const denied = versions.isFetchedAfterMount && !versions.isFetching && accessDenied(versions.error)
  useEffect(() => {
    if (denied) recheckRole()
  }, [denied, recheckRole])

  async function appendVersion(input: CreateToolVersionInput) {
    if (!writable || !baseVersion) return
    const controller = writeRequest.begin()
    if (!controller) return

    setSaving(true)
    setSubmitError(undefined)
    try {
      const version = await createToolVersion(scope.workspaceID, tool.id, input, controller.signal)
      await queryClient.cancelQueries({ queryKey: versionsKey, exact: true })
      if (controller.signal.aborted) return

      // 先显示后端返回的新草稿，再回读完整列表。
      queryClient.setQueryData<ToolVersion[]>(versionsKey, (current = []) =>
        [version, ...current.filter(item => item.id !== version.id)].sort((a, b) => b.version - a.version))
      setBaseVersion(undefined)
      void queryClient.invalidateQueries({ queryKey: versionsKey, exact: true })
      void message.success(`v${version.version} 草稿已创建`)
    } catch (error) {
      if (controller.signal.aborted) return
      if (accessDenied(error)) {
        setBaseVersion(undefined)
        recheckRole()
        void message.error(toolError(error))
      } else {
        setSubmitError(toolError(error))
        if (axios.isAxiosError(error) && error.response?.status === 409) {
          void queryClient.invalidateQueries({ queryKey: versionsKey, exact: true })
        }
      }
    } finally {
      writeRequest.finish(controller)
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  async function publish(version: ToolVersion) {
    if (!writable || version.status !== 'draft') return
    const controller = writeRequest.begin()
    if (!controller) return

    setPublishing(version.id)
    setPublishError(undefined)
    try {
      await publishToolVersion(scope.workspaceID, tool.id, version.id, controller.signal)
      await queryClient.cancelQueries({ queryKey: versionsKey, exact: true })
      if (controller.signal.aborted) return

      // 成功响应只改变目标行的状态，后续以版本列表回读为准。
      queryClient.setQueryData<ToolVersion[]>(versionsKey, current =>
        current?.map(item => item.id === version.id ? { ...item, status: 'published' } : item))
      void queryClient.invalidateQueries({ queryKey: versionsKey, exact: true })
      void message.success(`v${version.version} 已发布`)
    } catch (err) {
      if (controller.signal.aborted) return
      if (accessDenied(err)) {
        recheckRole()
        void message.error(toolError(err))
      } else if (axios.isAxiosError<{ error?: string }>(err) && err.response?.status === 409) {
        setPublishError(`v${version.version} 的状态已变化，已重新查询版本列表`)
        void versions.refetch()
      } else {
        const detail = axios.isAxiosError<{ error?: string }>(err) ? err.response?.data?.error : undefined
        let description = toolError(err)
        if (detail === 'no successful test run for tool version') description = '此版本还没有成功的试跑记录'
        if (detail === 'successful tool test run is more than seven days old') description = '成功试跑已超过七天，需要重新试跑'
        setPublishError(`v${version.version} 发布失败，${description}`)
      }
    } finally {
      writeRequest.finish(controller)
      if (!controller.signal.aborted) setPublishing(undefined)
    }
  }

  if (!versions.isFetchedAfterMount || denied) return <Skeleton active />

  const canTest = writable && !tool.sensitive

  return <section aria-labelledby="tool-versions-heading">
    <div className="tool-inspector-heading">
      <div>
        <div className="tool-title-line">
          <Typography.Title id="tool-versions-heading" level={3}>{tool.name}</Typography.Title>
          <span className="tool-kind">{TOOL_SOURCES[tool.source_type]}</span>
          {tool.sensitive && <Tag color="orange">敏感工具</Tag>}
        </div>
        {tool.description && <p>{tool.description}</p>}
      </div>
      <Space wrap>
        <Button aria-label="刷新版本" title="刷新版本" icon={<ReloadOutlined />} loading={versions.isFetching} onClick={() => void versions.refetch()} />
        {writable && latest && !versions.isError && <Button icon={<PlusOutlined />} disabled={Boolean(publishing)} onClick={() => {
          setSubmitError(undefined)
          setBaseVersion(latest)
        }}>新建版本</Button>}
      </Space>
    </div>
    {publishError && <Alert showIcon type="error" message={publishError} />}
    {versions.isError ? <Alert showIcon type="error" message={toolError(versions.error)} />
      : <Tabs items={[
        ...(canTest && latest ? [{ key: 'trial', label: '工具试跑',
          children: <ToolTrial scope={scope} tool={tool} latest={latest} versions={versions.data ?? []}
            recheckRole={recheckRole} refreshVersions={() => void versions.refetch()} /> }] : []),
        { key: 'versions', label: `版本记录 (${versions.data?.length ?? 0})`, children: (
          <Table<ToolVersion> rowKey="id" size="middle" loading={versions.isPending} dataSource={versions.data ?? []}
            locale={{ expand: '展开版本配置', collapse: '收起版本配置' }}
            pagination={{ pageSize: 10, hideOnSinglePage: true }}
            expandable={{ expandedRowRender: version => <div>
              <p>工具 ID <Typography.Text code copyable>{tool.id}</Typography.Text></p>
              <p>版本 ID <Typography.Text code copyable>{version.id}</Typography.Text></p>
              <Typography.Text strong>参数 Schema</Typography.Text><pre className="prompt-text">{formatJSON(version.schema_json)}</pre>
              <Typography.Text strong>端点配置</Typography.Text>
              {version.endpoint_config_redacted
                ? <p>旧端点配置已隐藏，请在新版本中重新填写。</p>
                : <pre className="prompt-text">{formatJSON(version.endpoint_config)}</pre>}
              <Typography.Text strong>重试策略</Typography.Text><pre className="prompt-text">{formatJSON(version.retry_policy)}</pre>
            </div> }}
            columns={[
              { title: '版本', dataIndex: 'version', render: (version: number) => <Typography.Text strong>v{version}</Typography.Text> },
              { title: '状态', dataIndex: 'status', render: (status: string) => (
                <Tag color={status === 'published' ? 'green' : 'default'}>{status === 'draft' ? '草稿' : status === 'published' ? '已发布' : status}</Tag>
              ) },
              { title: '鉴权', dataIndex: 'has_auth', render: (hasAuth: boolean) => hasAuth ? '已配置' : '未配置' },
              { title: '创建时间', dataIndex: 'created_at', render: (value: string) => new Date(value).toLocaleString('zh-CN', { hour12: false }) },
              ...(writable ? [{
                title: '操作', key: 'publish', render: (_: unknown, version: ToolVersion) => version.status === 'draft'
                  ? <Popconfirm title={`发布 v${version.version}？`} okText="确认发布" cancelText="取消"
                      onConfirm={() => publish(version)} disabled={saving || Boolean(publishing)}>
                      <Button size="small" aria-label={`发布 v${version.version}`} loading={publishing === version.id}
                        disabled={saving || Boolean(publishing)}>发布</Button>
                    </Popconfirm>
                  : '—',
              }] : []),
            ]} />
        ) },
      ]} />}
    {writable && baseVersion && <CreateToolVersionModal source={tool.source_type} baseVersion={baseVersion} saving={saving}
      error={submitError} onSave={appendVersion} onClose={() => setBaseVersion(undefined)} />}
  </section>
}

function ToolTrial({ scope, tool, latest, versions, recheckRole, refreshVersions }: {
  scope: Scope; tool: Tool; latest: ToolVersion; versions: ToolVersion[]; recheckRole: () => void; refreshVersions: () => void
}) {
  const [running, setRunning] = useState(false)
  const [error, setError] = useState<string>()
  const [result, setResult] = useState<ToolTestRun>()
  const writeRequest = useToolWriteRequest(scope)
  const executedVersion = versions.find(version => version.id === result?.tool_version_id)

  const isCode = tool.source_type === 'code_execution'
  const language = isCode ? codeToolLanguage(latest.endpoint_config) : undefined
  const languageLabel = language === 'bash' ? 'Shell (sh)' : language === 'python' ? 'Python' : '代码'
  const example = language === 'python' ? 'print(6 * 7)' : language === 'bash' ? "echo $((6 * 7))" : ''

  async function run({ input }: { input: string }) {
    const controller = writeRequest.begin()
    if (!controller) return
    setRunning(true)
    setError(undefined)
    setResult(undefined)
    try {
      const trial = await testTool(scope.workspaceID, tool.id, isCode ? JSON.stringify({ code: input }) : input, controller.signal, tool.source_type)
      if (controller.signal.aborted) return
      setResult(trial)
      // 服务端返回实际执行的版本。若它刚被追加，回读列表补齐版本号。
      if (!versions.some(version => version.id === trial.tool_version_id)) refreshVersions()
    } catch (err) {
      if (controller.signal.aborted) return
      setError(toolError(err))
      if (accessDenied(err)) recheckRole()
    } finally {
      writeRequest.finish(controller)
      if (!controller.signal.aborted) setRunning(false)
    }
  }

  return <section aria-label="工具试跑" className="tool-lab">
    <Form key={latest.id} layout="vertical" initialValues={{ input: isCode ? example : tool.source_type === 'a2a' ? '{"message":""}' : '{}' }}
      disabled={running} onFinish={run} className="tool-lab-editor">
      <div className="tool-panel-heading">
        <h4><CodeOutlined aria-hidden="true" /> {isCode ? '代码编辑器' : '请求参数'}</h4>
        <div className="tool-lab-actions"><span>v{latest.version}</span>
          <Button size="small" type="primary" htmlType="submit" icon={<PlayCircleOutlined />} loading={running}>开始试跑</Button>
        </div>
      </div>
      <Form.Item name="input" rules={[{ required: true, whitespace: true, message: isCode ? '请输入代码' : '请输入工具参数' }]}>
        <TrialInput aria-label={isCode ? '执行代码' : '输入 JSON'} />
      </Form.Item>
      <div className="tool-editor-status"><span>{isCode ? languageLabel : 'JSON'}</span></div>
    </Form>
    <section className="tool-lab-console" aria-label="试跑结果" aria-busy={running}>
      <div className="tool-panel-heading"><h4>运行结果</h4>
        {result && <Tag color={result.status === 'success' ? 'green' : 'red'}>{result.status === 'success' ? '试跑成功' : '试跑失败'}</Tag>}</div>
      <div role="status">
        {error ? <Alert showIcon type="error" message={error} />
          : result ? <>
            {result.error && <Alert showIcon type="error" message={result.error} />}
            {(result.output || result.status === 'success') && <pre aria-label="工具输出" className="tool-console-output" tabIndex={0}>{result.output || '无输出'}</pre>}
            <div className="tool-run-meta"><span>{executedVersion ? `执行版本 v${executedVersion.version}` : '执行版本'} · {result.latency_ms} ms</span>
              <Typography.Text code copyable>{result.tool_version_id}</Typography.Text></div>
          </> : <div className="tool-console-idle">
            <span>{running ? '等待工具返回结果…' : '尚未试跑'}</span></div>}
      </div>
    </section>
  </section>
}

function TrialInput(props: ComponentProps<typeof Input.TextArea>) {
  const gutter = useRef<HTMLPreElement>(null)
  const lines = String(props.value ?? '').split('\n').length
  return <div className="tool-editor-content">
    <pre ref={gutter} aria-hidden="true" className="tool-line-numbers">
      {Array.from({ length: lines }, (_, index) => index + 1).join('\n')}
    </pre>
    <Input.TextArea {...props} rows={11} wrap="off" spellCheck={false} className="tool-trial-input"
      onScroll={event => {
        if (gutter.current) gutter.current.scrollTop = event.currentTarget.scrollTop
      }} />
  </div>
}

type CodeLanguage = 'python' | 'bash'

const codeToolSchema = JSON.stringify({
  type: 'object',
  properties: { code: { type: 'string', description: '要在沙箱里执行的代码' } },
  required: ['code'],
})

function readCodeEndpoint(raw: string): Record<string, unknown> | undefined {
  try {
    const config: unknown = JSON.parse(raw.trim() || '{}')
    if (config && typeof config === 'object' && !Array.isArray(config)) {
      return config as Record<string, unknown>
    }
  } catch {
    // 旧配置保留原始编辑方式。
  }
  return undefined
}

function codeToolLanguage(raw: string): CodeLanguage | undefined {
  const endpoint = readCodeEndpoint(raw)
  if (!endpoint) return undefined
  switch (endpoint.language) {
    case undefined: case '': case 'python': case 'code_run_python': return 'python'
    case 'bash': case 'sh': case 'code_run_bash': return 'bash'
    default: return undefined
  }
}

function CodeLanguageField() {
  return <Form.Item name="language" label="运行语言" rules={[{ required: true, message: '请选择运行语言' }]}>
    <Select placeholder="选择语言" options={[
      { value: 'python', label: 'Python' }, { value: 'bash', label: 'Shell（sh）' },
    ]} />
  </Form.Item>
}

function CreateToolVersionModal({ source, baseVersion, saving, error, onSave, onClose }: {
  source: ToolSource; baseVersion: ToolVersion; saving: boolean; error?: string
  onSave: (input: CreateToolVersionInput) => Promise<void>; onClose: () => void
}) {
  type Values = CreateToolVersionInput & { language?: CodeLanguage }
  const [form] = Form.useForm<Values>()
  const isCode = source === 'code_execution'
  const endpoint = readCodeEndpoint(baseVersion.endpoint_config)
  // 有扩展字段的旧版本保留原始 JSON，避免一次追加版本丢失未知字段。
  const useLanguageField = isCode && (baseVersion.endpoint_config_redacted ||
    (endpoint !== undefined && Object.keys(endpoint).every(key => key === 'language')))
  const previousLanguage = baseVersion.endpoint_config_redacted ? undefined : codeToolLanguage(baseVersion.endpoint_config)

  function submit({ language, ...values }: Values) {
    if (isCode) values.schema_json = codeToolSchema
    if (useLanguageField) {
      // 沿用来源版本原始 JSON，可保留旧的语言别名。
      values.endpoint_config = !baseVersion.endpoint_config_redacted && language === previousLanguage
        ? baseVersion.endpoint_config
        : JSON.stringify({ language })
    }
    return onSave(values)
  }
  return <Modal title={`新建版本 · 基于 v${baseVersion.version}`} open width={640} okText="保存草稿" cancelText="取消"
    confirmLoading={saving} cancelButtonProps={{ disabled: saving }} closable={!saving} maskClosable={false} keyboard={!saving}
    onOk={() => form.submit()} onCancel={onClose}>
    {error && <Alert showIcon type="error" message={error} style={{ marginBottom: 16 }} />}
    <Form form={form} layout="vertical" disabled={saving} onFinish={submit} autoComplete="off"
      initialValues={{
        schema_json: baseVersion.schema_json,
        language: previousLanguage,
        endpoint_config: baseVersion.endpoint_config_redacted ? '' : baseVersion.endpoint_config,
        retry_policy: baseVersion.retry_policy,
        auth_config: '',
      }}>
      {!isCode && <Form.Item name="schema_json" label="参数 Schema" rules={[jsonObjectRule]}>
        <Input.TextArea rows={4} spellCheck={false} />
      </Form.Item>}
      {useLanguageField ? <CodeLanguageField /> : <Form.Item name="endpoint_config" label="端点配置" rules={[
        { required: baseVersion.endpoint_config_redacted, whitespace: true, message: '请重新填写端点配置' },
        jsonObjectRule,
      ]} extra={baseVersion.endpoint_config_redacted ? '旧端点配置已隐藏，请填写不包含查询参数或片段的新地址。' : undefined}>
        <Input.TextArea rows={3} spellCheck={false} />
      </Form.Item>}
      <Form.Item name="retry_policy" label="重试策略" rules={[jsonObjectRule]}>
        <Input.TextArea rows={2} spellCheck={false} />
      </Form.Item>
      {(!isCode || baseVersion.has_auth) && <Form.Item name="auth_config" label="鉴权配置" rules={[jsonObjectRule]}
        extra="留空沿用最新版本的凭据，填写 {} 清空。">
        <Input.Password placeholder="填写单行 JSON 对象" autoComplete="off" />
      </Form.Item>}
    </Form>
  </Modal>
}

function CreateToolModal({ saving, error, onSave, onClose }: {
  saving: boolean; error?: string; onSave: (input: CreateToolInput) => Promise<void>; onClose: () => void
}) {
  type Values = CreateToolInput & { language?: CodeLanguage; mcpEndpoint?: string; cardURL?: string }
  const [form] = Form.useForm<Values>()
  const source = Form.useWatch('source_type', form) ?? 'rest_api'
  function submit({ language, mcpEndpoint, cardURL, ...values }: Values) {
    if (values.source_type === 'a2a') values.endpoint_config = JSON.stringify({ card_url: cardURL?.trim() })
    if (values.source_type === 'mcp_server') values.endpoint_config = mcpEndpoint
    if (values.source_type === 'code_execution') {
      values.endpoint_config = JSON.stringify({ language })
      values.schema_json = codeToolSchema
      // Runner 的服务令牌由平台配置；切换来源后不能提交先前填写的工具凭据。
      values.auth_config = ''
    }
    return onSave(values)
  }
  return <Modal title="注册工具" open width={640} okText="注册" cancelText="取消"
    confirmLoading={saving} cancelButtonProps={{ disabled: saving }} closable={!saving} maskClosable={false} keyboard={!saving}
    onOk={() => form.submit()} onCancel={onClose}>
    {error && <Alert showIcon type="error" message={error} style={{ marginBottom: 16 }} />}
    <Form form={form} layout="vertical" disabled={saving} onFinish={submit} autoComplete="off"
      initialValues={{ source_type: 'rest_api', language: 'python', mcpEndpoint: endpointExamples.mcp_server, schema_json: '{\n  "type": "object"\n}', sensitive: false }}>
      <Form.Item name="name" label="工具名称" rules={[
        { required: true, transform: (value?: string) => value?.trim(), pattern: /^[A-Za-z0-9_-]{1,64}$/, message: '请填写 1–64 个英文字母、数字、下划线或连字符' },
      ]}><Input placeholder="get_order" /></Form.Item>
      <Form.Item name="source_type" label="来源类型" rules={[{ required: true }]}>
        <Select onChange={() => form.setFieldValue('auth_config', '')} options={Object.entries(TOOL_SOURCES).map(([value, label]) => ({ value, label }))} />
      </Form.Item>
      {source === 'internal_sdk' && <Button type="link" onClick={() => form.setFieldsValue({
        name: form.getFieldValue('name') || 'search_knowledge_base', endpoint_config: endpointExamples.internal_sdk,
        schema_json: kbSearchSchema, description: form.getFieldValue('description') || '检索所选知识库并返回相关片段及来源',
      })}>填入知识库检索配置</Button>}
      <Form.Item name="description" label="工具描述"><Input.TextArea rows={2} /></Form.Item>
      {source === 'code_execution' ? <CodeLanguageField /> : <>
        <Form.Item name="schema_json" label="参数 Schema" rules={[{ required: true, whitespace: true }, jsonObjectRule]}>
          <Input.TextArea rows={3} spellCheck={false} />
        </Form.Item>
        {source === 'mcp_server'
          ? <Form.Item name="mcpEndpoint" label="MCP 端点配置" rules={[{ required: true }, jsonObjectRule]}
              extra="url 填服务地址，tool_name 填服务器公布的工具名。">
              <Input.TextArea rows={5} spellCheck={false} />
            </Form.Item>
          : source === 'a2a' ? <Form.Item name="cardURL" label="Agent Card 地址"
              rules={[{ required: true, whitespace: true, message: '请填写远端 Agent 的卡片地址' }]}>
              <Input placeholder="https://agent.example.com/.well-known/agent-card.json" spellCheck={false} />
            </Form.Item>
          : <Form.Item name="endpoint_config" label="端点配置" rules={[jsonObjectRule]}>
              <Input.TextArea rows={2} spellCheck={false} placeholder={endpointExamples[source]} />
            </Form.Item>}
        <Form.Item name="auth_config" label="鉴权配置" rules={[jsonObjectRule]}>
          <Input.Password placeholder="可选，填写单行 JSON 对象" autoComplete="off" />
        </Form.Item>
      </>}
      <Form.Item name="sensitive" label="敏感工具" valuePropName="checked"><Switch /></Form.Item>
    </Form>
  </Modal>
}
