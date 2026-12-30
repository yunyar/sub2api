import type { ContentModerationLog } from '@/api/admin/riskControl'

type Translate = (key: string, params?: Record<string, unknown>) => string

export type AntiDistillTone = 'block' | 'observe' | 'refusal' | 'warn' | 'suspend' | 'charge'

export interface AntiDistillLogView {
  label: string
  tone: AntiDistillTone
  reason: string
  ruleLabel: string
  matched: string
  upstreamMessage: string
  fingerprint: string
  deviceId: string
  points: number
  rawDetail: string
}

const ruleKeys: Record<string, string> = {
  thinking_display: 'thinkingDisplay',
  reasoning_content_replay: 'reasoningReplay',
  prompt_cot_extraction: 'promptCot',
  prompt_distillation: 'promptDistill',
  prompt_custom: 'promptCustom',
  upstream_fingerprint: 'fingerprint',
  upstream_refusal: 'upstreamRefusal',
  upstream_safeguard: 'upstreamSafeguard',
  upstream_frontier: 'upstreamFrontier',
  template_breaker: 'templateBreaker',
  request_risk: 'requestRisk',
  terminal_blocklist: 'terminal',
}

export function isAntiDistillLog(row: Pick<ContentModerationLog, 'mode' | 'action'> | null | undefined): boolean {
  if (!row) return false
  return row.mode === 'anti_distill' || (row.action || '').startsWith('distill_')
}

export function parseAntiDistillDetail(detail: string): {
  fields: Record<string, string>
  matched: string
  upstreamMessage: string
  fingerprint: string
} {
  const text = detail || ''
  let rest = text
  let fingerprint = ''
  const fp = /(?:^|\s)fingerprint=([0-9a-f]{64})$/.exec(rest)
  if (fp) {
    fingerprint = fp[1]
    rest = rest.slice(0, fp.index).trimEnd()
  }
  let matched = ''
  const matchAt = rest.indexOf('match=')
  if (matchAt >= 0) {
    matched = rest.slice(matchAt + 'match='.length).trim()
    rest = rest.slice(0, matchAt)
  }
  let upstreamMessage = ''
  const messageAt = rest.indexOf('message=')
  if (messageAt >= 0) {
    upstreamMessage = rest.slice(messageAt + 'message='.length).trim()
    rest = rest.slice(0, messageAt)
  }
  const fields: Record<string, string> = {}
  for (const m of rest.matchAll(/([A-Za-z_.0-9]+)=(\S*)/g)) {
    fields[m[1]] = m[2]
  }
  return { fields, matched, upstreamMessage, fingerprint }
}

function formatTime(value: string): string {
  if (!value || value === '-') return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function describeAntiDistillLog(row: ContentModerationLog, t: Translate): AntiDistillLogView {
  const view = describeAntiDistillLogBase(row, t)
  // 扣分前 Jev 复核结果（jev_penalty=apply/skip/error）附在原因后面
  const f = parseAntiDistillDetail(row.error || '').fields
  switch (f.jev_penalty) {
    case 'skip':
      return { ...view, reason: view.reason + t('admin.antiDistill.reasons.jevPenaltySkip', { prob: f.jev || '-' }) }
    case 'apply':
      return { ...view, reason: view.reason + t('admin.antiDistill.reasons.jevPenaltyApply', { prob: f.jev || '-' }) }
    case 'error':
      return { ...view, reason: view.reason + t('admin.antiDistill.reasons.jevPenaltyError') }
    default:
      return view
  }
}

function describeAntiDistillLogBase(row: ContentModerationLog, t: Translate): AntiDistillLogView {
  const parsed = parseAntiDistillDetail(row.error || '')
  const rule = row.action === 'distill_penalty' ? '' : row.matched_keyword || ''
  const ruleKey = ruleKeys[rule]
  const ruleLabel = ruleKey ? t(`admin.antiDistill.rules.${ruleKey}`) : rule
  const base = {
    ruleLabel,
    matched: parsed.matched,
    upstreamMessage: parsed.upstreamMessage,
    fingerprint: parsed.fingerprint,
    deviceId: row.engine_meta?.device_id || parsed.fields.device || '',
    points: row.violation_count || 0,
    rawDetail: row.error || '',
  }

  switch (row.action) {
    case 'distill_param_block':
    case 'distill_param_observe': {
      const observe = row.action === 'distill_param_observe'
      const param = row.error || ''
      return { ...base, tone: observe ? 'observe' : 'block', label: t(observe ? 'admin.antiDistill.actions.paramObserve' : 'admin.antiDistill.actions.paramBlock'), reason: t('admin.antiDistill.reasons.param', { rule: ruleLabel, detail: param }) }
    }
    case 'distill_prompt_block':
    case 'distill_prompt_observe': {
      const observe = row.action === 'distill_prompt_observe'
      const reason = parsed.matched
        ? t('admin.antiDistill.reasons.promptMatched', { rule: ruleLabel, match: parsed.matched })
        : t('admin.antiDistill.reasons.prompt', { rule: ruleLabel })
      return { ...base, tone: observe ? 'observe' : 'block', label: t(observe ? 'admin.antiDistill.actions.promptObserve' : 'admin.antiDistill.actions.promptBlock'), reason }
    }
    case 'distill_risk_observe':
    case 'distill_risk_jev_flag':
    case 'distill_jev_review':
    case 'distill_risk_block': {
      const observe = row.action === 'distill_risk_observe' || row.action === 'distill_jev_review'
      const jevFlag = row.action === 'distill_risk_jev_flag'
      const f = parsed.fields
      const features = (f.features || '')
        .split(',')
        .filter(Boolean)
        .map((k) => t(`admin.antiDistill.riskFeatures.${k}`))
        .join('、')
      return {
        ...base,
        tone: jevFlag ? 'warn' : observe ? 'observe' : 'block',
        label: t(
          jevFlag
            ? 'admin.antiDistill.actions.riskJevFlag'
            : row.action === 'distill_jev_review'
              ? 'admin.antiDistill.actions.jevReview'
              : observe
                ? 'admin.antiDistill.actions.riskObserve'
                : 'admin.antiDistill.actions.riskBlock'
        ),
        reason:
          t('admin.antiDistill.reasons.risk', { score: f.score || '-', features: features || '-' }) +
          (f.jev ? t('admin.antiDistill.reasons.jev', { prob: f.jev, adj: f.jev_adj || '0' }) : ''),
      }
    }
    case 'distill_terminal_block': {
      const scope = parsed.fields.scope || 'all'
      const scopeLabel = scope.startsWith('user:')
        ? t('admin.antiDistill.terminals.scopeUser', { id: scope.slice('user:'.length) })
        : t('admin.antiDistill.terminals.scopeAll')
      return {
        ...base,
        tone: 'block',
        label: t('admin.antiDistill.actions.terminalBlock'),
        reason: t('admin.antiDistill.reasons.terminal', { device: (base.deviceId || '-').slice(0, 12), scope: scopeLabel }),
      }
    }
    case 'distill_fp_block':
      if (rule === 'template_breaker') {
        return { ...base, tone: 'block', label: t('admin.antiDistill.actions.templateBreaker'), reason: t('admin.antiDistill.reasons.templateBreaker') }
      }
      return { ...base, tone: 'block', label: t('admin.antiDistill.actions.fingerprintBlock'), reason: t('admin.antiDistill.reasons.fingerprint') }
    case 'distill_upstream_refusal':
      return {
        ...base,
        tone: 'refusal',
        label: t('admin.antiDistill.actions.upstreamRefusal'),
        reason: t('admin.antiDistill.reasons.upstream', { status: parsed.fields.upstream_status || '-', message: parsed.upstreamMessage || '-' }),
      }
    case 'distill_penalty': {
      const level = row.matched_keyword
      const f = parsed.fields
      if (level === 'suspend') {
        return {
          ...base,
          tone: 'suspend',
          label: t('admin.antiDistill.actions.penaltySuspend'),
          reason: t('admin.antiDistill.reasons.suspend', {
            minutes: f.minutes || '-',
            until: formatTime(f.until || ''),
            points: f.points || '-',
            count: (f.suspensions || '-').split('/')[0],
          }) + (f.stacked === 'true' ? t('admin.antiDistill.reasons.stacked') : ''),
        }
      }
      if (level === 'device_suspend') {
        return {
          ...base,
          tone: 'suspend',
          label: t('admin.antiDistill.actions.penaltyDeviceSuspend'),
          reason: t('admin.antiDistill.reasons.deviceSuspend', {
            device: (f.device || '-').slice(0, 12),
            minutes: f.minutes || '-',
            until: formatTime(f.until || ''),
            points: f.points || '-',
          }) +
            (f.reason === 'strikes'
              ? t('admin.antiDistill.reasons.deviceCooldownStrikes', { count: f.strikes || '-' })
              : f.reason === 'upstream_refusal'
                ? t('admin.antiDistill.reasons.deviceCooldownRefusal')
                : ''),
        }
      }
      if (level === 'charge') {
        return {
          ...base,
          tone: 'charge',
          label: t('admin.antiDistill.actions.penaltyCharge'),
          reason: t('admin.antiDistill.reasons.charge', {
            nth: f.nth || '1',
            amount: f.amount || '-',
            deducted: f.deducted || '-',
            until: formatTime(f.until || ''),
            points: f.points || '-',
          }),
        }
      }
      return {
        ...base,
        tone: 'warn',
        label: t('admin.antiDistill.actions.penaltyWarn'),
        reason: t('admin.antiDistill.reasons.warn', { points: f.points || '-', hours: f.window_hours || '-' }),
      }
    }
    default:
      return { ...base, tone: 'observe', label: row.action, reason: row.error || '-' }
  }
}

export function antiDistillToneClass(tone: AntiDistillTone): string {
  switch (tone) {
    case 'block':
      return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
    case 'refusal':
      return 'bg-rose-100 text-rose-700 dark:bg-rose-900/30 dark:text-rose-300'
    case 'warn':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    case 'suspend':
      return 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-300'
    case 'charge':
      return 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-300'
    default:
      return 'bg-sky-100 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300'
  }
}
