import { apiClient } from '../client'

export type AntiDistillMode = 'enforce' | 'observe'
export type AntiDistillChargeMode = 'fixed' | 'ladder'

export interface AntiDistillRiskWeights {
  template_reuse: number
  duplicate: number
  single_turn: number
  no_tools: number
  exam_style: number
  long_output: number
  cache_control: number
  multi_turn: number
  agent_client: number
  forged_identity: number
  version_mismatch: number
  think_harvest: number
  contest_harvest: number
  model_fanout: number
}

export interface AntiDistillConfig {
  enabled: boolean
  mode: AntiDistillMode
  group_ids: number[]
  block_invalid_params: boolean
  prompt_rules_enabled: boolean
  custom_patterns: string[]
  fingerprint_enabled: boolean
  fingerprint_ttl_days: number
  /** 上游拒答过的提问，改几个字重发也按近似匹配拦截 */
  refusal_similarity_enabled: boolean
  block_message: string
  risk_enabled: boolean
  risk_observe_score: number
  risk_block_score: number
  risk_window_minutes: number
  risk_template_min: number
  risk_duplicate_min: number
  /** 同一模板/结构在窗口内发往的不同模型数达到该值即命中 model_fanout（0 关闭） */
  risk_model_fanout_min: number
  risk_weights: AntiDistillRiskWeights
  points_risk: number
  jev_enabled: boolean
  jev_min_score: number
  jev_max_score: number
  jev_adjust: number
  jev_daily_limit: number
  jev_per_template_limit: number
  /** 复核区间内请求交给 Jev 的抽查比例（0-100） */
  jev_sample_percent: number
  jev_penalty_review: boolean
  /** Jev 单独判定为蒸馏（规则未命中）时是否计积分，默认只记录 */
  jev_flag_penalty: boolean
  /** 带可信 Claude Code 终端标识的请求按终端累计积分、只暂停该终端 */
  device_penalty_enabled: boolean
  /** 终端冷却：窗口内被拦截的不同提问数达到该值即暂停该终端（0 关闭） */
  device_cooldown_strikes: number
  device_cooldown_window_minutes: number
  device_cooldown_minutes: number
  /** 上游拒答时直接冷却该终端 */
  device_cooldown_on_refusal: boolean
  jev_penalty_min_prob: number
  points_param: number
  points_prompt: number
  points_fingerprint: number
  points_upstream_refusal: number
  /** 上游 Safeguard（cyber/bio 等）拦截的提问也学习指纹、计积分并冷却终端 */
  safeguard_learning_enabled: boolean
  points_safeguard: number
  /** 官方“可能加速前沿 AI 开发”（frontier_llm）拒答：学习指纹并拦截重发 */
  frontier_learning_enabled: boolean
  /** 前沿 AI 开发拒答及其重发是否计积分 */
  frontier_penalty_enabled: boolean
  points_frontier: number
  points_window_hours: number
  /** 同源熔断：同一套模板多次被官方拒答后整套停用 */
  breaker_enabled: boolean
  breaker_threshold: number
  breaker_hours: number
  penalties_enabled: boolean
  email_enabled: boolean
  warn_points: number
  email_max_per_hour: number
  email_on_suspend: boolean
  email_on_charge: boolean
  suspend_enabled: boolean
  suspend_points: number
  suspend_minutes: number[]
  suspend_history_days: number
  suspend_stack: boolean
  reset_points_after_suspend: boolean
  charge_enabled: boolean
  charge_points: number
  charge_after_suspensions: number
  charge_mode: AntiDistillChargeMode
  charge_amount: number
  charge_ladder: number[]
  charge_history_days: number
  charge_cooldown_hours: number
  charge_suspend_hours: number
  reset_points_after_charge: boolean
  exempt_admins: boolean
  exempt_user_ids: number[]
}

export interface AntiDistillSuspension {
  user_id: number
  until: string
  email?: string
  points: number
}

export interface AntiDistillDailyStat {
  date: string
  checked: number
  blocked: number
  jev_reviewed: number
}

export interface AntiDistillStatus {
  config: AntiDistillConfig
  checked: number
  blocked: number
  jev_reviewed?: number
  /** 最近 7 天（今天在前）的累计计数，重启不清零 */
  daily?: AntiDistillDailyStat[]
  suspended: AntiDistillSuspension[]
  store_ready: boolean
  jev_accounts?: number
  jev_keys?: number
  jev_used_24h?: number
}

const basePath = '/admin/anti-distill'

export async function getStatus(): Promise<AntiDistillStatus> {
  const { data } = await apiClient.get<AntiDistillStatus>(`${basePath}/status`)
  return data
}

export async function updateConfig(config: AntiDistillConfig): Promise<AntiDistillConfig> {
  const { data } = await apiClient.put<AntiDistillConfig>(`${basePath}/config`, config)
  return data
}

export async function releaseUser(userID: number): Promise<void> {
  await apiClient.post(`${basePath}/users/${userID}/release`)
}

export async function deleteFingerprint(fingerprint: string): Promise<{ deleted: boolean }> {
  const { data } = await apiClient.delete<{ deleted: boolean }>(`${basePath}/fingerprints`, {
    data: { fingerprint },
  })
  return data
}

export interface AntiDistillTerminalBlock {
  device_id: string
  user_id: number
  note?: string
  created_at?: string
}

export async function listTerminals(): Promise<AntiDistillTerminalBlock[]> {
  const { data } = await apiClient.get<{ items: AntiDistillTerminalBlock[] }>(`${basePath}/terminals`)
  return data.items || []
}

export async function addTerminal(entry: Pick<AntiDistillTerminalBlock, 'device_id' | 'user_id' | 'note'>): Promise<AntiDistillTerminalBlock> {
  const { data } = await apiClient.post<AntiDistillTerminalBlock>(`${basePath}/terminals`, entry)
  return data
}

export async function removeTerminal(deviceID: string, userID: number): Promise<{ removed: boolean }> {
  const { data } = await apiClient.delete<{ removed: boolean }>(`${basePath}/terminals`, {
    data: { device_id: deviceID, user_id: userID },
  })
  return data
}

const antiDistillAPI = { getStatus, updateConfig, releaseUser, deleteFingerprint, listTerminals, addTerminal, removeTerminal }

export default antiDistillAPI
