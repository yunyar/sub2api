export interface AutoPauseProbeForm {
  enabled: boolean
  threshold: number
  intervalSeconds: number
  model: string
}

export const AUTO_PAUSE_PROBE_KEYS = [
  'auto_pause_probe_enabled',
  'auto_pause_probe_threshold',
  'auto_pause_probe_interval_seconds',
  'auto_pause_probe_model'
] as const

export function defaultAutoPauseProbeForm(): AutoPauseProbeForm {
  return { enabled: false, threshold: 3, intervalSeconds: 60, model: '' }
}

function toInt(value: unknown, fallback: number): number {
  const n = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(n) && n > 0 ? Math.trunc(n) : fallback
}

export function loadAutoPauseProbeForm(credentials?: Record<string, unknown>): AutoPauseProbeForm {
  const d = defaultAutoPauseProbeForm()
  if (!credentials) return d
  return {
    enabled: credentials.auto_pause_probe_enabled === true,
    threshold: toInt(credentials.auto_pause_probe_threshold, d.threshold),
    intervalSeconds: toInt(credentials.auto_pause_probe_interval_seconds, d.intervalSeconds),
    model: typeof credentials.auto_pause_probe_model === 'string' ? credentials.auto_pause_probe_model : ''
  }
}

/** Writes the auto pause / probe settings into credentials. Returns false when invalid. */
export function applyAutoPauseProbeForm(credentials: Record<string, unknown>, form: AutoPauseProbeForm): boolean {
  if (!form.enabled) {
    for (const key of AUTO_PAUSE_PROBE_KEYS) delete credentials[key]
    return true
  }
  const threshold = Math.trunc(Number(form.threshold))
  const interval = Math.trunc(Number(form.intervalSeconds))
  if (!Number.isFinite(threshold) || threshold < 1 || threshold > 1000) return false
  if (!Number.isFinite(interval) || interval < 10 || interval > 86400) return false
  credentials.auto_pause_probe_enabled = true
  credentials.auto_pause_probe_threshold = threshold
  credentials.auto_pause_probe_interval_seconds = interval
  const model = form.model.trim()
  if (model) credentials.auto_pause_probe_model = model
  else delete credentials.auto_pause_probe_model
  return true
}
