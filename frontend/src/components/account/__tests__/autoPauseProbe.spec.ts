import { describe, expect, it } from 'vitest'
import { applyAutoPauseProbeForm, defaultAutoPauseProbeForm, loadAutoPauseProbeForm } from '../autoPauseProbe'

describe('autoPauseProbe credentials mapping', () => {
  it('loads defaults when credentials are empty', () => {
    expect(loadAutoPauseProbeForm(undefined)).toEqual(defaultAutoPauseProbeForm())
    expect(loadAutoPauseProbeForm({})).toEqual(defaultAutoPauseProbeForm())
  })

  it('round-trips enabled settings', () => {
    const creds: Record<string, unknown> = { api_key: 'x' }
    const ok = applyAutoPauseProbeForm(creds, { enabled: true, threshold: 5, intervalSeconds: 120, model: ' claude-haiku-5-5 ' })
    expect(ok).toBe(true)
    expect(creds).toMatchObject({
      api_key: 'x',
      auto_pause_probe_enabled: true,
      auto_pause_probe_threshold: 5,
      auto_pause_probe_interval_seconds: 120,
      auto_pause_probe_model: 'claude-haiku-5-5'
    })
    expect(loadAutoPauseProbeForm(creds)).toEqual({ enabled: true, threshold: 5, intervalSeconds: 120, model: 'claude-haiku-5-5' })
  })

  it('removes all keys when disabled', () => {
    const creds: Record<string, unknown> = {
      auto_pause_probe_enabled: true,
      auto_pause_probe_threshold: 3,
      auto_pause_probe_interval_seconds: 60,
      auto_pause_probe_model: 'm'
    }
    expect(applyAutoPauseProbeForm(creds, defaultAutoPauseProbeForm())).toBe(true)
    expect(Object.keys(creds)).toHaveLength(0)
  })

  it('rejects out-of-range values', () => {
    expect(applyAutoPauseProbeForm({}, { enabled: true, threshold: 0, intervalSeconds: 60, model: '' })).toBe(false)
    expect(applyAutoPauseProbeForm({}, { enabled: true, threshold: 3, intervalSeconds: 5, model: '' })).toBe(false)
    expect(applyAutoPauseProbeForm({}, { enabled: true, threshold: 3, intervalSeconds: 90000, model: '' })).toBe(false)
  })
})
