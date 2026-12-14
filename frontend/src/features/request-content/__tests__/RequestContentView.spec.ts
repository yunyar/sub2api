import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import RequestContentView from '../RequestContentView.vue'

const { getStatus, updateConfig, search, detail, showError, showSuccess } = vi.hoisted(() => ({
  getStatus: vi.fn(),
  updateConfig: vi.fn(),
  search: vi.fn(),
  detail: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin', () => ({ adminAPI: { requestContent: { getStatus, updateConfig, search, detail } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('@/utils/apiError', () => ({ extractApiErrorMessage: (_err: unknown, fallback: string) => fallback }))
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const stubs = {
  AppLayout: { template: '<div><slot /></div>' },
  BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
  Icon: true,
  Toggle: true,
}

describe('RequestContentView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getStatus.mockResolvedValue({
      config: { enabled: true, quota_gb: 10 },
      dir: '/app/data/request_content',
      used_bytes: 1 << 30,
      quota_bytes: 10 << 30,
      days: [{ date: '2026-12-14', bytes: 1 << 30, files: 13, uncompressed: 1 }],
      written: 5,
      dropped: 0,
      queued: 0,
    })
  })

  it('shows usage and saves quota', async () => {
    updateConfig.mockResolvedValue({ enabled: true, quota_gb: 20 })
    const wrapper = mount(RequestContentView, { global: { stubs } })
    await flushPromises()
    expect(wrapper.get('[data-test="usage-text"]').text()).toContain('/')
    await wrapper.get('[data-test="quota-input"]').setValue('20')
    await wrapper.get('[data-test="save"]').trigger('click')
    await flushPromises()
    expect(updateConfig).toHaveBeenCalledWith({ enabled: true, quota_gb: 20 })
    expect(showSuccess).toHaveBeenCalled()
  })

  it('searches and opens pretty-printed detail', async () => {
    search.mockResolvedValue([{ t: '2026-12-14T13:05:00+08:00', request_id: 'req-1', user_id: 7, body_bytes: 20, excerpt: 'hello' }])
    detail.mockResolvedValue({ t: '2026-12-14T13:05:00+08:00', request_id: 'req-1', user_id: 7, body_bytes: 20, body: '{"a":1}' })
    const wrapper = mount(RequestContentView, { global: { stubs } })
    await flushPromises()
    await wrapper.get('[data-test="search"]').trigger('click')
    await flushPromises()
    expect(search).toHaveBeenCalledWith(expect.objectContaining({ date: expect.any(String) }))
    expect(wrapper.text()).toContain('hello')
    await wrapper.get('[data-test="result-row"]').trigger('click')
    await flushPromises()
    expect(detail).toHaveBeenCalledWith(expect.objectContaining({ request_id: 'req-1' }))
    expect(wrapper.get('[data-test="detail-body"]').text()).toContain('"a": 1')
  })
})
