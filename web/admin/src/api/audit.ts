import { api } from './client'
import type { AuditLog, Approval } from './types'

export interface AuditFilter {
  conversation_id?: string
  actor?: string
  limit?: number
}

export async function listAuditLogs(filter: AuditFilter): Promise<AuditLog[]> {
  const { data } = await api.get<AuditLog[]>('/audit/logs', { params: filter })
  return data ?? []
}

export async function listInjectionLogs(): Promise<AuditLog[]> {
  const { data } = await api.get<AuditLog[]>('/guard/injection-logs')
  return data ?? []
}

export async function exportAudit(conversationId: string) {
  const response = await api.post<Blob>('/audit/exports?download=1',
    { conversation_id: conversationId, format: 'csv' }, { responseType: 'blob' })
  return { file: response.data, count: Number(response.headers['x-audit-count']) }
}

// ---- 审批队列 ----
export async function listApprovals(): Promise<Approval[]> {
  const { data } = await api.get<Approval[]>('/approvals')
  return data ?? []
}

export async function approveApproval(id: string): Promise<void> {
  await api.post(`/approvals/${id}/approve`)
}

export async function rejectApproval(id: string): Promise<void> {
  await api.post(`/approvals/${id}/reject`)
}
