import { Button, Typography } from 'antd'
import { CheckCircleOutlined, ClockCircleOutlined, ExclamationCircleOutlined, ReloadOutlined } from '@ant-design/icons'
import { useQuery } from '@tanstack/react-query'
import { checkEndpoint, type CheckEndpoint, type CheckResult } from '@/api/system'
import './SystemStatusPage.css'

function useSystemCheck(endpoint: CheckEndpoint) {
  return useQuery({
    queryKey: ['system-check', endpoint],
    queryFn: ({ signal }) => checkEndpoint(endpoint, signal),
    retry: false,
  })
}

interface CheckRow {
  name: string
  endpoint: CheckEndpoint
  fetching: boolean
  result?: CheckResult
}

function ProbeRow({ name, endpoint, fetching, result }: CheckRow) {
  const waiting = fetching || !result
  const healthy = result?.state === 'healthy'
  const state = waiting ? 'pending' : healthy ? 'healthy' : 'failed'
  const label = waiting ? '检查中' : healthy ? '正常' : result.state === 'unreachable' ? '无法连接'
    : endpoint === '/readyz' ? '未就绪' : '响应异常'

  return <tr>
    <th scope="row">
      {name}
      {!waiting && !healthy && <span className="probe-error-detail">{result.detail}</span>}
    </th>
    <td><code>{endpoint}</code></td>
    <td><span className="probe-state" data-state={state}>{label}</span></td>
    <td className="probe-metric">{waiting ? '—' : result.httpStatus ?? '无响应'}</td>
    <td className="probe-metric">{waiting ? '—' : `${result.durationMs} ms`}</td>
  </tr>
}

export function SystemStatusPage() {
  const health = useSystemCheck('/healthz')
  const readiness = useSystemCheck('/readyz')
  const checking = health.isFetching || readiness.isFetching || !health.data || !readiness.data
  const alive = health.data?.state === 'healthy'
  const ready = alive && readiness.data?.state === 'healthy'
  const lastUpdated = Math.max(health.dataUpdatedAt, readiness.dataUpdatedAt)
  const state = checking ? 'pending' : ready ? 'healthy' : 'failed'
  const message = checking ? '正在检查服务' : ready ? '服务已就绪' : alive ? '依赖尚未就绪' : '后端检查未通过'
  const description = checking ? '等待后端返回探针结果。'
    : ready ? '后端服务与平台依赖均可响应。'
    : alive ? '后端仍能响应请求，请检查依赖服务后重试。'
    : '请确认后端服务已启动，再重新检查。'
  const rows: CheckRow[] = [
    { name: '后端存活', endpoint: '/healthz', fetching: health.isFetching, result: health.data },
    { name: '服务就绪', endpoint: '/readyz', fetching: readiness.isFetching, result: readiness.data },
  ]

  return <section className="system-console" aria-labelledby="system-title">
    <div className="page-heading">
      <Typography.Title level={2} id="system-title">系统状态</Typography.Title>
      <Button icon={<ReloadOutlined />} loading={health.isFetching || readiness.isFetching}
        onClick={() => { void Promise.all([health.refetch(), readiness.refetch()]) }}>重新检查</Button>
    </div>

    <section className="probe-panel" aria-label="服务检查">
      <div className="probe-summary">
        <div className="probe-announcement" role="status" aria-atomic="true">
          <span className="probe-symbol" data-state={state} aria-hidden="true">
            {checking ? <ClockCircleOutlined /> : ready ? <CheckCircleOutlined /> : <ExclamationCircleOutlined />}
          </span>
          <div><h3>{message}</h3><p>{description}</p></div>
        </div>
        <div className="probe-updated">最近检查
          {lastUpdated ? <time dateTime={new Date(lastUpdated).toISOString()}>
            {new Date(lastUpdated).toLocaleTimeString('zh-CN', { hour12: false })}
          </time> : <span>—</span>}
        </div>
      </div>
      <div className="probe-table-scroll">
        <table className="probe-table" aria-label="检查结果" aria-busy={checking}>
          <thead><tr>
            <th scope="col">检查项</th><th scope="col">探针路径</th><th scope="col">结果</th>
            <th scope="col" className="probe-metric">HTTP 状态</th><th scope="col" className="probe-metric">耗时</th>
          </tr></thead>
          <tbody>{rows.map(row => <ProbeRow key={row.endpoint} {...row} />)}</tbody>
        </table>
      </div>
    </section>
  </section>
}
