import type { AntiDistillConfig } from '@/api/admin/antiDistill'

type Translate = (key: string, params?: Record<string, unknown>) => string

/** 表单中列表类字段以逗号/换行分隔的文本编辑，其余字段与配置一致。 */
export interface AntiDistillForm extends Omit<AntiDistillConfig, 'group_ids' | 'exempt_user_ids' | 'suspend_minutes' | 'charge_ladder' | 'custom_patterns'> {
  group_ids: string
  exempt_user_ids: string
  suspend_minutes: string
  charge_ladder: string
  custom_patterns: string
}

export type AntiDistillListField = 'group_ids' | 'exempt_user_ids' | 'suspend_minutes' | 'charge_ladder'

export class AntiDistillFormError extends Error {
  constructor(public field: AntiDistillListField) {
    super(`invalid ${field}`)
  }
}

export function toAntiDistillForm(config: AntiDistillConfig): AntiDistillForm {
  return {
    ...config,
    risk_weights: { ...config.risk_weights },
    group_ids: (config.group_ids || []).join(','),
    exempt_user_ids: (config.exempt_user_ids || []).join(','),
    suspend_minutes: (config.suspend_minutes || []).join(','),
    charge_ladder: (config.charge_ladder || []).join(','),
    custom_patterns: (config.custom_patterns || []).join('\n'),
  }
}

export function parseNumberList(text: string, field: AntiDistillListField, integer: boolean): number[] {
  const parts = (text || '')
    .split(/[,，\s]+/)
    .map((p) => p.trim())
    .filter(Boolean)
  return parts.map((p) => {
    const n = Number(p)
    if (!Number.isFinite(n) || n < 0 || (integer && !Number.isInteger(n))) {
      throw new AntiDistillFormError(field)
    }
    return n
  })
}

export function fromAntiDistillForm(form: AntiDistillForm): AntiDistillConfig {
  const num = (v: unknown) => {
    const n = Number(v)
    return Number.isFinite(n) ? n : 0
  }
  return {
    ...form,
    fingerprint_ttl_days: num(form.fingerprint_ttl_days),
    points_param: num(form.points_param),
    points_risk: num(form.points_risk),
    jev_min_score: num(form.jev_min_score),
    jev_max_score: num(form.jev_max_score),
    jev_adjust: num(form.jev_adjust),
    jev_daily_limit: num(form.jev_daily_limit),
    jev_per_template_limit: num(form.jev_per_template_limit),
    jev_sample_percent: num(form.jev_sample_percent),
    jev_penalty_min_prob: num(form.jev_penalty_min_prob),
    risk_observe_score: num(form.risk_observe_score),
    risk_block_score: num(form.risk_block_score),
    risk_window_minutes: num(form.risk_window_minutes),
    risk_template_min: num(form.risk_template_min),
    risk_duplicate_min: num(form.risk_duplicate_min),
    risk_model_fanout_min: num(form.risk_model_fanout_min),
    device_cooldown_strikes: num(form.device_cooldown_strikes),
    device_cooldown_window_minutes: num(form.device_cooldown_window_minutes),
    device_cooldown_minutes: num(form.device_cooldown_minutes),
    risk_weights: Object.fromEntries(Object.entries(form.risk_weights || {}).map(([k, v]) => [k, num(v)])) as unknown as AntiDistillConfig['risk_weights'],
    points_prompt: num(form.points_prompt),
    points_fingerprint: num(form.points_fingerprint),
    points_upstream_refusal: num(form.points_upstream_refusal),
    points_safeguard: num(form.points_safeguard),
    points_frontier: num(form.points_frontier),
    breaker_threshold: num(form.breaker_threshold),
    breaker_hours: num(form.breaker_hours),
    points_window_hours: num(form.points_window_hours),
    warn_points: num(form.warn_points),
    email_max_per_hour: num(form.email_max_per_hour),
    suspend_points: num(form.suspend_points),
    suspend_history_days: num(form.suspend_history_days),
    charge_points: num(form.charge_points),
    charge_after_suspensions: num(form.charge_after_suspensions),
    charge_amount: num(form.charge_amount),
    charge_history_days: num(form.charge_history_days),
    charge_cooldown_hours: num(form.charge_cooldown_hours),
    charge_suspend_hours: num(form.charge_suspend_hours),
    group_ids: parseNumberList(form.group_ids, 'group_ids', true),
    exempt_user_ids: parseNumberList(form.exempt_user_ids, 'exempt_user_ids', true),
    suspend_minutes: parseNumberList(form.suspend_minutes, 'suspend_minutes', true),
    charge_ladder: parseNumberList(form.charge_ladder, 'charge_ladder', false),
    custom_patterns: (form.custom_patterns || '')
      .split('\n')
      .map((p) => p.trim())
      .filter(Boolean),
  }
}

function money(v: number): string {
  return Number(v || 0).toFixed(2)
}

/** 用一句一行的方式说明当前处置方案，帮助管理员确认阈值是否符合预期。 */
export function buildAntiDistillPreview(config: AntiDistillConfig, t: Translate): string[] {
  if (!config.penalties_enabled) return [t('admin.antiDistill.preview.penaltiesOff')]
  const lines = [t('admin.antiDistill.preview.window', { hours: config.points_window_hours })]
  lines.push(
    config.email_enabled
      ? t('admin.antiDistill.preview.email', { points: config.warn_points, max: config.email_max_per_hour })
      : t('admin.antiDistill.preview.emailOff')
  )
  lines.push(
    config.suspend_enabled
      ? t('admin.antiDistill.preview.suspend', {
          points: config.suspend_points,
          ladder: (config.suspend_minutes || []).join(' → '),
          days: config.suspend_history_days,
        })
      : t('admin.antiDistill.preview.suspendOff')
  )
  if (config.charge_enabled) {
    const amount =
      config.charge_mode === 'ladder'
        ? t('admin.antiDistill.preview.ladder', { amounts: (config.charge_ladder || []).map(money).join(' → ') })
        : money(config.charge_amount)
    lines.push(
      t('admin.antiDistill.preview.charge', {
        points: config.charge_points,
        after:
          config.charge_after_suspensions > 0
            ? t('admin.antiDistill.preview.chargeAfter', { days: config.suspend_history_days, count: config.charge_after_suspensions })
            : '',
        amount,
        cooldown: config.charge_cooldown_hours,
        suspend: config.charge_suspend_hours > 0 ? t('admin.antiDistill.preview.chargeSuspend', { hours: config.charge_suspend_hours }) : '',
      })
    )
  } else {
    lines.push(t('admin.antiDistill.preview.chargeOff'))
  }
  return lines
}
