import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AnthropicClientRestrictionSettings from '../AnthropicClientRestrictionSettings.vue'
import { applyClientRestriction, defaultClientRestriction, isValidClientVersion, readClientRestriction } from '../clientRestriction'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (k: string) => k }) }))

describe('client restriction extra mapping', () => {
  it('round-trips the restriction through account extra', () => {
    const extra = applyClientRestriction(
      { anthropic_passthrough: true },
      { enabled: true, claudeCodeOnly: true, minVersion: ' 2.1.330 ', os: ['windows'], blockedEntrypoints: 'sdk-ts, Claude-Desktop-3p' }
    )
    expect(extra).toEqual({
      anthropic_passthrough: true,
      client_restriction_enabled: true,
      client_restriction_claude_code_only: true,
      client_restriction_min_version: '2.1.330',
      client_restriction_os: ['windows'],
      client_restriction_blocked_entrypoints: ['sdk-ts', 'claude-desktop-3p'],
    })
    expect(readClientRestriction(extra)).toEqual({
      enabled: true,
      claudeCodeOnly: true,
      minVersion: '2.1.330',
      os: ['windows'],
      blockedEntrypoints: 'sdk-ts, claude-desktop-3p',
    })
  })

  it('clears all keys when disabled', () => {
    const extra = applyClientRestriction(
      { client_restriction_enabled: true, client_restriction_os: ['windows'], keep: 1 },
      { ...defaultClientRestriction(), enabled: false }
    )
    expect(extra).toEqual({ keep: 1 })
    expect(readClientRestriction(undefined).enabled).toBe(false)
  })

  it('validates versions', () => {
    expect(isValidClientVersion('')).toBe(true)
    expect(isValidClientVersion('2.1.330')).toBe(true)
    expect(isValidClientVersion('2.1')).toBe(false)
  })
})

describe('AnthropicClientRestrictionSettings', () => {
  it('emits updates for toggle, version and OS', async () => {
    const wrapper = mount(AnthropicClientRestrictionSettings, { props: { modelValue: defaultClientRestriction() } })
    await wrapper.get('[data-test="client-restriction-toggle"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')![0][0]).toMatchObject({ enabled: true })

    await wrapper.setProps({ modelValue: { ...defaultClientRestriction(), enabled: true } })
    await wrapper.get('[data-test="client-restriction-version"]').setValue('2.1.330')
    expect(wrapper.emitted('update:modelValue')!.at(-1)![0]).toMatchObject({ minVersion: '2.1.330' })
    await wrapper.get('[data-test="client-restriction-os-windows"]').setValue(true)
    expect(wrapper.emitted('update:modelValue')!.at(-1)![0]).toMatchObject({ os: ['windows'] })
  })
})
