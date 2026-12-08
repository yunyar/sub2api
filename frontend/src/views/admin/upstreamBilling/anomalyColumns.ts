import type { UpstreamBillingAnomaly } from '@/api/admin/upstreamBilling'
import { siteSum } from './model'

export const anomalyColumns = {
  status: 'adminUpstreamBilling.anomalies.status',
  time: 'adminUpstreamBilling.anomalies.time',
  account: 'adminUpstreamBilling.anomalies.account',
  userId: 'adminUpstreamBilling.anomalies.userId',
  model: 'usage.model',
  reason: 'adminUpstreamBilling.anomalies.what',
  upstreamCost: 'adminUpstreamBilling.anomalies.upstreamCost',
  gross: 'adminUpstreamBilling.site.gross',
  waived: 'adminUpstreamBilling.site.waived',
  charged: 'adminUpstreamBilling.site.charged',
  input: 'adminUpstreamBilling.site.input',
  output: 'adminUpstreamBilling.site.output',
  delivered: 'adminUpstreamBilling.proof.delivered',
  cacheRead: 'adminUpstreamBilling.site.cacheRead',
  cacheWrite: 'adminUpstreamBilling.site.cacheWrite',
  requestId: 'adminUpstreamBilling.anomalies.requestId',
  upstreamRequestId: 'adminUpstreamBilling.anomalies.upstreamRequestId',
  detail: 'adminUpstreamBilling.site.detail',
  note: 'adminUpstreamBilling.handling.note'
} as const

export type AnomalyColumn = keyof typeof anomalyColumns
export const allAnomalyColumns = Object.keys(anomalyColumns) as AnomalyColumn[]
export const defaultColumns: AnomalyColumn[] = ['status', 'time', 'account', 'model', 'reason', 'upstreamCost', 'requestId']
export const moneyColumns: AnomalyColumn[] = ['upstreamCost', 'gross', 'waived', 'charged']
export function visibleAnomalyColumns(saved: unknown): AnomalyColumn[] {
  const valid = allAnomalyColumns.filter(key => Array.isArray(saved) && saved.includes(key))
  return valid.length ? valid : [...defaultColumns]
}

/**
 * upstreamRate: 该请求所属上游的倍率；estimated_upstream_cost 是标准成本，
 * 乘上游倍率后与「上游多扣」同口径。
 */
export function anomalyValue(a: UpstreamBillingAnomaly, key: AnomalyColumn, upstreamRate?: number | null): number | string | null | undefined {
  switch (key) {
    case 'upstreamCost':
      return a.estimated_upstream_cost == null ? null : a.estimated_upstream_cost * (upstreamRate ?? 1)
    case 'status': return a.status
    case 'time': return a.created_at
    case 'account': return a.account_name || `#${a.account_id}`
    case 'userId': return a.user_id
    case 'model': return a.model
    case 'reason': return a.kind
    case 'gross': return siteSum([a.site_actual_cost, a.waived_downstream_cost])
    case 'waived': return a.kind === 'upstream_error_event' ? null : a.waived_downstream_cost
    case 'charged': return a.site_actual_cost
    case 'input': return a.input_tokens
    case 'output': return a.output_tokens
    case 'delivered': return a.delivered_output_tokens
    case 'cacheRead': return a.cache_read_tokens
    case 'cacheWrite': return a.cache_creation_tokens
    case 'requestId': return a.request_id
    case 'upstreamRequestId': return a.upstream_request_id
    case 'detail': return a.detail
    case 'note': return a.note
  }
}
