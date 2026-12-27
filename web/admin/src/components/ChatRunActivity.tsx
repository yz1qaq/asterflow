import { Tag } from 'antd'
import type { ChatEvent } from '@/api/chat'

type LiveToolCall = {
  kind: 'tool'
  id: string
  name: string
  arguments?: string
  status: 'running' | 'success' | 'error' | 'cancelled'
  output?: string
  error?: string
  latency?: number
}

export type RunActivity = LiveToolCall | { kind: 'skill'; seq: number; name: string }

const statusLabels = {
  running: { label: '执行中', color: 'processing' },
  success: { label: '已完成', color: 'success' },
  error: { label: '失败', color: 'error' },
  cancelled: { label: '已取消', color: 'default' },
}

export function applyRunEvent(items: RunActivity[], event: ChatEvent): RunActivity[] {
  const data = event.data
  if (!data || typeof data.name !== 'string' || !data.name.trim()) return items

  // 技能校验通过才有触发事件。它没有 call_id，也不需要等待另一个结果事件。
  if (event.type === 'skill_trigger') {
    if (!Number.isSafeInteger(event.seq) || items.some(item => item.kind === 'skill' && item.seq === event.seq)) return items
    return [...items, { kind: 'skill', seq: event.seq, name: data.name }]
  }
  if (typeof data.call_id !== 'string') return items

  // 工具的开始和结果使用同一行，保留开始时在本轮中的顺序。
  const base = { kind: 'tool' as const, id: data.call_id, name: data.name }
  const index = items.findIndex(item => item.kind === 'tool' && item.id === base.id)
  if (event.type === 'tool_call') {
    if (index >= 0) return items
    return [...items, { ...base, status: 'running', arguments: typeof data.arguments === 'string' ? data.arguments : undefined }]
  }
  if (event.type !== 'tool_result' || (data.status !== 'success' && data.status !== 'error')) return items

  const result: LiveToolCall = {
    ...base,
    status: data.status,
    output: typeof data.output === 'string' ? data.output : undefined,
    error: typeof data.error === 'string' ? data.error : undefined,
    latency: typeof data.latency_ms === 'number' ? data.latency_ms : undefined,
  }
  if (index < 0) return [...items, result]
  return items.map((item, i) => i === index ? { ...item, ...result } : item)
}

export function finishPendingTools(items: RunActivity[], status: 'error' | 'cancelled'): RunActivity[] {
  return items.map(item => item.kind === 'tool' && item.status === 'running' ? { ...item, status } : item)
}

export function formatToolJSON(value: string) {
  try {
    return JSON.stringify(JSON.parse(value), null, 2)
  } catch {
    return value
  }
}

export function ChatRunActivity({ items }: { items: RunActivity[] }) {
  if (!items.length) return null

  return <section className="chat-tool-activity" aria-label="本轮执行">
    <h5>本轮执行</h5>
    {items.map(call => call.kind === 'skill'
      ? <div key={`skill:${call.seq}`} className="chat-skill-trigger" role="status">
          <Tag color="purple">触发技能</Tag><span>{call.name}</span>
        </div>
      : <details key={`tool:${call.id}`}>
          <summary>
            <span>{call.name}</span>
            <Tag color={statusLabels[call.status].color}>{statusLabels[call.status].label}</Tag>
            {call.latency !== undefined && <span className="chat-tool-latency">{call.latency} ms</span>}
          </summary>
          {call.arguments && <div>参数<pre>{formatToolJSON(call.arguments)}</pre></div>}
          {call.output !== undefined && <div>结果<pre>{formatToolJSON(call.output)}</pre></div>}
          {call.error && <div>{call.error}</div>}
        </details>)}
  </section>
}
