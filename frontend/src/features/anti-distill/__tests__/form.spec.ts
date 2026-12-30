import { describe, expect, it } from 'vitest'
import type { AntiDistillConfig } from '@/api/admin/antiDistill'
import { AntiDistillFormError, buildAntiDistillPreview, fromAntiDistillForm, toAntiDistillForm } from '../form'

const t = (key: string, params?: Record<string, unknown>) => (params ? `${key}${JSON.stringify(params)}` : key)

const config: AntiDistillConfig = {
  enabled: true,
  mode: 'enforce',
  group_ids: [],
  block_invalid_params: true,
  prompt_rules_enabled: true,
  custom_patterns: ['foo', 'bar'],
  fingerprint_enabled: true,
  fingerprint_ttl_days: 30,
  refusal_similarity_enabled: true,
  safeguard_learning_enabled: true,
  points_safeguard: 2,
  frontier_learning_enabled: true,
  frontier_penalty_enabled: true,
  points_frontier: 3,
  breaker_enabled: true,
  breaker_threshold: 2,
  breaker_hours: 24,
  block_message: 'blocked',
  risk_enabled: true,
  risk_observe_score: 60,
  risk_block_score: 0,
  risk_window_minutes: 60,
  risk_template_min: 20,
  risk_duplicate_min: 3,
  risk_model_fanout_min: 4,
  risk_weights: { template_reuse: 35, duplicate: 25, single_turn: 15, no_tools: 10, exam_style: 15, long_output: 10, cache_control: -15, multi_turn: -20, agent_client: -30, forged_identity: 25, version_mismatch: 15, think_harvest: 15, contest_harvest: 20, model_fanout: 20 },
  points_risk: 2,
  jev_enabled: false,
  jev_min_score: 45,
  jev_max_score: 85,
  jev_adjust: 20,
  jev_daily_limit: 2000,
  jev_per_template_limit: 3,
  jev_sample_percent: 100,
  device_penalty_enabled: true,
  device_cooldown_strikes: 2,
  device_cooldown_window_minutes: 60,
  device_cooldown_minutes: 30,
  device_cooldown_on_refusal: true,
  jev_flag_penalty: false,
  jev_penalty_review: true,
  jev_penalty_min_prob: 50,
  points_param: 1,
  points_prompt: 2,
  points_fingerprint: 2,
  points_upstream_refusal: 3,
  points_window_hours: 24,
  penalties_enabled: true,
  email_enabled: true,
  warn_points: 3,
  email_max_per_hour: 1,
  email_on_suspend: true,
  email_on_charge: true,
  suspend_enabled: true,
  suspend_points: 8,
  suspend_minutes: [10, 30, 60],
  suspend_history_days: 7,
  suspend_stack: false,
  reset_points_after_suspend: false,
  charge_enabled: false,
  charge_points: 15,
  charge_after_suspensions: 3,
  charge_mode: 'fixed',
  charge_amount: 50,
  charge_ladder: [50, 100, 200],
  charge_history_days: 30,
  charge_cooldown_hours: 24,
  charge_suspend_hours: 24,
  reset_points_after_charge: true,
  exempt_admins: true,
  exempt_user_ids: [1, 2],
}

describe('anti-distill form', () => {
  it('round-trips config through the form', () => {
    const form = toAntiDistillForm(config)
    expect(form.suspend_minutes).toBe('10,30,60')
    expect(form.custom_patterns).toBe('foo\nbar')
    expect(fromAntiDistillForm(form)).toEqual(config)
  })

  it('accepts Chinese commas and spaces in lists', () => {
    const form = { ...toAntiDistillForm(config), suspend_minutes: '5， 15 45', charge_ladder: '20.5,40' }
    const out = fromAntiDistillForm(form)
    expect(out.suspend_minutes).toEqual([5, 15, 45])
    expect(out.charge_ladder).toEqual([20.5, 40])
  })

  it('rejects invalid list values with the field name', () => {
    const form = { ...toAntiDistillForm(config), suspend_minutes: '10,abc' }
    expect(() => fromAntiDistillForm(form)).toThrow(AntiDistillFormError)
    try {
      fromAntiDistillForm({ ...toAntiDistillForm(config), group_ids: '1.5' })
    } catch (err) {
      expect((err as AntiDistillFormError).field).toBe('group_ids')
    }
  })

  it('previews the configured penalty plan', () => {
    const lines = buildAntiDistillPreview(config, t)
    expect(lines[0]).toContain('preview.window')
    expect(lines[1]).toContain('"max":1')
    expect(lines[2]).toContain('10 → 30 → 60')
    expect(lines[3]).toBe('admin.antiDistill.preview.chargeOff')

    const ladder = buildAntiDistillPreview({ ...config, charge_enabled: true, charge_mode: 'ladder', charge_suspend_hours: 0 }, t)
    expect(ladder[3]).toContain('50.00 → 100.00 → 200.00')
    expect(ladder[3]).toContain('"suspend":""')
    expect(buildAntiDistillPreview({ ...config, penalties_enabled: false }, t)).toEqual(['admin.antiDistill.preview.penaltiesOff'])
  })
})
