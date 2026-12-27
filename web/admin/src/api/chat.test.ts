import { afterEach, describe, expect, it, vi } from 'vitest'
import { getChatError, streamChat } from './chat'
import { applyRunEvent, finishPendingTools, type RunActivity } from '@/components/ChatRunActivity'
import { getConversation } from './conversations'
import { api } from './client'
import { useAuthStore } from '@/store/authStore'

function sseResponse(lines: string[], status = 200) {
  const encoder = new TextEncoder()
  const body = new ReadableStream({
    start(controller) {
      for (const line of lines) controller.enqueue(encoder.encode(`data: ${line}\n\n`))
      controller.close()
    },
  })
  return new Response(body, { status, headers: { 'Content-Type': 'text/event-stream' } })
}

describe('streamChat', () => {
  afterEach(() => vi.restoreAllMocks())

  it('yields ordered SSE events and sends scoped headers', async () => {
    vi.spyOn(useAuthStore, 'getState').mockReturnValue({ token: 'test-token' } as never)
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(sseResponse([
      '{"seq":1,"type":"run_started"}',
      '{"seq":2,"type":"model_delta","data":{"content":"he"}}',
      '{"seq":3,"type":"model_delta","data":{"content":"llo"}}',
      '{"seq":4,"type":"run_completed","data":{"assistant_message_id":"m1"}}',
    ]))

    const controller = new AbortController()
    const events = []
    for await (const event of streamChat('space-a', 'conv-1', 'hi', undefined, controller.signal)) {
      events.push(event)
    }

    expect(events.map(event => event.type)).toEqual(['run_started', 'model_delta', 'model_delta', 'run_completed'])
    expect(events[1].data).toEqual({ content: 'he' })
    expect(fetchMock).toHaveBeenCalledOnce()
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/v1/conversations/conv-1/chat')
    expect(init?.method).toBe('POST')
    expect((init?.headers as Record<string, string>)['X-Workspace-ID']).toBe('space-a')
    expect(JSON.parse(init?.body as string)).toEqual({ input: 'hi' })
  })

  it('preserves an explicit empty template variable object', async () => {
    vi.spyOn(useAuthStore, 'getState').mockReturnValue({ token: 'test-token' } as never)
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(sseResponse([]))
    const stream = streamChat('space-a', 'conv-1', '', {}, new AbortController().signal)

    expect(await stream.next()).toEqual({ done: true, value: undefined })
    expect(JSON.parse(fetchMock.mock.calls[0][1]?.body as string)).toEqual({ input: '', vars: {} })
  })

  it('shows a skill by event sequence without a call ID and keeps tool results in place', async () => {
    vi.spyOn(useAuthStore, 'getState').mockReturnValue({ token: 'test-token' } as never)
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(sseResponse([
      '{"seq":3,"type":"skill_trigger","data":{"name":"refund","body":"not displayed"}}',
      '{"seq":4,"type":"tool_call","data":{"call_id":"3","name":"get_order","arguments":"{}"}}',
      '{"seq":5,"type":"tool_result","data":{"call_id":"3","name":"get_order","status":"success","output":"shipped"}}',
      '{"seq":6,"type":"model_delta","data":{"content":"answer"}}',
    ]))
    let items: RunActivity[] = []
    for await (const event of streamChat('space-a', 'conv-1', '/refund', undefined, new AbortController().signal)) {
      items = applyRunEvent(items, event)
    }
    expect(items).toEqual([
      { kind: 'skill', seq: 3, name: 'refund' },
      { kind: 'tool', id: '3', name: 'get_order', arguments: '{}', status: 'success', output: 'shipped' },
    ])
  })

  it('ignores empty triggers and repeated frames, and cancels only unfinished tools', () => {
    const trigger = { seq: 1, type: 'skill_trigger', data: { name: 'refund' } }
    let items = applyRunEvent([], trigger)
    items = applyRunEvent(items, trigger)
    items = applyRunEvent(items, { ...trigger, seq: 2, data: { name: '  ' } })
    items = applyRunEvent(items, { ...trigger, seq: 3 })
    items = applyRunEvent(items, { type: 'tool_call', seq: 4, data: { call_id: 'o1', name: 'get_order' } })
    expect(finishPendingTools(items, 'cancelled')).toEqual([
      { kind: 'skill', seq: 1, name: 'refund' },
      { kind: 'skill', seq: 3, name: 'refund' },
      { kind: 'tool', id: 'o1', name: 'get_order', status: 'cancelled' },
    ])
  })

  it('removes internal skill transcripts from history without hiding a registered tool named skill', async () => {
    const msg = (id: string, role: string, content = '') =>
      ({ id, role, content, conversation_id: 'c', created_at: 'now' })
    const load = { id: 'db-id', name: 'skill', provider_call_id: 's', result: 'internal body' }
    const order = { id: 'order-id', name: 'get_order', provider_call_id: 'o', tool_id: 'orders' }
    const registered = { ...load, tool_version_id: 'real-version', result: 'ordinary' }
    const history = [
      msg('1', 'user', '/refund'),
      { ...msg('2', 'assistant'), tool_calls: [load, order] },
      { ...msg('3', 'tool', 'shipped'), tool_call_id: 'o' },
      { ...msg('4', 'tool', 'internal body'), tool_call_id: 's' },
      { ...msg('5', 'assistant'), tool_calls: [load] },
      { ...msg('6', 'tool', 'error:skill unavailable'), tool_call_id: 's' },
      msg('7', 'assistant', 'done'),
      msg('8', 'user', 'continue'),
      { ...msg('9', 'assistant'), tool_calls: [registered] },
      { ...msg('10', 'tool', 'ordinary'), tool_call_id: 's' },
    ]
    vi.spyOn(api, 'get').mockResolvedValueOnce({ data: {
      conversation: { id: 'c', workspace_id: 'w', user_id: 'u', agent_id: 'a', agent_version_id: 'v',
        status: 'active', started_at: 'now' },
      messages: history,
    } })
    const { messages } = await getConversation('w', 'c')
    expect(messages.map(m => m.id)).toEqual(['1', '2', '3', '7', '8', '9', '10'])
    expect(messages[1].tool_calls).toEqual([order])
    expect(messages[5].tool_calls).toEqual([registered])
    expect(JSON.stringify(messages)).not.toContain('internal body')
  })

  it('sends an explicitly selected template version', async () => {
    vi.spyOn(useAuthStore, 'getState').mockReturnValue({ token: 'test-token' } as never)
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(sseResponse([]))
    const stream = streamChat('space-a', 'conv-1', '', { order_id: 'ORD-42' }, new AbortController().signal, 'v2-id')

    await stream.next()
    expect(JSON.parse(fetchMock.mock.calls[0][1]?.body as string)).toEqual({
      input: '', vars: { order_id: 'ORD-42' }, user_prompt_version_id: 'v2-id',
    })
  })

  it('throws a readable error on a non-2xx response', async () => {
    vi.spyOn(useAuthStore, 'getState').mockReturnValue({ token: 'test-token' } as never)
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(sseResponse(['oops'], 404))

    const controller = new AbortController()
    await expect(async () => {
      for await (const _event of streamChat('space-a', 'conv-1', 'hi', undefined, controller.signal)) {
        // consume
      }
    }).rejects.toThrow()
  })

  it('reports abort as a readable message', async () => {
    vi.spyOn(useAuthStore, 'getState').mockReturnValue({ token: 'test-token' } as never)
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new DOMException('aborted', 'AbortError'))
    expect(getChatError(new DOMException('aborted', 'AbortError'))).toBe('已取消')
  })
})
