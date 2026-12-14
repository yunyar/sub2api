import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import RiskRequestsView from '../RiskRequestsView.vue'

const { listRiskRequests, fetchAllRiskRequests, saveBlob, showError } = vi.hoisted(() => ({
  listRiskRequests: vi.fn(),
  fetchAllRiskRequests: vi.fn(),
  saveBlob: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('@/api/riskRequests', async () => {
  const actual = await vi.importActual<typeof import('@/api/riskRequests')>('@/api/riskRequests')
  return { ...actual, listRiskRequests, fetchAllRiskRequests }
})
vi.mock('@/api/batchImage', () => ({ saveBlob }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn() }) }))
vi.mock('@/utils/apiError', () => ({ extractApiErrorMessage: (_e: unknown, f: string) => f }))
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const stubs = { AppLayout: { template: '<div><slot /></div>' }, Pagination: true }
const item = {
  request_id: 'a50da9d5-008a-468a-8137-d7355d4132ad', created_at: '2026-12-14T10:55:08+08:00', model: 'claude-opus-5-5',
  api_key_name: 'newapi', group_name: 'g', endpoint: '/v1/messages', action: 'distill_risk_observe', kind: 'observed',
  rule: 'request_risk', score: 72, features: ['template_reuse'], reason: '风险分 72：同一模板批量提问', excerpt: 'Question 1',
}

describe('RiskRequestsView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listRiskRequests.mockResolvedValue({ items: [item], total: 1, page: 1, page_size: 20, pages: 1 })
  })

  it('lists flagged requests with downstream request id', async () => {
    const wrapper = mount(RiskRequestsView, { global: { stubs } })
    await flushPromises()
    const table = wrapper.get('[data-test="risk-table"]').text()
    expect(table).toContain('a50da9d5-008a-468a-8137-d7355d4132ad')
    expect(table).toContain('72')
    expect(table).toContain('风险分 72')
  })

  it('passes search and exports csv', async () => {
    fetchAllRiskRequests.mockResolvedValue([item])
    const wrapper = mount(RiskRequestsView, { global: { stubs } })
    await flushPromises()
    await wrapper.get('input[placeholder="riskRequests.searchPlaceholder"]').setValue('a50da9d5')
    await wrapper.get('[data-test="risk-search"]').trigger('click')
    await flushPromises()
    expect(listRiskRequests).toHaveBeenLastCalledWith(expect.objectContaining({ q: 'a50da9d5', page: 1 }))
    await wrapper.get('[data-test="risk-export"]').trigger('click')
    await flushPromises()
    expect(saveBlob).toHaveBeenCalledWith(expect.any(Blob), 'risk-requests.csv')
  })
})
