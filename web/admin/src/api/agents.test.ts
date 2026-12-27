import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from './client'
import { createAgent, createAgentVersion, readAgentConfig } from './agents'
import { listPublishedSkillOptions } from './skills'

afterEach(() => vi.restoreAllMocks())

describe('Agent version configuration', () => {
  it('distinguishes legacy snapshots from an explicitly disabled network policy', () => {
    expect(readAgentConfig('{}')).toMatchObject({ allow_network: true, max_steps: 6 })
    expect(readAgentConfig('{"network_policy_set":true,"max_steps":-1}'))
      .toMatchObject({ allow_network: false, max_steps: 6 })
    expect(readAgentConfig('{"network_policy_set":true,"allow_network":true,"max_steps":3}'))
      .toMatchObject({ allow_network: true, max_steps: 3 })
    expect(readAgentConfig('{')).toBeNull()
    expect(readAgentConfig('null')).toBeNull()
  })

  it('sends explicit defaults for creation and keeps the selected versions on append', async () => {
    const agent = { id: 'a', workspace_id: 'w', name: 'support', description: '', template: 'general', created_at: 'now' }
    const version = { id: 'v1', agent_id: 'a', version: 1, snapshot_json: '{}', created_at: 'now' }
    const post = vi.spyOn(api, 'post')
      .mockResolvedValueOnce({ data: { agent, version } })
      .mockResolvedValueOnce({ data: { ...version, id: 'v2', version: 2 } })
    await createAgent('w', { name: agent.name })
    expect(post.mock.calls[0][1]).toMatchObject({ allow_network: false, max_steps: 8 })
    const config = readAgentConfig(JSON.stringify({
      id: 'a', network_policy_set: true, max_steps: 2, tool_ids: ['order'], tool_version_ids: ['order-v1'],
      skill_version_ids: ['skill-v3'], kb_ids: ['refunds'], model_profile_version_id: 'model-v1',
    }))
    await createAgentVersion('w', 'a', config!)
    expect(post.mock.calls[1][0]).toBe('/agents/a/versions')
    expect(post.mock.calls[1][1]).toMatchObject({
      allow_network: false, max_steps: 2, tool_ids: ['order'], kb_ids: ['refunds'],
      skill_version_ids: ['skill-v3'], model_profile_version_id: 'model-v1',
    })
    expect(post.mock.calls[1][1]).not.toHaveProperty('tool_version_ids')
    expect(post.mock.calls[1][1]).not.toHaveProperty('network_policy_set')
    expect(post.mock.calls[1][2]?.headers).toEqual({ 'X-Workspace-ID': 'w' })
  })

  it('reads dependencies from each published skill version, ignoring drafts', async () => {
    const get = vi.spyOn(api, 'get')
      .mockResolvedValueOnce({ data: [{ id: 's', name: 'refund' }] })
      .mockResolvedValueOnce({ data: [
        { status: 'draft', version: 3, id: 'draft' },
        { status: 'published', version: 2, id: 'online',
          frontmatter_json: '{"allowed_tools":["get_order"],"allowed_kbs":["kb1"],"requires_network":true}' },
        { status: 'published', version: 1, id: 'local', frontmatter_json: '{"allowed_tools":null}' },
      ] })
    const signal = new AbortController().signal
    const items = await listPublishedSkillOptions('w', signal)
    expect(items).toMatchObject([
      { value: 'online', requiresNetwork: true, tools: ['get_order'], kbs: ['kb1'] },
      { value: 'local', requiresNetwork: false, tools: [], kbs: [] },
    ])
    expect(get).toHaveBeenCalledWith('/skills/s/versions', { headers: { 'X-Workspace-ID': 'w' }, signal })
  })
})
