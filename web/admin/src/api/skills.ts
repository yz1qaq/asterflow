import { api } from './client'

export interface Skill {
  id: string
  workspace_id: string
  name: string
  category: string
  created_at: string
}

export interface SkillVersion {
  id: string
  skill_id: string
  version: number
  frontmatter_json: string
  body_md: string
  status: string
  created_by: string
  created_at: string
}

export async function listSkillVersions(workspaceID: string, skillID: string, signal: AbortSignal) {
  const { data } = await api.get<SkillVersion[]>(`/skills/${encodeURIComponent(skillID)}/versions`, {
    headers: { 'X-Workspace-ID': workspaceID }, signal,
  })
  return data
}

export interface CreateSkillInput {
  category: string
  skill_md: string
}

export async function listSkills(workspaceID: string, signal: AbortSignal) {
  const { data } = await api.get<Skill[]>('/skills', { headers: { 'X-Workspace-ID': workspaceID }, signal })
  return data
}

export async function listPublishedSkillOptions(workspaceID: string, signal: AbortSignal) {
  const skills = await listSkills(workspaceID, signal)
  const groups = await Promise.all(skills.map(async skill => {
    const versions = await listSkillVersions(workspaceID, skill.id, signal)
    return versions.filter(version => version.status === 'published').map(version => {
      // Agent 绑定具体版本；权限声明也必须来自该版本。
      const meta: { requires_network?: boolean; allowed_tools?: string[] | null; allowed_kbs?: string[] | null } =
        JSON.parse(version.frontmatter_json)
      const requiresNetwork = meta.requires_network === true
      return {
        value: version.id,
        label: `${skill.name} · v${version.version}${requiresNetwork ? ' · 需联网' : ''}`,
        requiresNetwork,
        tools: meta.allowed_tools ?? [],
        kbs: meta.allowed_kbs ?? [],
      }
    })
  }))
  return groups.flat()
}

export async function createSkill(workspaceID: string, input: CreateSkillInput) {
  const { data } = await api.post<{ skill: Skill; version: SkillVersion }>(
    '/skills', input, { headers: { 'X-Workspace-ID': workspaceID } },
  )
  return data
}

export async function createSkillVersion(workspaceID: string, skillID: string, skillMD: string) {
  const { data } = await api.post<SkillVersion>(
    `/skills/${encodeURIComponent(skillID)}/versions`, { skill_md: skillMD },
    { headers: { 'X-Workspace-ID': workspaceID } },
  )
  return data
}

export async function publishSkill(workspaceID: string, skillID: string, versionID: string) {
  // 技能 ID 定位资源，版本 UUID 指定本次发布的草稿。
  const { data } = await api.post<{ status: string }>(
    `/skills/${encodeURIComponent(skillID)}/publish`, { version_id: versionID },
    { headers: { 'X-Workspace-ID': workspaceID } },
  )
  if (data?.status !== 'published') throw new Error('发布响应无效')
}

export async function subscribeSkill(
  workspaceID: string, skillID: string, versionID: string, agentID: string,
) {
  // 请求指定技能版本，响应携带绑定技能后的 Agent 版本。
  const { data } = await api.post<{
    status: string
    agent_version: { id: string; agent_id: string; version: number }
  }>(
    `/skills/${encodeURIComponent(skillID)}/subscribe`,
    { version_id: versionID, agent_id: agentID },
    { headers: { 'X-Workspace-ID': workspaceID } },
  )
  const version = data?.agent_version
  if (data?.status !== 'subscribed' || !version?.id || version.agent_id !== agentID
    || !Number.isSafeInteger(version.version) || version.version < 1) {
    throw new Error('订阅响应无效')
  }
  return version
}
