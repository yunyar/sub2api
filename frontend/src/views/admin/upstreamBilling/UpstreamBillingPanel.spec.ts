import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import UpstreamBillingPanel from './UpstreamBillingPanel.vue'
import { anomalyValue, visibleAnomalyColumns, defaultColumns } from './anomalyColumns'
import type { UpstreamBillingAnomaly } from '@/api/admin/upstreamBilling'

const api = vi.hoisted(() => ({
  listAnomalies: vi.fn(),
  listReconciliations: vi.fn().mockResolvedValue([]),
  listSiteRequests: vi.fn().mockResolvedValue([]),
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
        DateRangePicker: true,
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
  it('keeps selections on navigation and processes all matching pages in bounded batches', async () => {
    const wrapper = await mountPanel()
    const rows = Array.from({ length: 1002 }, (_, i) => ({ ...first, id: 1002 - i }))
    api.listAnomalies.mockImplementation(async params => {
      if (params.scan_by_id) return { items: rows.filter(r => !params.before_id || r.id < params.before_id).slice(0, 1000) }
      return { items: rows.slice((params.page - 1) * 30, params.page * 30), total: rows.length, pages: 34 }
    })
    const button = (key: string) => wrapper.findAll('button').find(b => b.text() === key)!
    await wrapper.get('input[aria-label="adminUpstreamBilling.proof.search"]').setValue('test-id')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('tbody input').setValue(true)
    await button('adminUpstreamBilling.anomalies.next').trigger('click')
    await flushPromises()
    await button('adminUpstreamBilling.share.title').trigger('click')
    expect(wrapper.get('[role=dialog]').findAll('tbody tr')).toHaveLength(1)
    await button('common.close').trigger('click')
    await button('adminUpstreamBilling.proof.selectMatching').trigger('click')
    await flushPromises()
    expect(api.listAnomalies).toHaveBeenCalledWith(expect.objectContaining({ request_id: 'test-id', before_id: 3, scan_by_id: true }))
    await button('adminUpstreamBilling.handling.batch').trigger('click')
    await wrapper.get('[role=dialog] select').setValue('resolved')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()
    const ids = api.updateAnomalyStatus.mock.calls.slice(-2).flatMap(args => args[0])
    expect(ids).toEqual(rows.map(r => r.id))
  })

  it('reconciles this site request by request and keeps the lifetime waiver total', async () => {
    api.summarizeAnomalies.mockImplementation(async (q) => [{ waived_downstream_cost: q.start_date ? 12 : 1086.38 }])
    api.listSiteRequests.mockResolvedValue([{
      account_id: 166, member_account_ids: [166], account_name: 'claude-ccmax', usage_date: '2026-12-07', rate: 0.8, rate_source: 'upstream_probe',
      requests: 155598, user_charged: 98207.5, upstream_charged: 9874.28, margin: 88333.22, loss_requests: 74, loss_amount: 21.27,
      waived_requests: 14, waived_user_amount: 548.1, cut_requests: 0, key_bill_actual: 10500.83, key_bill_requests: 158037
    }])
    const wrapper = await mountPanel()
    await wrapper.findAll('button').find((button) => button.text() === 'adminUpstreamBilling.views.accounts')!.trigger('click')
    const text = wrapper.text()
    expect(text).toContain('$98,207.50')
    expect(text).toContain('$9,874.28')
    expect(text).toContain('+$88,333.22')
    expect(text).toContain('$21.27')
    expect(text).toContain('$1,086.38')
    wrapper.findComponent({ name: 'DateRangePicker' }).vm.$emit('change', { startDate: '2026-12-02', endDate: '2026-12-02' })
    await flushPromises()
    expect(api.listSiteRequests).toHaveBeenLastCalledWith({ start_date: '2026-12-02', end_date: '2026-12-02' })
    expect(api.summarizeAnomalies).toHaveBeenCalledWith({})
    api.listSiteRequests.mockResolvedValue([])
    api.summarizeAnomalies.mockResolvedValue([])
  })
  it('persists a chosen column and exports only the selected fields', async () => {
    localStorage.clear()
    const wrapper = await mountPanel()
    const button = (text: string) => wrapper.findAll('button').find(b => b.text() === text)!
    await button('admin.users.columnSettings').trigger('click')
    const label = (text: string) => wrapper.findAll('label').find(l => l.text() === text)!
    await label('adminUpstreamBilling.anomalies.account').get('input').setValue(false)
    await label('adminUpstreamBilling.anomalies.requestId').get('input').setValue(true)
    expect(wrapper.get('tbody').text()).toContain('private-request-id')
    expect(wrapper.get('tbody').text()).not.toContain('private-upstream-id')
    expect(JSON.parse(localStorage.getItem('admin-upstream-anomaly-columns-v2')!)).toContain('requestId')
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
    // 上游成本按上游倍率换算到上游口径。
    expect(anomalyValue(record, 'upstreamCost', 0.8)).toBe(640)
    expect(anomalyValue({ ...record, estimated_upstream_cost: undefined }, 'upstreamCost', 0.8)).toBeNull()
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
