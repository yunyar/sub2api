import { apiClient } from '../client'
import type { PaginatedResponse } from '@/types'

export interface UpstreamBillingAnomaly {
  id: number
  created_at: string
  account_id: number
  account_name?: string
  user_id?: number
  api_key_id?: number
  group_id?: number
  request_id: string
  upstream_request_id: string
  model: string
  kind: string
  detail: string
  timing?: {
    version: number
    start?: string
    first?: string
    last?: string
    observed: string
    first_wait_ms?: number
    max_gap_ms: number
    first_limit_ms: number
    gap_limit_ms: number
    peer_close_on_write: boolean
  }
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  estimated_upstream_cost?: number
  site_actual_cost?: number
  delivered_output_tokens?: number
  usage_log_id?: number
  rate_multiplier?: number
  input_cost?: number
  cache_creation_cost?: number
  cache_read_cost?: number
  output_cost?: number
  waived_downstream_cost: number
  status: string
  note: string
  resolved_at?: string
}

export interface UpstreamBillingAnomalySummary {
  account_id: number
  account_name: string
  requests: number
  estimated_upstream_cost: number
  waived_downstream_cost: number
}

export interface UpstreamBillingReconciliation {
  account_id: number
  account_name?: string
  usage_date: string
  upstream_requests: number
  upstream_cost: number
  upstream_actual_cost: number
  upstream_balance?: number
  local_requests: number
  local_cost: number
  local_waived_requests: number
  local_waived_cost: number
  site_actual_cost?: number
  site_waived_cost?: number
  anomaly_requests: number
  expected_rate?: number
  observed_rate?: number
  cost_diff: number
  request_diff: number
  overcharge_estimate: number
  /** 同一「上游地址 + key」下合并对账的本地账号 */
  member_account_ids?: number[]
  /** 我方已发往上游、没拿到用量就结束的请求数 */
  cut_requests?: number
  /** 以下为上游计费口径（上游标准成本 × 上游当天实际倍率） */
  upstream_rate?: number
  should_pay?: number
  waived_upstream_cost?: number
  status: string
  message: string
  checked_at: string
}

export interface AutoPauseProbeStatus {
  account_id: number
  kind: string
  paused_at: string
  next_probe_at: string
  probe_attempts: number
}

export interface AnomalyQuery {
  request_id?: string
  scan_by_id?: boolean
  before_id?: number
  account_id?: number
  user_id?: string
  kind?: string
  status?: string
  start_date?: string
  end_date?: string
  page?: number
  page_size?: number
}

export interface ClientDisconnectBillingPolicy {
  waive_before_content: boolean
  use_legacy_rules?: boolean
  waive_unverified_output: boolean
  waive_verified_output: boolean
}

export async function getClientDisconnectPolicy(): Promise<ClientDisconnectBillingPolicy> {
  const { data } = await apiClient.get<ClientDisconnectBillingPolicy>('/admin/upstream-billing/client-disconnect-policy')
  return data
}

export async function setClientDisconnectPolicy(policy: ClientDisconnectBillingPolicy): Promise<ClientDisconnectBillingPolicy> {
  const { data } = await apiClient.put<ClientDisconnectBillingPolicy>('/admin/upstream-billing/client-disconnect-policy', policy)
  return data
}

export async function listAnomalies(params: AnomalyQuery): Promise<PaginatedResponse<UpstreamBillingAnomaly>> {
  const { data } = await apiClient.get<PaginatedResponse<UpstreamBillingAnomaly>>('/admin/upstream-billing/anomalies', { params })
  return data
}

export async function summarizeAnomalies(params: AnomalyQuery): Promise<UpstreamBillingAnomalySummary[]> {
  const { data } = await apiClient.get<UpstreamBillingAnomalySummary[]>('/admin/upstream-billing/anomalies/summary', { params })
  return data || []
}

export async function updateAnomalyStatus(ids: number[], status: string, note = ''): Promise<{ updated: number }> {
  const { data } = await apiClient.post<{ updated: number }>('/admin/upstream-billing/anomalies/status', { ids, status, note })
  return data
}

/** 本站请求逐条累计：每条请求的上游扣额（标准成本 × 上游倍率）与用户扣款的对比，按上游、按天。 */
export interface SiteRequestReconciliation {
  account_id: number
  member_account_ids: number[]
  account_name: string
  usage_date: string
  rate: number
  rate_source: 'upstream_probe' | 'account_multiplier' | string
  requests: number
  user_charged: number
  upstream_charged: number
  margin: number
  loss_requests: number
  loss_amount: number
  waived_requests: number
  waived_user_amount: number
  cut_requests: number
  /** 上游整个 key 当天的账单，仅供参考：共用该 key 的其他站点也包含在内 */
  key_bill_actual?: number
  key_bill_requests?: number
}

export async function listSiteRequests(params: { start_date: string; end_date: string }): Promise<SiteRequestReconciliation[]> {
  const { data } = await apiClient.get<SiteRequestReconciliation[]>('/admin/upstream-billing/site-requests', { params })
  return data || []
}

export async function listReconciliations(params: { account_id?: number; start_date?: string; end_date?: string; only_issue?: boolean }): Promise<UpstreamBillingReconciliation[]> {
  const { data } = await apiClient.get<UpstreamBillingReconciliation[]>('/admin/upstream-billing/reconciliations', { params })
  return data || []
}

export async function runReconcile(accountId?: number, days = 7): Promise<{ accounts: number }> {
  const { data } = await apiClient.post<{ accounts: number }>('/admin/upstream-billing/reconcile', { account_id: accountId || 0, days })
  return data
}

export async function listAutoPause(): Promise<AutoPauseProbeStatus[]> {
  const { data } = await apiClient.get<AutoPauseProbeStatus[]>('/admin/upstream-billing/auto-pause')
  return data || []
}

export const upstreamBillingAPI = {
  getClientDisconnectPolicy,
  setClientDisconnectPolicy,
  listAnomalies,
  summarizeAnomalies,
  updateAnomalyStatus,
  listReconciliations,
  listSiteRequests,
  runReconcile,
  listAutoPause
}
export default upstreamBillingAPI
