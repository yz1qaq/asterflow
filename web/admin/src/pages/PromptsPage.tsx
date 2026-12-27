import axios from 'axios'
import { useEffect, useRef, useState } from 'react'
import { Alert, App, Button, Dropdown, Empty, Form, Input, InputNumber, Modal, Popconfirm, Select, Skeleton, Space, Table, Tabs, Tag, Typography } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ResourceBrowser, ResourceHeading } from '@/components/ResourceBrowser'
import { VersionEnvironmentTags } from '@/components/VersionEnvironmentTags'
import { Redirect, useLocation } from 'wouter'
import { getWorkspaceContext, getWorkspaceSelectionError, isWorkspaceUnavailable } from '@/api/iam'
import {
  archivePromptDraft, canWritePrompts, completeRollout, createPrompt, createPromptVersion, diffPromptVersions, getActiveExperiment,
  getPromptError, listEnvEvents, listPromptEnvs, listPrompts, listPromptVersions, listRolloutEvents, parsePromptVariables,
  promotePromptVersion, renderPrompt, rollbackPromptVersion, rollbackRollout, startExperiment, startRollout,
  updateRolloutTraffic, PROMPT_ENVS,
  type CreatePromptInput, type Prompt, type PromptExperiment, type PromptExperimentVariant, type PromptVersion,
} from '@/api/prompts'
import { isSessionValid, useAuthStore } from '@/store/authStore'

type Scope = { userID: string; token: string; workspaceID: string }
type PromptRequest = <T>(signal: AbortSignal, run: () => Promise<T>) => Promise<T>
const contextKey = ({ userID, workspaceID }: Scope) => ['workspace-context', userID, workspaceID]
const promptsKey = ({ userID, workspaceID }: Scope) => ['prompts', userID, workspaceID]
const versionsKey = ({ userID, workspaceID }: Scope, promptID: string) => ['prompt-versions', userID, workspaceID, promptID]
const envsKey = ({ userID, workspaceID }: Scope, promptID: string) => ['prompt-envs', userID, workspaceID, promptID]
const experimentKey = ({ userID, workspaceID }: Scope, promptID: string, env: string) => ['prompt-experiment', userID, workspaceID, promptID, env]
const eventsKey = ({ userID, workspaceID }: Scope, promptID: string, experimentID: string) => ['prompt-events', userID, workspaceID, promptID, experimentID]
const envEventsKey = ({ userID, workspaceID }: Scope, promptID: string, env: string) => ['prompt-env-events', userID, workspaceID, promptID, env]
const timeLabel = (value: string) => Number.isNaN(Date.parse(value)) ? '—' : new Date(value).toLocaleString('zh-CN', { hour12: false })
const diffLineClass = (line: string) => line.startsWith('+ ') ? 'diff-add'
  : line.startsWith('- ') ? 'diff-del' : line.startsWith('--- ') ? 'diff-file' : 'diff-same'

// Unlike queries, form requests are not canceled by React Query on unmount.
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

export function PromptsPage() {
  const session = useAuthStore()
  const [, navigate] = useLocation()
  if (!isSessionValid(session) || !session.user || !session.token) return <Redirect to="/login" />
  return <section aria-labelledby="prompts-heading">
    {session.workspaceId ? <WorkspacePrompts key={`${session.token}:${session.user.id}:${session.workspaceId}`}
      scope={{ userID: session.user.id, token: session.token, workspaceID: session.workspaceId }} />
      : <><ResourceHeading id="prompts-heading" title="提示词管理" />
        <Empty description="请先选择工作空间"><Button type="primary" onClick={() => navigate('/workspaces')}>前往选择空间</Button></Empty></>}
  </section>
}

function WorkspacePrompts({ scope }: { scope: Scope }) {
  const { message } = App.useApp()
  const { userID, token, workspaceID } = scope
  const [access, setAccess] = useState<'checking' | 'denied' | null>(null)
  const accessCheckInFlight = useRef(false)
  const context = useQuery({
    queryKey: contextKey(scope),
    queryFn: async ({ signal }) => {
      const result = await getWorkspaceContext(workspaceID, signal)
      if (result.user_id !== userID) throw new Error('当前身份已变化，请重新登录')
      return result
    },
    retry: false, refetchOnMount: 'always', refetchOnWindowFocus: true,
  })
  useEffect(() => {
    const current = useAuthStore.getState()
    if (context.isFetchedAfterMount && isWorkspaceUnavailable(context.error) && current.token === token
      && current.user?.id === userID && current.workspaceId === workspaceID) {
      current.setWorkspace(null)
      void message.warning(getWorkspaceSelectionError(context.error))
    }
  }, [context.error, context.isFetchedAfterMount, token, userID, workspaceID, message])
  async function recheckAccess(deniedRole?: string) {
    if (accessCheckInFlight.current) return
    accessCheckInFlight.current = true
    setAccess('checking')
    try {
      const result = await context.refetch()
      // If the role did not change, do not remount and repeat an automatically denied list request.
      setAccess(result.isSuccess && result.data.workspace_role === deniedRole ? 'denied' : null)
    } finally {
      accessCheckInFlight.current = false
    }
  }
  const request: PromptRequest = async (signal, run) => {
    try {
      return await run()
    } catch (error) {
      if (!signal.aborted && axios.isAxiosError(error) && error.response?.status === 403) {
        void recheckAccess(context.data?.workspace_role)
      }
      throw error
    }
  }
  const checking = access === 'checking' || !context.isFetchedAfterMount || context.isPending
  const role = !checking && access !== 'denied' && context.isSuccess && context.data.user_id === userID
    ? context.data.workspace_role : undefined
  return <>
    <ResourceHeading id="prompts-heading" title="提示词管理" workspaceID={workspaceID} role={role} />
    {checking ? <div aria-label="正在确认空间权限"><Skeleton active /></div>
      : !role ? <Alert role="alert" type="error" showIcon
        message={context.isError ? getWorkspaceSelectionError(context.error) : '当前无法访问提示词，请重新确认空间权限'}
        action={<Button onClick={() => void recheckAccess()}>重新确认</Button>} />
      : <PromptPanel key={role} scope={scope} writable={canWritePrompts(role)} request={request} />}
  </>
}

type PanelProps = { scope: Scope; writable: boolean; request: PromptRequest }

function PromptPanel({ scope, writable, request }: PanelProps) {
  const { message } = App.useApp()
  const qc = useQueryClient()
  const [selected, setSelected] = useState<string | null>(null)
  const [mode, setMode] = useState<'create' | Prompt | null>(null)
  const [form] = Form.useForm<CreatePromptInput>()
  const [busy, setBusy] = useState(false)
  const [writeError, setWriteError] = useState('')
  const submitting = useRef(false)
  const formSignal = useFormRequest(scope)
  const { workspaceID } = scope
  const prompts = useQuery({ queryKey: promptsKey(scope), queryFn: ({ signal }) => request(signal, () => listPrompts(workspaceID, signal)),
    retry: false, refetchOnMount: 'always' })
  const current = prompts.isSuccess ? (prompts.data.find(prompt => prompt.id === selected) ?? prompts.data[0]) : undefined

  function open(next: 'create' | Prompt) {
    form.resetFields()
    setWriteError('')
    setMode(next)
  }
  function close() {
    if (submitting.current) return
    form.resetFields()
    setWriteError('')
    setMode(null)
  }
  async function save(values: CreatePromptInput) {
    if (!mode || !writable || submitting.current || !prompts.isSuccess) return
    const signal = formSignal()
    if (!signal) return
    submitting.current = true
    setBusy(true)
    setWriteError('')
    try {
      const input = { template: values.template, variables_schema: values.variables_schema }
      const version = await request(signal, async () => mode === 'create'
        ? (await createPrompt(workspaceID, { ...input, name: values.name.trim(), category: values.category?.trim() }, signal)).version
        : createPromptVersion(workspaceID, mode.id, input, signal))
      if (signal.aborted) return
      setSelected(version.prompt_id)
      form.resetFields()
      setMode(null)
      void message.success(mode === 'create' ? '提示词已创建' : `v${version.version} 已保存`)
      if (mode === 'create') void qc.invalidateQueries({ queryKey: promptsKey(scope) })
      void qc.invalidateQueries({ queryKey: versionsKey(scope, version.prompt_id) })
    } catch (error) {
      if (signal.aborted) return
      setWriteError(getPromptError(error, 'save'))
    } finally {
      submitting.current = false
      if (!signal.aborted) setBusy(false)
    }
  }

  // After an access check remounts the panel, cached success is not a fresh list response.
  if (!prompts.isFetchedAfterMount) return <div aria-label="正在读取提示词"><Skeleton active /></div>
  return <>
    {prompts.isError ? <Alert role="alert" type="error" showIcon message={getPromptError(prompts.error, 'read')}
      action={<Button onClick={() => void prompts.refetch()}>重试</Button>} />
      : <ResourceBrowser label="提示词" items={(prompts.data ?? []).map(prompt => ({
        id: prompt.id, name: prompt.name, description: prompt.category || undefined,
      }))} selectedId={current?.id} onSelect={setSelected} pageSize={8} emptyText="当前空间暂无提示词"
        loading={prompts.isFetching}
        actions={<Space size={4}>
          <Button size="small" icon={<ReloadOutlined />} aria-label="刷新提示词" title="刷新提示词"
            loading={prompts.isFetching} onClick={() => void prompts.refetch()} />
          {writable && <Button size="small" type="primary" icon={<PlusOutlined />} aria-label="新建提示词"
            disabled={!prompts.isSuccess} onClick={() => open('create')}>新建</Button>}
        </Space>}>
        {current && <PromptHistory key={current.id} scope={scope} prompt={current} writable={writable}
          request={request} onAppend={() => open(current)} />}
      </ResourceBrowser>}
    {writable && <Modal title={mode === 'create' ? '新建提示词' : `为“${mode?.name ?? ''}”追加版本`} open={mode !== null} width={720} forceRender
      onCancel={close} onOk={() => form.submit()} okText={mode === 'create' ? '创建提示词与 v1' : '保存新版本'} cancelText="取消"
      confirmLoading={busy} cancelButtonProps={{ disabled: busy }} closable={!busy} keyboard={!busy} maskClosable={!busy}>
      {writeError && <Alert className="user-create-error" role="alert" type="error" showIcon message={writeError} />}
      <Form<CreatePromptInput> form={form} layout="vertical" onFinish={save} disabled={busy} preserve={false}>
        {mode === 'create' && <>
          <Form.Item name="name" label="名称" rules={[{ required: true, whitespace: true, message: '请输入提示词名称' }]}><Input /></Form.Item>
          <Form.Item name="category" label="分类（可选）"><Input /></Form.Item>
        </>}
        <Form.Item name="template" label="模板" rules={[{ required: true, message: '请输入模板' }]}
          extra={'支持 Go 模板语法，例如 {{.order_id}}。'}><Input.TextArea autoSize={{ minRows: 8, maxRows: 18 }} /></Form.Item>
        <Form.Item name="variables_schema" label="变量 Schema（可选）"
          extra={'留空使用 {}。例如 {"required":["order_id"]}。'}><Input.TextArea rows={3} /></Form.Item>
      </Form>
    </Modal>}
  </>
}

function PromptHistory({ scope, prompt, writable, request, onAppend }: PanelProps & { prompt: Prompt; onAppend: () => void }) {
  const { message } = App.useApp()
  const qc = useQueryClient()
  const [selectedVersion, setSelectedVersion] = useState<string | null>(null)
  const [tab, setTab] = useState('preview')
  const [publishTarget, setPublishTarget] = useState<PromptVersion | null>(null)
  const [publishError, setPublishError] = useState('')
  const [publishing, setPublishing] = useState(false)
  const [rollbackTarget, setRollbackTarget] = useState<{ env: string; version: PromptVersion } | null>(null)
  const [rollingBack, setRollingBack] = useState(false)
  const rollbackRef = useRef(false)
  const [draftToDelete, setDraftToDelete] = useState<PromptVersion | null>(null)
  const [draftError, setDraftError] = useState('')
  const [deletingDraft, setDeletingDraft] = useState(false)
  const draftRequest = useRef(false)
  const [diffFrom, setDiffFrom] = useState<number | undefined>()
  const [diffTo, setDiffTo] = useState<number | undefined>()
  const [diffResult, setDiffResult] = useState<{ from: number; to: number; text: string } | null>(null)
  const [diffError, setDiffError] = useState('')
  const [diffBusy, setDiffBusy] = useState(false)
  const diffBusyRef = useRef(false)
  const [expEnv, setExpEnv] = useState<string>('dev')
  const [candidateID, setCandidateID] = useState<string | undefined>()
  const [startTraffic, setStartTraffic] = useState<number>(20)
  const [trafficDraft, setTrafficDraft] = useState<number | null>(null)
  const [experimentError, setExperimentError] = useState('')
  const [experimentBusy, setExperimentBusy] = useState<string | null>(null)
  const [lastExperiment, setLastExperiment] = useState<PromptExperiment | null>(null)
  const [variantOpen, setVariantOpen] = useState(false)
  const [variantRows, setVariantRows] = useState<{ versionID?: string; traffic: number }[]>([{ traffic: 50 }, { traffic: 50 }])
  const experimentBusyRef = useRef(false)
  const active = useQuery({ queryKey: experimentKey(scope, prompt.id, expEnv),
    queryFn: ({ signal }) => request(signal, () => getActiveExperiment(scope.workspaceID, prompt.id, expEnv, signal)),
    retry: false, refetchOnMount: 'always' })
  const [publishForm] = Form.useForm<{ env: string }>()
  const publishingRef = useRef(false)
  const formSignal = useFormRequest(scope)
  const history = useQuery({ queryKey: versionsKey(scope, prompt.id),
    queryFn: ({ signal }) => request(signal, () => listPromptVersions(scope.workspaceID, prompt.id, signal)), retry: false, refetchOnMount: 'always' })
  const envs = useQuery({ queryKey: envsKey(scope, prompt.id),
    queryFn: ({ signal }) => request(signal, () => listPromptEnvs(scope.workspaceID, prompt.id, signal)), retry: false, refetchOnMount: 'always' })
  if (!history.isFetchedAfterMount) return <div aria-label="正在读取版本"><Skeleton active /></div>
  const versions = history.data ?? []
  // 列表按版本升序返回。默认查看最新版，也允许固定查看旧版。
  const version = history.isSuccess
    ? (versions.find(row => row.id === selectedVersion) ?? versions[versions.length - 1]) : undefined
  const versionNumber = (id: string) => history.data?.find(row => row.id === id)?.version

  function openPublish(target: PromptVersion) {
    publishForm.resetFields()
    setPublishError('')
    setPublishTarget(target)
  }
  function closePublish() {
    if (publishingRef.current) return
    publishForm.resetFields()
    setPublishError('')
    setPublishTarget(null)
  }
  async function publish({ env }: { env: string }) {
    if (!publishTarget || !writable || publishingRef.current) return
    const signal = formSignal()
    if (!signal) return
    publishingRef.current = true
    setPublishing(true)
    setPublishError('')
    try {
      await request(signal, () => promotePromptVersion(scope.workspaceID, prompt.id, env, publishTarget.id, signal))
      if (signal.aborted) return
      setPublishTarget(null)
      publishForm.resetFields()
      void message.success(`v${publishTarget.version} 已发布到 ${env}`)
      void qc.invalidateQueries({ queryKey: envsKey(scope, prompt.id) })
      void qc.invalidateQueries({ queryKey: ['prompt-env-events', scope.userID, scope.workspaceID, prompt.id] })
    } catch (error) {
      if (signal.aborted) return
      setPublishError(getPromptError(error, 'save'))
    } finally {
      publishingRef.current = false
      if (!signal.aborted) setPublishing(false)
    }
  }
  const fromVer = diffFrom ?? versions[0]?.version
  const toVer = diffTo ?? versions[versions.length - 1]?.version
  async function showDiff() {
    if (diffBusyRef.current || fromVer === undefined || toVer === undefined) return
    const signal = formSignal()
    if (!signal) return
    diffBusyRef.current = true
    setDiffBusy(true)
    setDiffError('')
    try {
      const text = await request(signal, () => diffPromptVersions(scope.workspaceID, prompt.id, fromVer, toVer, signal))
      if (!signal.aborted) setDiffResult({ from: fromVer, to: toVer, text })
    } catch (error) {
      if (signal.aborted) return
      setDiffResult(null)
      setDiffError(getPromptError(error, 'read'))
    } finally {
      diffBusyRef.current = false
      if (!signal.aborted) setDiffBusy(false)
    }
  }

  async function rollback() {
    if (!writable || !rollbackTarget || rollbackRef.current) return
    const signal = formSignal()
    if (!signal) return
    const { env, version: target } = rollbackTarget
    rollbackRef.current = true
    setRollingBack(true)
    try {
      await request(signal, () => rollbackPromptVersion(scope.workspaceID, prompt.id, env, target.id, signal))
      if (signal.aborted) return
      setRollbackTarget(null)
      void message.success(`${env} 已回滚到 v${target.version}`)
      void qc.invalidateQueries({ queryKey: envsKey(scope, prompt.id) })
      void qc.invalidateQueries({ queryKey: ['prompt-env-events', scope.userID, scope.workspaceID, prompt.id] })
    } catch (error) {
      if (signal.aborted) return
      void message.error(getPromptError(error, 'save'))
    } finally {
      rollbackRef.current = false
      if (!signal.aborted) setRollingBack(false)
    }
  }

  async function deleteDraft() {
    if (!draftToDelete || !writable || draftRequest.current) return
    const signal = formSignal()
    if (!signal) return
    const target = draftToDelete
    draftRequest.current = true
    setDeletingDraft(true)
    setDraftError('')
    try {
      await request(signal, () => archivePromptDraft(scope.workspaceID, prompt.id, target.id, signal))
      if (signal.aborted) return
      setDraftToDelete(null)
      setSelectedVersion(id => id === target.id ? null : id)
      setDiffFrom(value => value === target.version ? undefined : value)
      setDiffTo(value => value === target.version ? undefined : value)
      setDiffResult(null)
      setDiffError('')
      setCandidateID(id => id === target.id ? undefined : id)
      void qc.invalidateQueries({ queryKey: versionsKey(scope, prompt.id) })
      void qc.invalidateQueries({ queryKey: ['conversation-prompt-versions', scope.userID, scope.workspaceID, prompt.id] })
      void message.success(`已删除草稿 v${target.version}`)
    } catch (error) {
      if (signal.aborted) return
      setDraftError(axios.isAxiosError(error) && error.response?.data?.code === 'prompt_version_in_use'
        ? '此版本已发布或被引用，无法删除。'
        : getPromptError(error, 'save'))
    } finally {
      draftRequest.current = false
      if (!signal.aborted) setDeletingDraft(false)
    }
  }

  const bindings = envs.isSuccess ? envs.data : []
  const envBindingID = (envs.data ?? []).find(row => row.env === expEnv)?.version_id
  async function runExperiment(action: string, run: (signal: AbortSignal) => Promise<unknown>): Promise<unknown | null> {
    if (experimentBusyRef.current) return null
    const signal = formSignal()
    if (!signal) return null
    experimentBusyRef.current = true
    setExperimentBusy(action)
    setExperimentError('')
    try {
      const result = await request(signal, () => run(signal))
      if (signal.aborted) return null
      void qc.invalidateQueries({ queryKey: experimentKey(scope, prompt.id, expEnv) })
      void qc.invalidateQueries({ queryKey: envsKey(scope, prompt.id) })
      void qc.invalidateQueries({ queryKey: ['prompt-events', scope.userID, scope.workspaceID, prompt.id] })
      void qc.invalidateQueries({ queryKey: ['prompt-env-events', scope.userID, scope.workspaceID, prompt.id] })
      return result
    } catch (error) {
      if (signal.aborted) return null
      setExperimentError(getPromptError(error, 'save'))
      return null
    } finally {
      experimentBusyRef.current = false
      if (!signal.aborted) setExperimentBusy(null)
    }
  }
  async function startGray() {
    if (!writable || !candidateID) return
    const traffic = startTraffic
    const started = await runExperiment('start', signal => startRollout(scope.workspaceID, prompt.id, expEnv, candidateID, traffic, signal))
    if (started) {
      setLastExperiment(started as PromptExperiment)
      setCandidateID(undefined)
      setTrafficDraft(null)
      void message.success(`${expEnv} 已启动灰度：候选 ${traffic}%`)
    }
  }
  async function saveTraffic(exp: PromptExperiment) {
    const traffic = trafficDraft ?? exp.traffic_percent
    const updated = await runExperiment('traffic', signal => updateRolloutTraffic(scope.workspaceID, prompt.id, expEnv, traffic, signal))
    if (updated) {
      setLastExperiment(updated as PromptExperiment)
      setTrafficDraft(null)
      void message.success(`灰度流量已调整到 ${traffic}%`)
    }
  }
  async function finishRollout(exp: PromptExperiment) {
    if (await runExperiment('complete', signal => completeRollout(scope.workspaceID, prompt.id, expEnv, signal))) {
      setLastExperiment({ ...exp, status: 'completed', traffic_percent: 100, completed_at: new Date().toISOString() })
      setTrafficDraft(null)
      void message.success(`${expEnv} 已完成上线`)
    }
  }
  async function stopExperiment(exp: PromptExperiment) {
    if (await runExperiment('rollback', signal => rollbackRollout(scope.workspaceID, prompt.id, expEnv, signal))) {
      setLastExperiment({ ...exp, status: 'rolled_back', traffic_percent: 0, completed_at: new Date().toISOString() })
      setTrafficDraft(null)
      void message.success(`${expEnv} 实验已停止`)
    }
  }
  function changeExpEnv(value: string) {
    setExpEnv(value)
    setCandidateID(undefined)
    setTrafficDraft(null)
    setLastExperiment(null)
    setVariantOpen(false)
    setExperimentError('')
  }
  function openVariantModal() {
    setVariantRows([
      { versionID: versions[0]?.id, traffic: 50 },
      { versionID: versions[1]?.id ?? versions[0]?.id, traffic: 50 },
    ])
    setExperimentError('')
    setVariantOpen(true)
  }
  function closeVariantModal() {
    if (experimentBusy === 'experiment') return
    setVariantOpen(false)
    setExperimentError('')
  }
  async function startVariantExperiment() {
    if (!writable || variantRows.length === 0) return
    if (variantRows.some(row => !row.versionID)) {
      setExperimentError('每个变体都要选择版本')
      return
    }
    const ids = variantRows.map(row => row.versionID as string)
    if (new Set(ids).size !== ids.length) {
      setExperimentError('同一个版本不能重复作为变体')
      return
    }
    const total = variantRows.reduce((sum, row) => sum + row.traffic, 0)
    if (total <= 0 || total > 100) {
      setExperimentError('变体流量合计必须在 1–100 之间')
      return
    }
    const variants: PromptExperimentVariant[] = variantRows.map(row => ({ version_id: row.versionID as string, traffic: row.traffic }))
    const started = await runExperiment('experiment', signal => startExperiment(scope.workspaceID, prompt.id, expEnv, variants, signal))
    if (started) {
      setLastExperiment(started as PromptExperiment)
      setVariantOpen(false)
      void message.success(`${expEnv} 已启动多变体实验`)
    }
  }

  function experimentCard(exp: PromptExperiment, live: boolean) {
    const candidateNumber = exp.candidate_version_id ? versionNumber(exp.candidate_version_id) : undefined
    const statusLabel = live ? '进行中' : exp.status === 'completed' ? '已完成' : '已停止'
    return <div className="prompt-env-item prompt-experiment-card" aria-label={live ? '当前实验' : '最近一次实验'}>
      <Space wrap><Tag color={live ? 'processing' : 'default'}>{statusLabel}</Tag>
        <Typography.Text strong>{exp.candidate_version_id
          ? `候选 v${candidateNumber ?? exp.candidate_version_id.slice(0, 8)} 占 ${exp.traffic_percent}%`
          : `多变体实验：${exp.variants.map(variant => `v${versionNumber(variant.version_id) ?? variant.version_id.slice(0, 8)} ${variant.traffic}%`).join('，')}`}</Typography.Text></Space>
      <Typography.Text type="secondary">其余流量走 {expEnv} 当前指针；开始于 {timeLabel(exp.started_at)}</Typography.Text>
      {live && writable && exp.candidate_version_id && <Space wrap align="end">
        <InputNumber aria-label="灰度流量" min={1} max={99} value={trafficDraft ?? exp.traffic_percent}
          onChange={value => setTrafficDraft(typeof value === 'number' ? value : null)} />
        <Button loading={experimentBusy === 'traffic'} disabled={experimentBusy !== null} onClick={() => void saveTraffic(exp)}>保存比例</Button>
        <Popconfirm title="完成上线？" description="候选成为该环境基线，全部用户切换。" okText="完成上线" cancelText="取消"
          onConfirm={() => void finishRollout(exp)}>
          <Button type="primary" loading={experimentBusy === 'complete'} disabled={experimentBusy !== null}>完成上线</Button>
        </Popconfirm>
      </Space>}
      {live && writable && <Popconfirm title="停止这个实验？" description="用户回到环境当前指针；指针不变。" okText="停止实验" cancelText="取消"
        onConfirm={() => void stopExperiment(exp)}>
        <Button danger loading={experimentBusy === 'rollback'} disabled={experimentBusy !== null}>停止实验</Button>
      </Popconfirm>}
      <PromptTimeline scope={scope} promptID={prompt.id} experimentID={exp.id} request={request} />
    </div>
  }

  return <section aria-labelledby="prompt-history-heading">
    <div className="model-section-heading"><div>
      <Typography.Title level={3} id="prompt-history-heading">{prompt.name}</Typography.Title>
      <Space size={[10, 2]} wrap className="resource-detail-meta">
        {prompt.category && <Typography.Text type="secondary">{prompt.category}</Typography.Text>}
        <Typography.Text className="workspace-id" type="secondary" title={prompt.id}
          copyable={{ text: prompt.id }}>ID {prompt.id.slice(0, 8)}</Typography.Text>
        <Typography.Text type="secondary">创建于 {timeLabel(prompt.created_at)}</Typography.Text>
      </Space></div>
      <Space wrap><Button icon={<ReloadOutlined />} loading={history.isFetching || envs.isFetching}
        onClick={() => { void history.refetch(); void envs.refetch() }}>刷新</Button>
        {writable && <Button disabled={!history.isSuccess} onClick={onAppend}>追加版本</Button>}</Space></div>
    {envs.isError && (tab === 'versions' || tab === 'preview') && <Alert className="version-env-alert" role="alert"
      type="warning" showIcon message="无法读取发布环境" action={<Button size="small" onClick={() => void envs.refetch()}>重试</Button>} />}
    <Tabs activeKey={tab === 'compare' && versions.length < 2 ? 'preview' : tab} onChange={setTab} items={[
      {
        key: 'preview', label: '模板预览',
        children: history.isError ? <Alert role="alert" type="error" showIcon message={getPromptError(history.error, 'read')}
          action={<Button onClick={() => void history.refetch()}>重试版本</Button>} />
          : version ? <section aria-label={`v${version.version} 版本内容`}>
            <Space className="prompt-preview-toolbar" size={[10, 4]} wrap>
              <Select aria-label="预览版本" value={version.id} onChange={setSelectedVersion} style={{ minWidth: 96 }}
                options={[...versions].reverse().map(row => ({ value: row.id, label: `v${row.version}` }))} />
              {bindings.filter(binding => binding.version_id === version.id).map(binding =>
                <Tag key={binding.env} className="version-env-tag" bordered={false}>{binding.env}</Tag>)}
              <Typography.Text type="secondary">{timeLabel(version.created_at)}</Typography.Text>
              {writable && <Button type="link" size="small" onClick={() => openPublish(version)}>发布此版本</Button>}
            </Space>
            <pre className="prompt-text" aria-label="模板">{version.template || '（空文本）'}</pre>
            <details className="prompt-schema-disclosure">
              <summary>变量 Schema</summary><pre className="prompt-text">{version.variables_schema}</pre>
            </details>
            {writable && <PromptPreview key={version.id} scope={scope} version={version} request={request} />}
          </section> : <Empty description="此提示词暂无版本" />,
      },
      {
        key: 'versions', label: '版本历史',
        children: <>
          {history.isError ? <Alert role="alert" type="error" showIcon message={getPromptError(history.error, 'read')}
            action={<Button onClick={() => void history.refetch()}>重试版本</Button>} />
            : <Table<PromptVersion> rowKey="id" dataSource={[...versions].reverse()} loading={history.isFetching} scroll={{ x: 520 }} size="small"
              pagination={{ pageSize: 8, hideOnSinglePage: true }} locale={{ emptyText: <Empty description="此提示词暂无版本" /> }}
              columns={[
                { title: '版本 / ID', render: (_, row) => <Space direction="vertical" size={4}>
                  <VersionEnvironmentTags version={row.version} versionID={row.id} bindings={bindings} />
                  <Typography.Text className="workspace-id" type="secondary" title={row.id}
                    copyable={{ text: row.id }}>{row.id.slice(0, 8)}</Typography.Text>
                </Space> },
                { title: '创建时间', dataIndex: 'created_at', width: 150, render: timeLabel },
                { title: '操作', width: 210, render: (_, row) => {
                  const previous = versions.reduce<PromptVersion | undefined>(
                    (best, item) => item.version < row.version && (!best || item.version > best.version) ? item : best,
                    undefined,
                  )
                  const boundEnvs = bindings.filter(binding => binding.version_id === row.id)
                  return <Space size="small" wrap>
                    <Button size="small" type={version?.id === row.id ? 'primary' : 'default'}
                      onClick={() => { setSelectedVersion(row.id); setTab('preview') }} aria-label={`查看 v${row.version} 内容`}>查看内容</Button>
                    {writable && <Button size="small" onClick={() => openPublish(row)}>发布</Button>}
                    {writable && previous && boundEnvs.length > 0 && <Dropdown trigger={['click']} menu={{
                      items: boundEnvs.map(binding => ({ key: binding.env, label: `${binding.env} → v${previous.version}` })),
                      onClick: ({ key }) => setRollbackTarget({ env: key, version: previous }),
                    }}>
                      <Button size="small">回滚</Button>
                    </Dropdown>}
                    {writable && envs.isSuccess && row.version > 1 && boundEnvs.length === 0 &&
                      <Button size="small" danger onClick={() => { setDraftError(''); setDraftToDelete(row) }}>删除草稿</Button>}
                  </Space>
                } },
              ]} />}
        </>,
      },
      ...(versions.length >= 2 ? [{
        key: 'compare', label: '版本对比',
        children: <section aria-label="版本对比">
          <Space wrap align="end">
            <Space direction="vertical" size={2}><Typography.Text>起始版本</Typography.Text>
              <Select aria-label="起始版本" style={{ minWidth: 110 }} value={fromVer}
                onChange={value => { setDiffFrom(value); setDiffResult(null); setDiffError('') }}
                options={versions.map(row => ({ value: row.version, label: `v${row.version}` }))} /></Space>
            <Space direction="vertical" size={2}><Typography.Text>目标版本</Typography.Text>
              <Select aria-label="目标版本" style={{ minWidth: 110 }} value={toVer}
                onChange={value => { setDiffTo(value); setDiffResult(null); setDiffError('') }}
                options={versions.map(row => ({ value: row.version, label: `v${row.version}` }))} /></Space>
            <Button type="primary" loading={diffBusy} onClick={() => void showDiff()}>查看差异</Button>
          </Space>
          {diffError && <Alert role="alert" type="error" showIcon message={diffError} />}
          {diffResult && <div role="status" aria-label={`v${diffResult.from} 到 v${diffResult.to} 差异`}>
            <pre className="prompt-diff">{diffResult.text.split('\n')
              .filter((line, index, lines) => line !== '' || index < lines.length - 1)
              .map((line, index) => <span key={index} className={diffLineClass(line)}>{line}{'\n'}</span>)}</pre>
          </div>}
        </section>,
      }] : []),
      {
        key: 'env-events', label: '发布记录',
        children: <EnvEventTimeline scope={scope} promptID={prompt.id} request={request} versionNumber={versionNumber} />,
      },
      {
        key: 'experiments', label: '实验灰度',
        children: <section aria-label="实验与灰度">
          <Space wrap><Typography.Text>环境</Typography.Text>
            <Select aria-label="实验环境" style={{ minWidth: 110 }} value={expEnv} onChange={changeExpEnv}
              options={PROMPT_ENVS.map(env => ({ value: env, label: env }))} /></Space>
          {!active.isFetchedAfterMount ? <div aria-label="正在读取实验"><Skeleton active paragraph={{ rows: 1 }} /></div>
            : active.isError ? <Alert role="alert" type="error" showIcon message={getPromptError(active.error, 'read')}
              action={<Button onClick={() => void active.refetch()}>重试实验</Button>} />
            : active.data ? experimentCard(active.data, true)
            : <>
              {lastExperiment && experimentCard(lastExperiment, false)}
              <div className="prompt-env-item prompt-experiment-card" aria-label="新实验">
              {!lastExperiment && <Typography.Text type="secondary">暂无进行中的实验</Typography.Text>}
              {writable && versions.length >= 2 && <Space wrap align="end">
                <Space direction="vertical" size={2}><Typography.Text>候选版本</Typography.Text>
                  <Select aria-label="候选版本" style={{ minWidth: 130 }} placeholder="选择候选版本" value={candidateID}
                    onChange={setCandidateID}
                    options={versions.filter(row => row.id !== envBindingID).map(row => ({ value: row.id, label: `v${row.version}` }))} /></Space>
                <Space direction="vertical" size={2}><Typography.Text>流量 %</Typography.Text>
                  <InputNumber aria-label="启动流量" min={1} max={99} value={startTraffic}
                    onChange={value => setStartTraffic(typeof value === 'number' ? value : 20)} /></Space>
                <Button type="primary" loading={experimentBusy === 'start'} disabled={!candidateID || experimentBusy !== null}
                  onClick={() => void startGray()}>启动灰度</Button>
                <Button onClick={openVariantModal} disabled={experimentBusy !== null}>启动多变体实验</Button>
              </Space>}
              </div>
            </>}
          {experimentError && !variantOpen && <Alert className="user-create-error" role="alert" type="error" showIcon message={experimentError} />}
        </section>,
      },
    ]} />
    {writable && <Modal title={`在 ${expEnv} 启动多变体实验`} open={variantOpen} forceRender
      onCancel={closeVariantModal} onOk={() => void startVariantExperiment()} okText="启动实验" cancelText="取消"
      confirmLoading={experimentBusy === 'experiment'} cancelButtonProps={{ disabled: experimentBusy !== null }}
      closable={experimentBusy === null} keyboard={experimentBusy === null} maskClosable={experimentBusy === null}>
      <Typography.Paragraph className="user-form-help">
        流量合计须为 1–100%，剩余流量使用已发布版本。
      </Typography.Paragraph>
      {experimentError && <Alert className="user-create-error" role="alert" type="error" showIcon message={experimentError} />}
      <Space direction="vertical" size="small" style={{ width: '100%' }}>
        {variantRows.map((row, index) => <Space key={index} wrap>
          <Select aria-label={`变体 ${index + 1} 版本`} style={{ minWidth: 150 }} placeholder="选择版本" value={row.versionID}
            onChange={value => setVariantRows(rows => rows.map((item, i) => i === index ? { ...item, versionID: value } : item))}
            options={versions.map(item => ({ value: item.id, label: `v${item.version}` }))} />
          <InputNumber aria-label={`变体 ${index + 1} 流量`} min={0} max={100} value={row.traffic}
            onChange={value => setVariantRows(rows => rows.map((item, i) => i === index
              ? { ...item, traffic: typeof value === 'number' ? value : 0 } : item))} />
          <Button size="small" danger disabled={variantRows.length <= 1 || experimentBusy !== null}
            onClick={() => setVariantRows(rows => rows.filter((_, i) => i !== index))}>移除</Button>
        </Space>)}
        <Space wrap>
          <Button size="small" disabled={variantRows.length >= 5 || experimentBusy !== null}
            onClick={() => setVariantRows(rows => [...rows, { traffic: 20 }])}>添加变体</Button>
          <Typography.Text type="secondary">合计 {variantRows.reduce((sum, row) => sum + row.traffic, 0)}%</Typography.Text>
        </Space>
      </Space>
    </Modal>}
    {writable && <Modal title={publishTarget ? `发布 v${publishTarget.version}` : '发布版本'}
      open={publishTarget !== null} forceRender
      onCancel={closePublish} onOk={() => publishForm.submit()} okText="发布" cancelText="取消"
      confirmLoading={publishing} cancelButtonProps={{ disabled: publishing }} closable={!publishing} keyboard={!publishing} maskClosable={!publishing}>
      {publishError && <Alert className="user-create-error" role="alert" type="error" showIcon message={publishError} />}
      <Form form={publishForm} layout="vertical" initialValues={{ env: 'dev' }}
        onFinish={publish} disabled={publishing} preserve={false}>
        <Form.Item name="env" label="目标环境" rules={[{ required: true, message: '请选择环境' }]}>
          <Select options={PROMPT_ENVS.map(env => ({ value: env, label: env }))} />
        </Form.Item>
      </Form>
    </Modal>}
    {writable && <Modal title={rollbackTarget ? `回滚 ${rollbackTarget.env} 到 v${rollbackTarget.version.version}？` : '回滚版本'}
      open={rollbackTarget !== null} okText="回滚" cancelText="取消" confirmLoading={rollingBack}
      onOk={() => void rollback()} onCancel={() => { if (!rollbackRef.current) setRollbackTarget(null) }}
      cancelButtonProps={{ disabled: rollingBack }} closable={!rollingBack} keyboard={!rollingBack} maskClosable={!rollingBack} />}
    {writable && <Modal title={draftToDelete ? `删除草稿 v${draftToDelete.version}？` : '删除草稿'}
      open={draftToDelete !== null} okText="删除" cancelText="取消" confirmLoading={deletingDraft}
      okButtonProps={{ danger: true }} maskClosable={false} closable={!deletingDraft}
      keyboard={!deletingDraft} cancelButtonProps={{ disabled: deletingDraft }}
      onOk={() => void deleteDraft()} onCancel={() => { if (!draftRequest.current) setDraftToDelete(null) }}>
      <Typography.Text>草稿将从列表移除，版本号保留。</Typography.Text>
      {draftError && <Alert className="version-env-alert" type="error" showIcon role="alert" message={draftError} />}
    </Modal>}
  </section>
}

const envActionLabel: Record<string, string> = { published: '发布', rolled_back: '回滚' }

function EnvEventTimeline({ scope, promptID, request, versionNumber }: {
  scope: Scope; promptID: string; request: PromptRequest; versionNumber: (id: string) => number | undefined
}) {
  const [env, setEnv] = useState('dev')
  const events = useQuery({ queryKey: envEventsKey(scope, promptID, env),
    queryFn: ({ signal }) => request(signal, () => listEnvEvents(scope.workspaceID, promptID, env, signal)),
    retry: false, refetchOnMount: 'always' })
  const versionLabel = (id?: string) => id ? `v${versionNumber(id) ?? id.slice(0, 8)}` : '首次发布'
  return <div className="prompt-timeline prompt-env-history" aria-label="发布记录">
    <Space wrap>
      <Select aria-label="记录环境" style={{ minWidth: 100 }} value={env} onChange={setEnv}
        options={PROMPT_ENVS.map(item => ({ value: item, label: item }))} />
      <Button size="small" icon={<ReloadOutlined />} loading={events.isFetching} onClick={() => void events.refetch()}>刷新</Button></Space>
    {!events.isFetchedAfterMount ? <Skeleton active paragraph={{ rows: 1 }} />
      : events.isError ? <Alert role="alert" type="error" showIcon message={getPromptError(events.error, 'read')} />
      : (events.data ?? []).length === 0 ? <Typography.Text type="secondary">暂无发布记录</Typography.Text>
      : <ul>{(events.data ?? []).map(event => <li key={event.id}>
        <Tag>{envActionLabel[event.action] ?? event.action}</Tag>
        <Typography.Text>{versionLabel(event.from_version_id)} → {versionLabel(event.to_version_id)}</Typography.Text>
        {event.detail && <Typography.Text type="secondary">{event.detail}</Typography.Text>}
        <Typography.Text type="secondary">{timeLabel(event.created_at)} · {event.actor.slice(0, 8)}</Typography.Text>
      </li>)}</ul>}
  </div>
}

const rolloutActionLabel: Record<string, string> = {
  started: '启动实验', traffic_changed: '调整流量', completed: '完成上线', rolled_back: '停止实验',
}

function PromptTimeline({ scope, promptID, experimentID, request }: {
  scope: Scope; promptID: string; experimentID: string; request: PromptRequest
}) {
  const events = useQuery({ queryKey: eventsKey(scope, promptID, experimentID),
    queryFn: ({ signal }) => request(signal, () => listRolloutEvents(scope.workspaceID, promptID, experimentID, signal)),
    retry: false, refetchOnMount: 'always' })
  return <div className="prompt-timeline" aria-label="实验事件">
    <Typography.Text strong>事件时间线</Typography.Text>
    {!events.isFetchedAfterMount ? <Skeleton active paragraph={{ rows: 1 }} />
      : events.isError ? <Alert role="alert" type="error" showIcon message={getPromptError(events.error, 'read')} />
      : (events.data ?? []).length === 0 ? <Typography.Text type="secondary">暂无事件</Typography.Text>
      : <ul>{(events.data ?? []).map(event => <li key={event.id}>
        <Tag>{rolloutActionLabel[event.action] ?? event.action}</Tag>
        <Typography.Text>{event.from_traffic}% → {event.to_traffic}%</Typography.Text>
        {event.detail && <Typography.Text type="secondary">{event.detail}</Typography.Text>}
        <Typography.Text type="secondary">{timeLabel(event.created_at)} · {event.actor.slice(0, 8)}</Typography.Text>
      </li>)}</ul>}
  </div>
}

function PromptPreview({ scope, version, request }: { scope: Scope; version: PromptVersion; request: PromptRequest }) {
  const formSignal = useFormRequest(scope)
  const submitting = useRef(false)
  const [busy, setBusy] = useState(false)
  const [errorText, setErrorText] = useState('')
  const [rendered, setRendered] = useState<string | null>(null)

  function clearResult() { setErrorText(''); setRendered(null) }
  async function preview({ vars }: { vars: string }) {
    const signal = formSignal()
    if (submitting.current || !signal) return
    submitting.current = true
    setBusy(true)
    clearResult()
    try {
      const result = await request(signal, () => renderPrompt(scope.workspaceID, version.prompt_id, version.id, parsePromptVariables(vars), signal))
      if (!signal.aborted) setRendered(result)
    } catch (error) {
      if (signal.aborted) return
      setErrorText(getPromptError(error, 'preview'))
    } finally {
      submitting.current = false
      if (!signal.aborted) setBusy(false)
    }
  }

  return <Form<{ vars: string }> layout="vertical" initialValues={{ vars: '{}' }} onFinish={preview} onValuesChange={clearResult} disabled={busy}>
    <Form.Item name="vars" label="预览变量" extra={'JSON 对象，例如 {"order_id":"ORD-1001"}。'}>
      <Input.TextArea rows={3} />
    </Form.Item>
    <Form.Item><Button type="primary" htmlType="submit" loading={busy}>渲染预览 v{version.version}</Button></Form.Item>
    {errorText && <Alert role="alert" type="error" showIcon message={errorText} />}
    {rendered !== null && <div role="status"><Typography.Text strong>预览结果</Typography.Text>
      <pre className="prompt-text">{rendered || '（空文本）'}</pre></div>}
  </Form>
}
