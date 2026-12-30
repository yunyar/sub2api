import { apiClient } from '../client'

export interface RequestContentConfig {
  enabled: boolean
  quota_gb: number
  /** 被官方拒答的请求单独留存 */
  refused_enabled: boolean
  refused_quota_gb: number
  refused_days: number
}

export interface RequestContentDay {
  date: string
  bytes: number
  files: number
  uncompressed: number
}

export interface RequestContentStatus {
  config: RequestContentConfig
  dir: string
  used_bytes: number
  quota_bytes: number
  days: RequestContentDay[] | null
  written: number
  dropped: number
  queued: number
  refused_used_bytes: number
  refused_quota_bytes: number
  refused_days: RequestContentDay[] | null
  refused_dropped: number
}

export interface RequestContentRecord {
  t: string
  request_id: string
  user_id: number
  user_email?: string
  api_key_id?: number
  api_key_name?: string
  group_id?: number
  group_name?: string
  platform?: string
  endpoint?: string
  model?: string
  protocol?: string
  body_bytes: number
  truncated?: boolean
  body?: string
  excerpt?: string
  refusal_status?: number
  refusal_category?: string
  refusal_message?: string
}

export interface RequestContentQuery {
  date: string
  hour?: number | ''
  request_id?: string
  user_id?: number | ''
  keyword?: string
  limit?: number
  refused?: boolean
}

const basePath = '/admin/request-content'

function cleanQuery(q: RequestContentQuery): Record<string, string | number | boolean> {
  const out: Record<string, string | number | boolean> = {}
  for (const [k, v] of Object.entries(q)) {
    if (v !== '' && v !== undefined && v !== null && v !== false) out[k] = v as string | number | boolean
  }
  return out
}

export async function getStatus(): Promise<RequestContentStatus> {
  const { data } = await apiClient.get<RequestContentStatus>(`${basePath}/status`)
  return data
}

export async function updateConfig(config: RequestContentConfig): Promise<RequestContentConfig> {
  const { data } = await apiClient.put<RequestContentConfig>(`${basePath}/config`, config)
  return data
}

export async function search(q: RequestContentQuery): Promise<RequestContentRecord[]> {
  const { data } = await apiClient.get<{ items: RequestContentRecord[] | null }>(`${basePath}/search`, { params: cleanQuery(q) })
  return data.items || []
}

export async function detail(q: RequestContentQuery): Promise<RequestContentRecord> {
  const { data } = await apiClient.get<RequestContentRecord>(`${basePath}/detail`, { params: cleanQuery(q) })
  return data
}

export default { getStatus, updateConfig, search, detail }
