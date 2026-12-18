/** Anthropic API Key 账号的“客户端要求”：不符合的请求在选号阶段跳过该账号。 */
export interface ClientRestrictionState {
  enabled: boolean
  claudeCodeOnly: boolean
  minVersion: string
  os: string[]
  blockedEntrypoints: string
}

export const CLIENT_RESTRICTION_OS_OPTIONS = ['windows', 'macos', 'linux'] as const

const KEYS = {
  enabled: 'client_restriction_enabled',
  claudeCodeOnly: 'client_restriction_claude_code_only',
  minVersion: 'client_restriction_min_version',
  os: 'client_restriction_os',
  blockedEntrypoints: 'client_restriction_blocked_entrypoints',
} as const

function toList(value: unknown): string[] {
  if (Array.isArray(value)) return value.filter((v): v is string => typeof v === 'string').map((v) => v.trim()).filter(Boolean)
  if (typeof value === 'string') return value.split(/[,，\s]+/).map((v) => v.trim()).filter(Boolean)
  return []
}

export function defaultClientRestriction(): ClientRestrictionState {
  return { enabled: false, claudeCodeOnly: true, minVersion: '', os: [], blockedEntrypoints: '' }
}

export function readClientRestriction(extra: Record<string, unknown> | null | undefined): ClientRestrictionState {
  const e = extra || {}
  if (e[KEYS.enabled] !== true) return defaultClientRestriction()
  return {
    enabled: true,
    claudeCodeOnly: e[KEYS.claudeCodeOnly] === true,
    minVersion: typeof e[KEYS.minVersion] === 'string' ? (e[KEYS.minVersion] as string) : '',
    os: toList(e[KEYS.os]).map((v) => v.toLowerCase()),
    blockedEntrypoints: toList(e[KEYS.blockedEntrypoints]).join(', '),
  }
}

export function isValidClientVersion(v: string): boolean {
  return v.trim() === '' || /^\d+\.\d+\.\d+$/.test(v.trim())
}

/** 把状态写回 extra；关闭时清除全部相关字段。 */
export function applyClientRestriction(extra: Record<string, unknown>, state: ClientRestrictionState): Record<string, unknown> {
  const out = { ...extra }
  for (const key of Object.values(KEYS)) delete out[key]
  if (!state.enabled) return out
  out[KEYS.enabled] = true
  if (state.claudeCodeOnly) out[KEYS.claudeCodeOnly] = true
  const version = state.minVersion.trim()
  if (version) out[KEYS.minVersion] = version
  if (state.os.length > 0) out[KEYS.os] = [...state.os]
  const blocked = toList(state.blockedEntrypoints).map((v) => v.toLowerCase())
  if (blocked.length > 0) out[KEYS.blockedEntrypoints] = blocked
  return out
}
