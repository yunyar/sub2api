import { apiClient } from './client'
import type { PaginatedResponse } from '@/types'

export interface RiskRequest {
  request_id: string
  created_at: string
  model: string
  api_key_name: string
  group_name: string
  endpoint: string
  action: string
  kind: 'blocked' | 'observed' | 'upstream_refused'
  rule: string
  score: number
  features: string[]
  reason: string
  device_id?: string
  excerpt: string
}

export interface RiskRequestQuery {
  page?: number
  page_size?: number
  q?: string
  since?: string
  until?: string
}

export async function listRiskRequests(params: RiskRequestQuery): Promise<PaginatedResponse<RiskRequest>> {
  const clean: Record<string, string | number> = {}
  for (const [k, v] of Object.entries(params)) {
    if (v !== '' && v !== undefined && v !== null) clean[k] = v as string | number
  }
  const { data } = await apiClient.get<PaginatedResponse<RiskRequest>>('/user/risk-requests', { params: clean })
  return data
}

const csvCell = (v: unknown) => `"${String(v ?? '').replace(/"/g, '""')}"`

export function riskRequestsToCSV(items: RiskRequest[]): string {
  const header = ['time', 'request_id', 'kind', 'score', 'reason', 'model', 'api_key', 'group', 'device_id', 'excerpt']
  const rows = items.map((it) => [it.created_at, it.request_id, it.kind, it.score, it.reason, it.model, it.api_key_name, it.group_name, it.device_id || '', it.excerpt].map(csvCell).join(','))
  return '﻿' + [header.join(','), ...rows].join('\n')
}

/** 拉取筛选条件下最多 5000 条，用于导出 CSV。 */
export async function fetchAllRiskRequests(params: RiskRequestQuery, max = 5000): Promise<RiskRequest[]> {
  const out: RiskRequest[] = []
  for (let page = 1; out.length < max; page++) {
    const res = await listRiskRequests({ ...params, page, page_size: 500 })
    out.push(...(res.items || []))
    if (!res.items?.length || page >= (res.pages || 1)) break
  }
  return out.slice(0, max)
}

export default { listRiskRequests, fetchAllRiskRequests, riskRequestsToCSV }
