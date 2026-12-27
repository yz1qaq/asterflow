import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from './client'
import { publishSkill, subscribeSkill } from './skills'

afterEach(() => vi.restoreAllMocks())

describe('skill publication', () => {
  it('scopes the request to the workspace and publishes the selected version by ID', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValueOnce({ data: { status: 'published' } })
    await publishSkill('space-a', 'skill/id', 'selected-version')
    expect(post).toHaveBeenCalledWith('/skills/skill%2Fid/publish', { version_id: 'selected-version' },
      { headers: { 'X-Workspace-ID': 'space-a' } })
  })

  it('does not report success for an unexpected status', async () => {
    vi.spyOn(api, 'post').mockResolvedValueOnce({ data: { status: 'draft' } })
    await expect(publishSkill('space-a', 'skill', 'version')).rejects.toThrow('发布响应无效')
  })
})

describe('skill subscription', () => {
  it('sends the skill version and Agent separately and returns the resulting Agent version', async () => {
    const version = { id: 'agent-v3', agent_id: 'agent-a', version: 3 }
    const post = vi.spyOn(api, 'post').mockResolvedValueOnce({ data: { status: 'subscribed', agent_version: version } })
    await expect(subscribeSkill('space-a', 'skill/id', 'skill-v1', 'agent-a')).resolves.toEqual(version)
    expect(post).toHaveBeenCalledWith('/skills/skill%2Fid/subscribe', { version_id: 'skill-v1', agent_id: 'agent-a' },
      { headers: { 'X-Workspace-ID': 'space-a' } })
  })

  it('rejects a success response for a different Agent', async () => {
    vi.spyOn(api, 'post').mockResolvedValueOnce({
      data: { status: 'subscribed', agent_version: { id: 'other-v3', agent_id: 'agent-b', version: 3 } },
    })
    await expect(subscribeSkill('space-a', 'skill', 'skill-v1', 'agent-a')).rejects.toThrow('订阅响应无效')
  })
})
