import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import UpstreamBillingPanel from './UpstreamBillingPanel.vue'
import { anomalyValue, visibleAnomalyColumns, defaultColumns } from './anomalyColumns'
import type { UpstreamBillingAnomaly } from '@/api/admin/upstreamBilling'

const api = vi.hoisted(() => ({
  listAnomalies: vi.fn(),
  listReconciliations: vi.fn().mockResolvedValue([]),
  summarizeAnomalies: vi.fn().mockResolvedValue([]),
  listAutoPause: vi.fn().mockResolvedValue([]),
  updateAnomalyStatus: vi.fn().mockResolvedValue({ updated: 1 })
}))

vi.mock('@/api', () => ({ adminAPI: { upstreamBilling: api } }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }) }))
enableAutoUnmount(afterEach)

const first = {
  id: 3,
  user_id: 40,
  created_at: '2026-12-05T04:00:00Z',
  account_id: 170,
  account_name: 'private-account-name',
  request_id: 'private-request-id',
  upstream_request_id: 'private-upstream-id',
  kind: 'upstream_error_event',
  model: 'test-model-one',
  detail: 'private-error-detail',
  note: 'private-admin-note',
  status: 'open',
  waived_downstream_cost: 0.01
}

async function mountPanel() {
  api.listAnomalies.mockResolvedValue({
    items: [first, { ...first, id: 4, model: 'test-model-two' }],
    total: 2,
    pages: 1
  })
  const wrapper = mount(UpstreamBillingPanel, {
    global: {
      stubs: {
        Icon: true,
        BaseDialog: {
          props: ['show', 'title'],
          template: '<div v-if="show" role="dialog" :aria-label="title"><slot/><slot name="footer"/></div>'
        }
      }
    }
  })
  await flushPromises()
  await wrapper.findAll('button').find((button) => button.text() === 'adminUpstreamBilling.views.anomalies')!.trigger('click')
  return wrapper
}

describe('UpstreamBillingPanel', () => {
  it('persists a chosen column and exports only the selected fields', async () => {
    localStorage.clear()
    const wrapper = await mountPanel()
    const button = (text: string) => wrapper.findAll('button').find(b => b.text() === text)!
    await button('admin.users.columnSettings').trigger('click')
    const label = wrapper.findAll('label').find(l => l.text() === 'adminUpstreamBilling.anomalies.requestId')!
    await label.get('input').setValue(true)
    expect(wrapper.get('tbody').text()).toContain('private-request-id')
    expect(wrapper.get('tbody').text()).not.toContain('private-upstream-id')
    expect(JSON.parse(localStorage.getItem('admin-upstream-anomaly-columns-v1')!)).toContain('requestId')
    const create = vi.fn(() => 'blob:test')
    vi.stubGlobal('URL', Object.assign(class {}, { createObjectURL: create, revokeObjectURL: vi.fn() }))
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    try {
      await button('adminUpstreamBilling.anomalies.exportCsv').trigger('click')
      const blob = vi.mocked(create).mock.calls[0] as unknown as [Blob]
      const csv = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result))
        reader.onerror = reject
        reader.readAsText(blob[0])
      })
      expect(csv).toContain('private-request-id')
      expect(csv).not.toContain('private-upstream-id')
      expect(csv).not.toContain('private-account-name')
    } finally {
      click.mockRestore()
      vi.unstubAllGlobals()
      localStorage.clear()
    }
  })

  it('distinguishes full and partial waivers from unpriced attempts', () => {
    const record = { ...first, kind: 'waived_unverified_usage', estimated_upstream_cost: 800, waived_downstream_cost: 3, site_actual_cost: 2 } as UpstreamBillingAnomaly
    expect(anomalyValue(record, 'gross')).toBe(5)
    expect(anomalyValue({ ...record, site_actual_cost: 0 }, 'gross')).toBe(3)
    expect(anomalyValue({ ...record, site_actual_cost: undefined }, 'gross')).toBeNull()
    expect(anomalyValue({ ...record, kind: 'upstream_error_event' }, 'waived')).toBeNull()
    expect(visibleAnomalyColumns(['obsolete'])).toEqual(defaultColumns)
  })
  it('previews only selected rows and allows hiding display fields without exposing upstream data', async () => {
    const wrapper = await mountPanel()
    await wrapper.get('tbody input[type=checkbox]').setValue(true)
    await wrapper.findAll('button').find((button) => button.text() === 'adminUpstreamBilling.share.title')!.trigger('click')
    const preview = wrapper.get('[role=dialog]')
    expect(wrapper.get('header').isVisible()).toBe(false)
    expect(preview.findAll('tbody tr')).toHaveLength(1)
    expect(preview.text()).toContain('test-model-one')
    expect(preview.text()).not.toContain('test-model-two')
    expect(preview.text()).not.toContain('private-')
    await preview.findAll('input[type=checkbox]')[1].setValue(false)
    expect(preview.text()).not.toContain('test-model-one')
  })

  it('handles a single pending row without batch selection', async () => {
    const wrapper = await mountPanel()
    await wrapper.findAll('tbody button').find((button) => button.text() === 'adminUpstreamBilling.handling.title')!.trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await dialog.get('select').setValue('resolved')
    await dialog.get('textarea').setValue('Reviewed upstream bill')
    await dialog.get('form').trigger('submit')
    await flushPromises()
    expect(api.updateAnomalyStatus).toHaveBeenCalledWith([3], 'resolved', 'Reviewed upstream bill')
  })
})
