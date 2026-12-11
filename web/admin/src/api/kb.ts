import { api } from './client'

export interface KnowledgeBase {
  id: string
  workspace_id: string
  name: string
  embedding_model: string
  status: string
  created_at: string
}

export interface CreateKBInput {
  name: string
  embedding_model?: string
}

export async function listKBs(workspaceID: string, signal: AbortSignal) {
  const { data } = await api.get<KnowledgeBase[]>('/kbs', { headers: { 'X-Workspace-ID': workspaceID }, signal })
  return data
}

export async function createKB(workspaceID: string, input: CreateKBInput) {
  const { data } = await api.post<KnowledgeBase>('/kbs', input, { headers: { 'X-Workspace-ID': workspaceID } })
  return data
}

export interface KBConnector {
  id: string
  kb_id: string
  connector_kind: string
  config_json: string
  last_sync_at?: string
}

export async function listConnectors(workspaceID: string, kbID: string, signal: AbortSignal) {
  const { data } = await api.get<KBConnector[]>(`/kbs/${encodeURIComponent(kbID)}/connectors`, {
    headers: { 'X-Workspace-ID': workspaceID }, signal,
  })
  return data
}

export interface KBDocument {
  id: string
  kb_id: string
  source_uri: string
  source_type: string
  classification: string
  status: string
  ingested_at?: string
}

export async function listDocuments(workspaceID: string, kbID: string, signal: AbortSignal) {
  const { data } = await api.get<KBDocument[]>(`/kbs/${encodeURIComponent(kbID)}/documents`, {
    headers: { 'X-Workspace-ID': workspaceID }, signal,
  })
  return data
}

export interface KBIngestJob {
  id: string
  kb_id: string
  doc_id: string
  stage: string
  retries: number
  error?: string
  started_at: string
  finished_at?: string
}

export async function listIngestJobs(workspaceID: string, kbID: string, signal: AbortSignal) {
  const { data } = await api.get<KBIngestJob[]>(`/kbs/${encodeURIComponent(kbID)}/jobs`, {
    headers: { 'X-Workspace-ID': workspaceID }, signal,
  })
  return data
}

export interface MarkdownSyncResult {
  listed: number
  ingested: number
  skipped: number
}

export async function syncMarkdownFolder(workspaceID: string, kbID: string, rootPath: string) {
  const { data } = await api.post<MarkdownSyncResult>(
    `/kbs/${encodeURIComponent(kbID)}/connectors/markdown/sync`,
    { root_path: rootPath },
    { headers: { 'X-Workspace-ID': workspaceID } },
  )
  return data
}

export type KBSearchMode = 'bm25' | 'vector' | 'hybrid'

export interface KBPassage {
  doc_id: string
  chunk_id: string
  text: string
  score: number
}

export async function searchKB(workspaceID: string, kbID: string, query: string, mode: KBSearchMode) {
  const { data } = await api.post<KBPassage[]>(
    `/kbs/${encodeURIComponent(kbID)}/search`,
    { query, mode, top_k: 5 },
    { headers: { 'X-Workspace-ID': workspaceID } },
  )
  return data
}
