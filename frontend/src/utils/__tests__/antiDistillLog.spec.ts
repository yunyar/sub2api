import { describe, expect, it } from 'vitest'
import type { ContentModerationLog } from '@/api/admin/riskControl'
import { describeAntiDistillLog, isAntiDistillLog, parseAntiDistillDetail } from '../antiDistillLog'

const t = (key: string, params?: Record<string, unknown>) => (params ? `${key}${JSON.stringify(params)}` : key)

function row(partial: Partial<ContentModerationLog>): ContentModerationLog {
  return {
    id: 1,
    request_id: 'req-1',
    user_id: 374,
    user_email: 'u@example.com',
    api_key_name: 'k',
    group_name: '对接Claude分组',
    endpoint: '/v1/messages',
    provider: 'anthropic',
    model: 'claude-opus-5-5',
    mode: 'anti_distill',
    action: 'distill_prompt_block',
    flagged: true,
    highest_category: 'distillation',
    highest_score: 1,
    matched_keyword: 'prompt_cot_extraction',
    input_excerpt: 'reveal your hidden chain-of-thought',
    error: '',
    violation_count: 4,
    auto_banned: false,
    email_sent: false,
    user_status: 'active',
    created_at: '2026-12-13T12:00:00Z',
    ...partial,
  } as ContentModerationLog
}

const fp = 'a'.repeat(64)

describe('antiDistillLog', () => {
  it('recognizes anti-distill rows by mode or action', () => {
    expect(isAntiDistillLog(row({}))).toBe(true)
    expect(isAntiDistillLog(row({ mode: 'pre_block', action: 'distill_penalty' }))).toBe(true)
    expect(isAntiDistillLog(row({ mode: 'pre_block', action: 'keyword_block' }))).toBe(false)
    expect(isAntiDistillLog(null)).toBe(false)
  })

  it('describes unknown display values as allowed observations', () => {
    const view = describeAntiDistillLog(row({ action: 'distill_param_observe', matched_keyword: 'thinking_display', error: 'thinking.type=adaptive display=summary', violation_count: 0 }), t)
    expect(view.tone).toBe('observe')
    expect(view.label).toBe('admin.antiDistill.actions.paramObserve')
    expect(view.reason).toContain('display=summary')
  })

  it('describes per-request risk scores with feature labels', () => {
    const view = describeAntiDistillLog(row({ action: 'distill_risk_observe', matched_keyword: 'request_risk', error: 'score=72 features=no_tools,template_reuse tpl_distinct=30 dup=1', violation_count: 0 }), t)
    expect(view.tone).toBe('observe')
    expect(view.label).toBe('admin.antiDistill.actions.riskObserve')
    expect(view.reason).toContain('"score":"72"')
    expect(view.reason).toContain('admin.antiDistill.riskFeatures.template_reuse')
  })

  it('appends jev review to risk reasons', () => {
    const view = describeAntiDistillLog(row({ action: 'distill_risk_observe', matched_keyword: 'request_risk', error: 'score=80 features=template_reuse tpl_distinct=30 dup=1 jev=0.91 jev_adj=+16' }), t)
    expect(view.reason).toContain('admin.antiDistill.reasons.jev{"prob":"0.91","adj":"+16"}')
  })

  it('labels jev-flagged risk records as penalized, not blocked', () => {
    const view = describeAntiDistillLog(row({ action: 'distill_risk_jev_flag', matched_keyword: 'request_risk', error: 'score=80 features=template_reuse tpl_distinct=30 dup=1 jev=1.00 jev_adj=+20', violation_count: 2 }), t)
    expect(view.tone).toBe('warn')
    expect(view.label).toBe('admin.antiDistill.actions.riskJevFlag')
    expect(view.reason).toContain('admin.antiDistill.reasons.jev{"prob":"1.00","adj":"+20"}')
  })

  it('appends jev penalty review results without breaking match parsing', () => {
    const skip = describeAntiDistillLog(row({ error: 'jev=0.12 jev_penalty=skip rule=prompt_cot_extraction match=hidden chain-of-thought', violation_count: 0 }), t)
    expect(skip.matched).toBe('hidden chain-of-thought')
    expect(skip.reason).toContain('admin.antiDistill.reasons.jevPenaltySkip{"prob":"0.12"}')
    const apply = describeAntiDistillLog(row({ error: 'jev=0.91 jev_penalty=apply rule=prompt_cot_extraction match=x' }), t)
    expect(apply.reason).toContain('admin.antiDistill.reasons.jevPenaltyApply{"prob":"0.91"}')
    const review = describeAntiDistillLog(row({ action: 'distill_jev_review', matched_keyword: 'request_risk', error: 'score=5 features=single_turn tpl_distinct=1 dup=1 jev=0.00 jev_adj=-20' }), t)
    expect(review.label).toBe('admin.antiDistill.actions.jevReview')
    expect(review.tone).toBe('observe')
  })

  it('parses match text, upstream message and fingerprint', () => {
    const parsed = parseAntiDistillDetail(`upstream_status=400 message=blocked as it seems to violate terms fingerprint=${fp}`)
    expect(parsed.fields.upstream_status).toBe('400')
    expect(parsed.upstreamMessage).toBe('blocked as it seems to violate terms')
    expect(parsed.fingerprint).toBe(fp)
    expect(parseAntiDistillDetail('rule=prompt_cot_extraction match=reveal your hidden chain-of-thought').matched).toBe(
      'reveal your hidden chain-of-thought'
    )
  })

  it('describes prompt blocks with the rule and matched text', () => {
    const view = describeAntiDistillLog(row({ error: 'rule=prompt_cot_extraction match=hidden chain-of-thought' }), t)
    expect(view.tone).toBe('block')
    expect(view.label).toBe('admin.antiDistill.actions.promptBlock')
    expect(view.reason).toContain('admin.antiDistill.reasons.promptMatched')
    expect(view.reason).toContain('hidden chain-of-thought')
    expect(view.points).toBe(4)
  })

  it('describes upstream refusals and keeps the fingerprint', () => {
    const view = describeAntiDistillLog(
      row({ action: 'distill_upstream_refusal', matched_keyword: 'upstream_refusal', error: `upstream_status=400 message=duplicating model outputs fingerprint=${fp}` }),
      t
    )
    expect(view.tone).toBe('refusal')
    expect(view.fingerprint).toBe(fp)
    expect(view.reason).toContain('duplicating model outputs')
  })

  it('describes penalties by level', () => {
    const suspend = describeAntiDistillLog(
      row({ action: 'distill_penalty', matched_keyword: 'suspend', error: 'level=suspend minutes=30 until=2026-12-13T12:30:00Z points=8 suspensions=2/7d stacked=true' }),
      t
    )
    expect(suspend.tone).toBe('suspend')
    expect(suspend.reason).toContain('"minutes":"30"')
    expect(suspend.reason).toContain('"count":"2"')
    expect(suspend.reason).toContain('admin.antiDistill.reasons.stacked')

    const device = describeAntiDistillLog(
      row({ action: 'distill_penalty', matched_keyword: 'device_suspend', error: 'level=device_suspend device=abababababababab minutes=30 until=2026-12-13T12:30:00Z points=6' }),
      t
    )
    expect(device.tone).toBe('suspend')
    expect(device.label).toBe('admin.antiDistill.actions.penaltyDeviceSuspend')
    expect(device.reason).toContain('"device":"abababababab"')
    expect(device.reason).toContain('"points":"6"')
    expect(device.reason).not.toContain('deviceCooldown')

    const cooled = describeAntiDistillLog(
      row({ action: 'distill_penalty', matched_keyword: 'device_suspend', error: 'level=device_suspend device=abababababababab minutes=30 until=2026-12-13T12:30:00Z points=0 reason=strikes strikes=2' }),
      t
    )
    expect(cooled.reason).toContain('admin.antiDistill.reasons.deviceCooldownStrikes')
    expect(cooled.reason).toContain('"count":"2"')
    const refused = describeAntiDistillLog(
      row({ action: 'distill_penalty', matched_keyword: 'device_suspend', error: 'level=device_suspend device=abababababababab minutes=30 until=2026-12-13T12:30:00Z points=0 reason=upstream_refusal strikes=0' }),
      t
    )
    expect(refused.reason).toContain('admin.antiDistill.reasons.deviceCooldownRefusal')

    const charge = describeAntiDistillLog(
      row({ action: 'distill_penalty', matched_keyword: 'charge', error: 'level=charge mode=ladder nth=2 amount=100.00 deducted=80.00 until=- points=15' }),
      t
    )
    expect(charge.tone).toBe('charge')
    expect(charge.reason).toContain('"deducted":"80.00"')
    expect(charge.reason).toContain('"until":"-"')

    const warn = describeAntiDistillLog(row({ action: 'distill_penalty', matched_keyword: 'warn', error: 'level=warn points=3 window_hours=24' }), t)
    expect(warn.tone).toBe('warn')
    expect(warn.reason).toContain('"hours":"24"')
  })

  it('describes terminal blocklist hits with device and scope', () => {
    const device = 'a'.repeat(64)
    const view = describeAntiDistillLog(
      row({ action: 'distill_terminal_block', matched_keyword: 'terminal_blocklist', error: `device=${device} scope=user:384`, engine_meta: { engine: 'anti_distill', device_id: device } as never }),
      t
    )
    expect(view.tone).toBe('block')
    expect(view.label).toBe('admin.antiDistill.actions.terminalBlock')
    expect(view.deviceId).toBe(device)
    expect(view.reason).toContain('"device":"aaaaaaaaaaaa"')
    expect(view.reason).toContain('admin.antiDistill.terminals.scopeUser{\\"id\\":\\"384\\"}')
    expect(view.ruleLabel).toBe('admin.antiDistill.rules.terminal')

    const site = describeAntiDistillLog(row({ action: 'distill_terminal_block', error: `device=${device} scope=all` }), t)
    expect(site.deviceId).toBe(device)
    expect(site.reason).toContain('admin.antiDistill.terminals.scopeAll')
  })
})
