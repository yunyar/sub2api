import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import PlaygroundView from '../PlaygroundView.vue'

const state = vi.hoisted(() => ({
  getAvailable: vi.fn(),
  getAvailableProfiles: vi.fn(),
  listModels: vi.fn(),
  generateImages: vi.fn(),
  streamChat: vi.fn(),
  getAutoRouting: vi.fn(),
  updateAutoRouting: vi.fn(),
  list: vi.fn(),
  save: vi.fn(),
  remove: vi.fn(),
  refreshUser: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  balance: 10,
  cachePut: vi.fn(),
  cacheList: vi.fn(),
  cacheDeleteConversation: vi.fn(),
  cacheDeleteExpired: vi.fn(),
  accountId: undefined as number | undefined,
  preferenceMode: 'auto',
  PartialImageError: class PartialImageError extends Error {
    constructor(message: string, readonly images: unknown[], readonly status?: number) { super(message) }
  },
  nextId: 0
}))

vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/components/common/BaseDialog.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/components/playground/WorkflowPlayground.vue', () => ({
  default: {
    emits: ['presets'],
    template: '<button data-testid="workflow-presets" @click="$emit(\'presets\', { groupId: 7, chatModel: \'workflow-chat\', imageModel: \'workflow-image\' })" />'
  }
}))
vi.mock('@/stores', async () => {
  const { ref } = await import('vue')
  const accountId = ref<number | undefined>(state.accountId)
  Object.defineProperty(state, 'accountId', {
    configurable: true,
    get: () => accountId.value,
    set: (value: number | undefined) => { accountId.value = value }
  })
  return {
    useAuthStore: () => ({ user: { get id() { return accountId.value }, get balance() { return state.balance } }, refreshUser: state.refreshUser }),
    useAppStore: () => ({ showError: state.showError, showSuccess: state.showSuccess })
  }
})
vi.mock('@/api/groups', () => ({ userGroupsAPI: { getAvailable: state.getAvailable } }))
vi.mock('@/api/autoRouting', () => ({
  autoRoutingAPI: { getAvailableProfiles: state.getAvailableProfiles }
}))
vi.mock('@/api/playground', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/api/playground')>(),
  PlaygroundImageGenerationError: state.PartialImageError,
  playgroundAPI: {
    listModels: state.listModels,
    generateImages: state.generateImages,
    streamChat: state.streamChat,
    getAutoRouting: state.getAutoRouting,
    updateAutoRouting: state.updateAutoRouting
  },
  playgroundModelSupportsEndpoint: (model: any, endpoint: string, fallback: boolean) =>
    model.account_schedulable !== false &&
    (Array.isArray(model.supported_endpoints)
      ? model.supported_endpoints.includes(endpoint)
      : fallback)
}))
vi.mock('@/api/playgroundHistory', () => ({
  playgroundHistory: { list: state.list, save: state.save, delete: state.remove, quota: async () => ({ limitMB: 50 }) }
}))
vi.mock('@/utils/playgroundPreferences', () => ({
  loadPlaygroundPreferences: () => ({ groupId: 0, chatModel: '', imageModel: '', imageMode: state.preferenceMode }),
  savePlaygroundPreferences: vi.fn()
}))
vi.mock('@/utils/playgroundModel', () => ({
  isPlaygroundImageModel: (model: string) => model.includes('image'),
  isPlaygroundVideoModel: (model: string) => model === 'video-model'
}))
vi.mock('@/utils/playgroundIntent', () => ({
  resolvePlaygroundIntent: (prompt: string, previous?: string, mode = 'auto') =>
    mode !== 'auto' ? mode : prompt.startsWith('draw') || (previous === 'image' && prompt === 'brighter') ? 'image' : 'chat'
}))
vi.mock('@/utils/playgroundId', () => ({ createPlaygroundId: () => `id-${++state.nextId}` }))
// 平滑输出有独立单测；这里直接透传，保证增量同步写入，便于断言会话逻辑
vi.mock('@/utils/playgroundStreamTyper', () => ({
  createStreamTyper: (apply: (chunk: string) => void) => ({
    push: (text: string) => { if (text) apply(text) },
    finish: () => Promise.resolve(),
    flush: () => {},
    pending: 0
  })
}))
vi.mock('@/utils/playgroundImageCache', () => ({
  playgroundImageBlob: async (url: string) => Object.assign(new Blob([url], { type: 'image/png' }), {
    arrayBuffer: async () => new TextEncoder().encode(url).buffer
  }),
  playgroundImageCache: {
    put: state.cachePut,
    listConversation: state.cacheList,
    deleteConversation: state.cacheDeleteConversation,
    deleteExpired: state.cacheDeleteExpired
  }
}))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))

function mountView() {
  const wrapper = mount(PlaygroundView, { global: { stubs: ['RouterLink'] } })
  mountedWrappers.push(wrapper)
  return wrapper
}

const mountedWrappers: Array<ReturnType<typeof mount>> = []

function createFile(name: string, bytes: number[] | string, type = '') {
  const content = typeof bytes === 'string' ? new TextEncoder().encode(bytes) : Uint8Array.from(bytes)
  const file = new File([content], name, { type })
  Object.defineProperty(file, 'arrayBuffer', {
    configurable: true,
    value: async () => Uint8Array.from(content).buffer
  })
  return file
}

async function selectFiles(wrapper: ReturnType<typeof mountView>, files: File[]) {
  const input = wrapper.get('.composer input[type="file"]')
  Object.defineProperty(input.element, 'files', { configurable: true, value: files })
  await input.trigger('change')
  await flushPromises()
}

afterEach(() => {
  mountedWrappers.splice(0).forEach(wrapper => wrapper.unmount())
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  localStorage.clear()
})

describe('PlaygroundView model and intent routing', () => {
  beforeEach(() => {
    state.nextId = 0
    state.balance = 10
    state.accountId = 1
    state.preferenceMode = 'auto'
    state.getAvailable.mockResolvedValue([{ id: 7, name: 'Default', status: 'active', platform: 'openai' }])
    state.getAvailableProfiles.mockResolvedValue([])
    state.listModels.mockResolvedValue([
      { id: 'chat-model' },
      { id: 'image-model' },
      { id: 'workflow-chat' },
      { id: 'workflow-image' },
      { id: 'video-model' }
    ])
    state.list.mockResolvedValue([])
    state.save.mockReset()
    state.save.mockImplementation(async (conversation: any) => ({ ...conversation, revision: 1, expiresAt: Date.now() + 604800000 }))
    state.generateImages.mockReset()
    state.streamChat.mockReset()
    state.getAutoRouting.mockReset()
    state.updateAutoRouting.mockReset()
    state.cachePut.mockResolvedValue('image')
    state.cacheList.mockResolvedValue([])
    state.cacheDeleteConversation.mockResolvedValue(undefined)
    state.cacheDeleteExpired.mockResolvedValue(undefined)
    state.refreshUser.mockResolvedValue(undefined)
    localStorage.clear()
  })

  it('stops its once-per-second ticker while deactivated and resumes on activation', async () => {
    const { KeepAlive, defineComponent, h, ref } = await import('vue')
    const setIntervalSpy = vi.spyOn(globalThis, 'setInterval')
    const clearIntervalSpy = vi.spyOn(globalThis, 'clearInterval')
    const showPlayground = ref(true)
    const Other = defineComponent({ name: 'OtherPage', render: () => h('div', 'other') })
    const Host = defineComponent({
      setup: () => () => h(KeepAlive, { include: 'PlaygroundView' }, [showPlayground.value ? h(PlaygroundView, { key: 'pg' }) : h(Other, { key: 'other' })])
    })
    const wrapper = mount(Host, { global: { stubs: ['RouterLink'] } })
    mountedWrappers.push(wrapper)
    await flushPromises()
    const secondTickers = () => setIntervalSpy.mock.calls.filter(call => call[1] === 1000).length
    expect(secondTickers()).toBe(1)

    showPlayground.value = false
    await flushPromises()
    expect(clearIntervalSpy).toHaveBeenCalled()

    showPlayground.value = true
    await flushPromises()
    expect(secondTickers()).toBe(2)

    setIntervalSpy.mockRestore()
    clearIntervalSpy.mockRestore()
  })

  it('keeps video models out of chat and image presets', async () => {
    const wrapper = mountView()
    await flushPromises()

    const selects = wrapper.findAll('select')
    expect(selects[1].text()).toContain('chat-model')
    expect(selects[1].text()).not.toContain('video-model')
    expect(selects[2].text()).toContain('image-model')
    expect(selects[2].text()).not.toContain('video-model')
  })

  it('uses prompt intent and the image preset instead of the selected chat model', async () => {
    state.generateImages.mockResolvedValue([{ url: 'data:image/png;base64,image' }])
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('draw a lighthouse')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.generateImages).toHaveBeenCalledWith(expect.objectContaining({
      route: { mode: 'fixed', groupId: 7 },
      model: 'image-model',
      prompt: 'draw a lighthouse'
    }))
    expect(state.streamChat).not.toHaveBeenCalled()
  })

  it('loads capability rows for Auto and persists the selected profile with each request', async () => {
    state.getAvailableProfiles.mockResolvedValue([{
      id: 12,
      name: 'Auto',
      status: 'active',
      revision: 1,
      max_candidates: 3,
      allow_custom_order: true,
      cross_group_retry_allowed: false,
      group_ids: [7]
    }])
    state.listModels.mockResolvedValue([
      { id: 'auto-chat', object: 'model', owned_by: 'openai', supported_endpoints: ['chat'] },
      { id: 'auto-image', object: 'model', owned_by: 'openai', supported_endpoints: ['images_generation', 'images_edit'] },
      { id: 'auto-responses', object: 'model', owned_by: 'openai', supported_endpoints: ['responses'] }
    ])
    state.streamChat.mockImplementation(async (input: any) => input.onDelta('Auto response'))
    const wrapper = mountView()
    await flushPromises()

    await wrapper.find('.studio-toolbar select').setValue('auto:12')
    await flushPromises()

    expect(state.listModels).toHaveBeenLastCalledWith({ mode: 'auto', autoProfileId: 12 })
    const selectors = wrapper.findAll('.studio-toolbar select')
    expect(selectors[1].text()).toContain('auto-chat')
    expect(selectors[1].text()).not.toContain('auto-responses')
    expect(selectors[2].text()).toContain('auto-image')

    await wrapper.get('textarea.composer-input').setValue('Hello')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.streamChat).toHaveBeenCalledWith(expect.objectContaining({
      route: { mode: 'auto', autoProfileId: 12 },
      model: 'auto-chat'
    }))
    expect(state.save.mock.calls[0][0]).toEqual(expect.objectContaining({
      groupId: 7,
      routing: { mode: 'auto', autoProfileId: 12 }
    }))
  })

  it('persists text attachment labels and content while keeping artifact instructions request-only', async () => {
    state.streamChat.mockImplementation(async (input: any) => {
      expect(input.messages.at(-1)).toEqual(expect.objectContaining({
        role: 'user',
        content: expect.stringContaining('--- notes.md ---\nHello from the file')
      }))
      expect(input.messages[0].content).toContain('```artifact:filename.ext')
      input.onDelta('```artifact:hello.txt\nHello download\n```')
    })
    const wrapper = mountView()
    await flushPromises()
    await selectFiles(wrapper, [createFile('notes.md', 'Hello from the file', 'text/markdown')])
    await wrapper.get('textarea.composer-input').setValue('Summarize this.')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.save.mock.calls[0][0].messages[0].content).toBe('Summarize this.\n\n--- notes.md ---\nHello from the file')
    expect(state.save.mock.calls[0][0].systemPrompt).toBe('')
    expect(wrapper.find('.attachment-item').exists()).toBe(false)
    const artifactButton = wrapper.findAll('button').find(button => button.text() === 'playground.downloadArtifact')
    expect(artifactButton).toBeTruthy()

    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const createObjectURL = vi.fn(() => 'blob:playground-artifact')
    vi.stubGlobal('URL', { ...URL, createObjectURL, revokeObjectURL: vi.fn() })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    await artifactButton!.trigger('click')
    expect(createObjectURL).toHaveBeenCalledOnce()
    vi.advanceTimersByTime(1000)
    expect(click).toHaveBeenCalledOnce()
  })

  it('sends image attachments to image edits and stores only their filenames', async () => {
    state.generateImages.mockResolvedValue([{ url: 'data:image/png;base64,generated' }])
    const wrapper = mountView()
    await flushPromises()
    const pngHeader = [137, 80, 78, 71, 13, 10, 26, 10]
    await selectFiles(wrapper, [createFile('source.png', pngHeader, 'image/png')])
    await wrapper.get('.mode-select').setValue('image')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.generateImages).toHaveBeenCalledWith(expect.objectContaining({
      inputImages: [expect.stringMatching(/^data:image\/png;base64,/)]
    }))
    const storedContent = state.save.mock.calls[0][0].messages[0].content
    expect(storedContent).toContain('[Image: source.png]')
    expect(storedContent).not.toContain('data:image/png;base64')
    expect(state.streamChat).not.toHaveBeenCalled()
  })

  it('previews sent images and reuses identical multimodal content on the next turn', async () => {
    state.streamChat.mockImplementation(async (input: any) => input.onDelta('I see a landscape.'))
    const wrapper = mountView()
    await flushPromises()
    const webpHeader = [82, 73, 70, 70, 0, 0, 0, 0, 87, 69, 66, 80]
    await selectFiles(wrapper, [createFile('scene.webp', webpHeader, 'image/webp')])
    await wrapper.get('textarea.composer-input').setValue('Describe this image.')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    const userMessage = state.streamChat.mock.calls[0][0].messages.find((message: any) => message.role === 'user')
    expect(userMessage.content).toEqual([
      { type: 'text', text: expect.stringContaining('[Image: scene.webp]') },
      { type: 'image_url', image_url: { url: expect.stringMatching(/^data:image\/webp;base64,/) } }
    ])
    expect(state.save.mock.calls[0][0].messages[0].content).not.toContain('data:image/webp;base64')
    expect(wrapper.get('.user-bubble img').attributes('src')).toBe(userMessage.content[1].image_url.url)
    expect(wrapper.get('.user-bubble').text()).toBe('Describe this image.')
    await wrapper.get('.user-bubble button').trigger('click')
    expect(wrapper.get('img.max-h-\\[65vh\\]').attributes('src')).toBe(userMessage.content[1].image_url.url)
    expect(state.cachePut).toHaveBeenCalledWith(expect.objectContaining({ source: 'upload', prompt: 'scene.webp', accountId: '1' }))

    await wrapper.get('textarea.composer-input').setValue('What is in the foreground?')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    const next = state.streamChat.mock.calls[1][0]
    expect(next.conversationId).toBe(state.streamChat.mock.calls[0][0].conversationId)
    expect(next.messages.find((message: any) => message.role === 'user')).toEqual(userMessage)
  })

  it('restores unexpired sent images in the order they were uploaded', async () => {
    state.streamChat.mockImplementation(async (input: any) => input.onDelta('done'))
    const expiresAt = Date.now() + 60_000
    const conversationId = 'restored-chat'
    localStorage.setItem('playground-last-conversation:1', conversationId)
    state.list.mockResolvedValue([{
      id: conversationId, title: 'Restored', groupId: 7, model: 'chat-model', systemPrompt: '', temperature: 0.7, revision: 1, expiresAt,
      messages: [{ id: 12, role: 'user', content: 'Describe these\n\n[Image: first.png]\n\n[Image: second.png]' }]
    }])
    state.cacheList.mockResolvedValue([
      { id: 'a', conversationId, messageId: 12, source: 'upload', uploadIndex: 1, prompt: 'second.png', expiresAt, blob: createFile('second.png', [2], 'image/png') },
      { id: 'z', conversationId, messageId: 12, source: 'upload', uploadIndex: 0, prompt: 'first.png', expiresAt, blob: createFile('first.png', [1], 'image/png') }
    ])
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.findAll('.user-bubble img').map(image => image.attributes('alt'))).toEqual(['first.png', 'second.png'])
    await wrapper.get('textarea.composer-input').setValue('Compare the two.')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.streamChat.mock.calls[0][0].messages.find((message: any) => message.role === 'user').content.slice(1)).toEqual([
      { type: 'image_url', image_url: { url: 'data:image/png;base64,AQ==' } },
      { type: 'image_url', image_url: { url: 'data:image/png;base64,Ag==' } }
    ])
  })

  it('accepts multiple files dropped on the conversation panel', async () => {
    state.streamChat.mockImplementation(async (input: any) => input.onDelta('done'))
    const wrapper = mountView()
    await flushPromises()
    const panel = wrapper.get('.conversation-panel')
    const dataTransfer = {
      types: ['Files'],
      files: [createFile('notes.txt', 'first'), createFile('config.json', '{"ok":true}', 'application/json')]
    }
    await panel.trigger('dragenter', { dataTransfer })
    expect(wrapper.find('.drag-overlay').exists()).toBe(true)
    await panel.trigger('drop', { dataTransfer })
    await flushPromises()

    expect(wrapper.findAll('.attachment-item')).toHaveLength(2)
    await wrapper.get('textarea.composer-input').setValue('Use both references.')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(state.streamChat.mock.calls[0][0].messages.at(-1).content).toContain('--- notes.txt ---')
    expect(state.streamChat.mock.calls[0][0].messages.at(-1).content).toContain('--- config.json ---')
  })

  it('adds pasted images and files to the draft attachments without changing the prompt', async () => {
    const wrapper = mountView()
    await flushPromises()
    const composer = wrapper.get('textarea.composer-input')
    await composer.setValue('Use these references.')
    const pngHeader = [137, 80, 78, 71, 13, 10, 26, 10]
    const files = [createFile('screenshot.png', pngHeader, 'image/png'), createFile('notes.txt', 'context')]
    const duplicateItem = vi.fn(() => files[0])
    const paste = new Event('paste', { bubbles: true, cancelable: true })
    Object.defineProperty(paste, 'clipboardData', { value: { files, items: [{ kind: 'file', getAsFile: duplicateItem }] } })
    composer.element.dispatchEvent(paste)
    await flushPromises()

    expect(paste.defaultPrevented).toBe(true)
    expect(duplicateItem).not.toHaveBeenCalled()
    expect(wrapper.findAll('.attachment-item')).toHaveLength(2)
    expect(wrapper.get('.attachment-thumb').attributes('alt')).toBe('screenshot.png')
    expect(wrapper.get('.attachment-list').text()).toContain('notes.txt')
    expect((composer.element as HTMLTextAreaElement).value).toBe('Use these references.')
  })

  it('reads file items when the clipboard file list is empty and leaves plain text paste native', async () => {
    const wrapper = mountView()
    await flushPromises()
    const composer = wrapper.get('textarea.composer-input')
    const textPaste = new Event('paste', { bubbles: true, cancelable: true })
    Object.defineProperty(textPaste, 'clipboardData', { value: { files: [], items: [{ kind: 'string' }] } })
    composer.element.dispatchEvent(textPaste)
    expect(textPaste.defaultPrevented).toBe(false)

    const filePaste = new Event('paste', { bubbles: true, cancelable: true })
    Object.defineProperty(filePaste, 'clipboardData', {
      value: { files: [], items: [{ kind: 'file', getAsFile: () => createFile('notes.txt', 'context') }] }
    })
    composer.element.dispatchEvent(filePaste)
    await flushPromises()

    expect(filePaste.defaultPrevented).toBe(true)
    expect(wrapper.findAll('.attachment-item')).toHaveLength(1)
    expect(wrapper.get('.attachment-list').text()).toContain('notes.txt')
  })

  it('keeps attachments when the initial conversation save fails', async () => {
    state.save.mockRejectedValueOnce(new Error('save failed'))
    const wrapper = mountView()
    await flushPromises()
    await selectFiles(wrapper, [createFile('notes.txt', 'keep me')])
    await wrapper.get('textarea.composer-input').setValue('Read the file.')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.find('.attachment-item').exists()).toBe(true)
    expect(wrapper.get('textarea.composer-input').element.value).toBe('Read the file.')
    expect(state.streamChat).not.toHaveBeenCalled()
  })

  it('rejects invalid UTF-8 and attachments over the combined byte limit', async () => {
    const wrapper = mountView()
    await flushPromises()
    await selectFiles(wrapper, [createFile('invalid.txt', [0xff], 'text/plain')])
    expect(wrapper.text()).toContain('playground.attachmentInvalidText')
    expect(wrapper.find('.attachment-item').exists()).toBe(false)

    await selectFiles(wrapper, [createFile('notes.txt', 'ok')])
    await selectFiles(wrapper, [new File([new Uint8Array(19_999_999)], 'large.png', { type: 'image/png' })])
    expect(wrapper.text()).toContain('playground.attachmentTooLarge')
    expect(wrapper.findAll('.attachment-item')).toHaveLength(1)
  })

  it('counts new uploads together with files already in the tray', async () => {
    const wrapper = mountView()
    await flushPromises()
    await selectFiles(wrapper, Array.from({ length: 19 }, (_, index) => createFile(`${index}.txt`, 'notes')))
    await selectFiles(wrapper, [createFile('last.txt', 'ok'), createFile('extra.txt', 'too many')])
    expect(wrapper.text()).toContain('playground.attachmentTooManyFiles')
    expect(wrapper.findAll('.attachment-item')).toHaveLength(20)
  })

  it('rejects expanded messages over the UTF-8 history limit before saving', async () => {
    const wrapper = mountView()
    await flushPromises()
    await selectFiles(wrapper, [createFile('large.txt', 'x'.repeat(24 * 1024), 'text/plain')])
    await wrapper.get('textarea.composer-input').setValue('p'.repeat(1024 * 1024))
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain('playground.historyMessageTooLarge')
    expect(state.save).not.toHaveBeenCalled()
    expect(wrapper.find('.attachment-item').exists()).toBe(true)
  })

  it('clears attachments when opening history or starting a new conversation', async () => {
    state.list.mockResolvedValue([{
      id: 'history-clear',
      title: 'Saved conversation',
      groupId: 7,
      model: 'chat-model',
      imageModel: 'image-model',
      systemPrompt: '',
      temperature: 0.7,
      messages: [{ id: 1, role: 'user', content: 'Saved prompt' }],
      revision: 1,
      expiresAt: Date.now() + 604800000
    }])
    const wrapper = mountView()
    await flushPromises()
    await selectFiles(wrapper, [createFile('first.txt', 'first')])
    await wrapper.get('.history-item > button').trigger('click')
    expect(wrapper.find('.attachment-item').exists()).toBe(false)

    await selectFiles(wrapper, [createFile('second.txt', 'second')])
    await wrapper.get('.history-panel > .btn-primary').trigger('click')
    expect(wrapper.find('.attachment-item').exists()).toBe(false)
  })

  it('clears conversation and attachment state when the account changes', async () => {
    state.accountId = 1
    const wrapper = mountView()
    await flushPromises()
    await selectFiles(wrapper, [createFile('private.txt', 'private attachment')])
    expect(wrapper.find('.attachment-item').exists()).toBe(true)

    state.accountId = 2
    await flushPromises()
    expect(wrapper.find('.attachment-item').exists()).toBe(false)
    expect(wrapper.get('textarea.composer-input').element.value).toBe('')
  })

  it('never generates when chat-only mode is selected, even for an image prompt', async () => {
    state.preferenceMode = 'chat'
    state.streamChat.mockImplementation(async (input: { onDelta: (value: string) => void }) => input.onDelta('text reply'))
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('.mode-select').setValue('chat')
    await wrapper.get('textarea.composer-input').setValue('draw a lighthouse')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.generateImages).not.toHaveBeenCalled()
    expect(state.streamChat).toHaveBeenCalledTimes(1)
    expect(wrapper.text()).toContain('text reply')
  })

  it('edits a sent message, drops later replies and regenerates from the edited text', async () => {
    state.preferenceMode = 'chat'
    let reply = 0
    state.streamChat.mockImplementation(async (input: { onDelta: (value: string) => void }) => input.onDelta(`reply ${++reply}`))
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('.mode-select').setValue('chat')
    await wrapper.get('textarea.composer-input').setValue('first question')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('textarea.composer-input').setValue('second question')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('reply 2')

    const editButtons = wrapper.findAll('.user-message-actions button')
    expect(editButtons).toHaveLength(2)
    await editButtons[0].trigger('click')
    const editor = wrapper.get('textarea.user-edit-input')
    expect((editor.element as HTMLTextAreaElement).value).toBe('first question')
    await editor.setValue('rewritten question')
    await wrapper.get('.user-edit-actions .btn-primary').trigger('click')
    await flushPromises()

    expect(state.streamChat).toHaveBeenCalledTimes(3)
    const lastCall = state.streamChat.mock.calls[2][0] as { messages: Array<{ role: string; content: unknown }> }
    const sentUser = lastCall.messages.filter(message => message.role === 'user').map(message => message.content)
    expect(sentUser).toEqual(['rewritten question'])
    const text = wrapper.text()
    expect(text).toContain('rewritten question')
    expect(text).toContain('reply 3')
    expect(text).not.toContain('second question')
    expect(text).not.toContain('reply 1')
    expect(text).not.toContain('reply 2')
    expect(wrapper.find('textarea.user-edit-input').exists()).toBe(false)
  })

  it('generates one image only when image mode is selected for an ordinary prompt', async () => {
    state.generateImages.mockImplementation(async (input: { onImage: (image: { url: string }) => Promise<void> }) => {
      const image = { url: 'data:image/png;base64,first' }
      await input.onImage(image)
      await input.onImage(image)
      return [image]
    })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('.mode-select').setValue('image')
    await wrapper.get('textarea.composer-input').setValue('a lighthouse at sunset')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.generateImages).toHaveBeenCalledWith(expect.objectContaining({ count: 1, model: 'image-model' }))
    expect(state.streamChat).not.toHaveBeenCalled()
    expect(wrapper.findAll('img')).toHaveLength(1)
  })

  it('shows the existing insufficient-balance warning and blocks requests', async () => {
    state.balance = 0
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('draw a lighthouse')
    await wrapper.get('form').trigger('submit')

    expect(wrapper.get('[role="alert"]').text()).toBe('playground.insufficientBalance')
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    expect(state.generateImages).not.toHaveBeenCalled()
    expect(state.streamChat).not.toHaveBeenCalled()
  })

  it('uses the manual image count instead of guessing from natural language', async () => {
    state.generateImages.mockResolvedValue([{ url: 'data:image/png;base64,image' }])
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('draw 3 pictures of a lighthouse')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.generateImages).toHaveBeenCalledWith(expect.objectContaining({ count: 1 }))
  })

  it('shows insufficient balance when the server rejects a multi-image request', async () => {
    state.generateImages.mockRejectedValue({ status: 402, message: 'Insufficient balance for image generation' })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('textarea.composer-input').setValue('draw 3 pictures')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('playground.insufficientBalance')
    expect(state.generateImages).toHaveBeenCalledTimes(1)
  })

  it('keeps completed images and shows insufficient balance after a partial plain-object 402', async () => {
    state.generateImages.mockImplementation(async (input: any) => {
      const image = { url: 'data:image/png;base64,completed' }
      await input.onImage?.(image)
      throw new state.PartialImageError('Insufficient balance for image generation', [image], 402)
    })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('textarea.composer-input').setValue('draw 3 pictures')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.findAll('img')).toHaveLength(1)
    expect(wrapper.text()).toContain('playground.insufficientBalance')
  })

  it('downloads an unexpired locally cached image', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    state.accountId = 1
    state.list.mockResolvedValue([{
      id: 'cached-conversation', title: 'Cached image', groupId: 7, model: 'chat-model', imageModel: 'image-model', systemPrompt: '', temperature: 0.7,
      messages: [
        { id: 1, role: 'user', content: 'draw a lighthouse', model: 'image-model', kind: 'image' },
        { id: 2, role: 'assistant', content: 'lighthouse', model: 'image-model', kind: 'image' },
      ], revision: 1, expiresAt: Date.now() + 604800000,
    }])
    state.cacheList.mockResolvedValue([{ id: 'cached-image', accountId: '1', conversationId: 'cached-conversation', messageId: 2, prompt: 'draw a lighthouse', expiresAt: Date.now() + 600_000, blob: new Blob(['image']) }])
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = vi.fn(() => 'blob:cached-image')
      static revokeObjectURL = vi.fn()
    })
    const fetch = vi.fn().mockResolvedValue(new Response(new Blob(['image'])))
    vi.stubGlobal('fetch', fetch)
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('.history-item button').trigger('click')
    await flushPromises()
    await wrapper.get('.image-card button:last-child').trigger('click')
    await flushPromises()

    expect(fetch).toHaveBeenCalledWith('blob:cached-image')
    expect(click).toHaveBeenCalled()
    vi.advanceTimersByTime(1000)
  })

  it('applies workflow presets without changing the standard conversation presets', async () => {
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('[role="tab"][aria-selected="false"]').trigger('click')
    await wrapper.get('[data-testid="workflow-presets"]').trigger('click')
    await flushPromises()

    const workflowSelects = wrapper.findAll('select')
    expect((workflowSelects[1].element as HTMLSelectElement).value).toBe('workflow-chat')
    expect((workflowSelects[2].element as HTMLSelectElement).value).toBe('workflow-image')

    await wrapper.get('[role="tab"][aria-selected="false"]').trigger('click')
    await flushPromises()

    const standardSelects = wrapper.findAll('select')
    expect((standardSelects[1].element as HTMLSelectElement).value).toBe('chat-model')
    expect((standardSelects[2].element as HTMLSelectElement).value).toBe('image-model')
  })

  it('blocks duplicate sends while the initial history save is pending', async () => {
    let resolveSave!: () => void
    state.save.mockImplementation((conversation: any) => new Promise((resolve) => {
      resolveSave = () => resolve({ ...conversation, revision: 1, expiresAt: Date.now() + 604800000 })
    }))
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('draw a lighthouse')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('form').trigger('submit')

    expect(state.save).toHaveBeenCalledTimes(1)
    expect(wrapper.get('textarea.composer-input').attributes('disabled')).toBeDefined()
    resolveSave()
    await flushPromises()
  })

  it('accepts another saved image request while a multi-image batch is pending', async () => {
    let resolveFirst!: () => void
    state.generateImages.mockImplementation(async (input: any) => {
      if (input.prompt.includes('first')) {
        await new Promise<void>(resolve => { resolveFirst = resolve })
      }
      const image = { url: `data:image/png;base64,${input.prompt}` }
      await input.onImage?.(image)
      return [image]
    })
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('draw first 3 pictures')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('textarea.composer-input').setValue('draw second picture')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.generateImages).toHaveBeenCalledTimes(2)
    expect(state.save.mock.calls.some(call => call[0].messages.some((message: any) => message.content === 'draw first 3 pictures'))).toBe(true)
    expect(state.save.mock.calls.some(call => call[0].messages.some((message: any) => message.content === 'draw second picture'))).toBe(true)
    resolveFirst()
    await flushPromises()
  })

  it('reseeds numeric message IDs when opening history from a later clock', async () => {
    const futureMessageId = Date.now() + 60_000
    state.list.mockResolvedValue([{
      id: 'history-1',
      title: 'Saved image prompt',
      groupId: 7,
      model: 'chat-model',
      imageModel: 'image-model',
      systemPrompt: '',
      temperature: 0.7,
      messages: [{ id: futureMessageId, role: 'user', content: 'draw a tower' }],
      revision: 4,
      expiresAt: Date.now() + 604800000
    }])
    state.generateImages.mockResolvedValue([{ url: 'data:image/png;base64,image' }])
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('.history-item button').trigger('click')
    await wrapper.get('textarea.composer-input').setValue('draw a bridge')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    const savedIds = state.save.mock.calls[0][0].messages.map((message: any) => message.id)
    expect(Math.max(...savedIds)).toBeGreaterThan(futureMessageId)
  })

  it('keeps the composer available while image generation is pending', async () => {
    let resolveGeneration!: (value: Array<{ url: string }>) => void
    state.generateImages.mockReturnValue(new Promise((resolve) => { resolveGeneration = resolve }))
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('draw a lighthouse')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('textarea.composer-input').attributes('disabled')).toBeUndefined()
    await wrapper.get('textarea.composer-input').setValue('draw another lighthouse')
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeUndefined()
    resolveGeneration([{ url: 'data:image/png;base64,image' }])
  })

  it('keeps sending available while a chat stream is pending', async () => {
    const resolvers: Array<(value?: unknown) => void> = []
    state.streamChat.mockImplementation((input: any) => new Promise(resolve => {
      input.onDelta('partial')
      resolvers.push(resolve)
    }))
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('first')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('textarea.composer-input').setValue('second')
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.streamChat).toHaveBeenCalledTimes(2)
    expect(state.streamChat.mock.calls[1][0].messages).toEqual(expect.arrayContaining([
      expect.objectContaining({ role: 'assistant', content: 'partial' }),
      expect.objectContaining({ role: 'user', content: 'second' })
    ]))
    resolvers.forEach(resolve => resolve())
    await flushPromises()
  })

  it('does not remove another pending response when an empty stream ends', async () => {
    const requests: any[] = []
    const resolvers: Array<() => void> = []
    state.streamChat.mockImplementation((input: any) => new Promise<void>(resolve => {
      requests.push(input)
      resolvers.push(resolve)
    }))
    const wrapper = mountView()
    await flushPromises()
    for (const prompt of ['first', 'second']) {
      await wrapper.get('textarea.composer-input').setValue(prompt)
      await wrapper.get('form').trigger('submit')
      await flushPromises()
    }
    expect(requests[1].messages.filter((message: any) => message.role === 'assistant')).toHaveLength(0)
    resolvers[0]()
    await flushPromises()
    requests[1].onDelta('second response survives')
    resolvers[1]()
    await flushPromises()
    expect(wrapper.text()).toContain('second response survives')
  })

  it('keeps a new file dropped during the previous initial history save', async () => {
    const wrapper = mountView()
    await flushPromises()
    let finishSave!: (value: any) => void
    state.save.mockImplementationOnce((conversation: any) => new Promise(resolve => {
      finishSave = () => resolve({ ...conversation, revision: 1, expiresAt: Date.now() + 604800000 })
    }))
    await selectFiles(wrapper, [createFile('first.txt', 'first reference')])
    await wrapper.get('textarea.composer-input').setValue('first request')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('.conversation-panel').trigger('drop', {
      dataTransfer: { types: ['Files'], files: [createFile('next.txt', 'next reference')] }
    })
    await flushPromises()
    finishSave({})
    await flushPromises()
    expect(wrapper.findAll('.attachment-item')).toHaveLength(1)
    expect(wrapper.get('.attachment-item').text()).toContain('next.txt')
  })

  it('uses the actual previous image as input for a follow-up edit', async () => {
    state.generateImages.mockResolvedValue([{ url: 'data:image/png;base64,image' }])
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('draw a lighthouse')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('textarea.composer-input').setValue('brighter')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.generateImages).toHaveBeenLastCalledWith(expect.objectContaining({
      prompt: 'brighter',
      inputImages: [expect.stringContaining('data:')]
    }))
  })

  it('uses the most recent image for each consecutive revision', async () => {
    state.generateImages
      .mockResolvedValueOnce([{ url: 'data:image/png;base64,first' }])
      .mockResolvedValueOnce([{ url: 'data:image/png;base64,second' }])
      .mockResolvedValueOnce([{ url: 'data:image/png;base64,third' }])
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('draw a lighthouse')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('textarea.composer-input').setValue('brighter')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('textarea.composer-input').setValue('brighter')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(state.generateImages).toHaveBeenLastCalledWith(expect.objectContaining({
      prompt: 'brighter',
      inputImages: [expect.stringContaining('data:')]
    }))
    expect(state.generateImages.mock.calls[2][0].inputImages).not.toEqual(state.generateImages.mock.calls[1][0].inputImages)
  })

  it('uses numeric message IDs and advances revisions for concurrent image saves', async () => {
    const resolvers: Array<(value: Array<{ url: string }>) => void> = []
    let acceptedRevision = 0
    state.save.mockImplementation(async (conversation: any) => {
      if (conversation.revision !== acceptedRevision) throw new Error('409 revision conflict')
      acceptedRevision += 1
      return { ...conversation, revision: acceptedRevision, expiresAt: Date.now() + 604800000 }
    })
    state.generateImages.mockImplementation(() => new Promise((resolve) => { resolvers.push(resolve) }))
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('textarea.composer-input').setValue('draw a lighthouse')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('textarea.composer-input').setValue('draw a bridge')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    resolvers[0]([{ url: 'data:image/png;base64,first' }])
    resolvers[1]([{ url: 'data:image/png;base64,second' }])
    await flushPromises()
    await flushPromises()

    expect(state.save.mock.calls.map(([conversation]: [any]) => conversation.revision)).toEqual([0, 1, 2, 3])
    expect(state.save.mock.calls.flatMap(([conversation]: [any]) => conversation.messages).every((message: any) => typeof message.id === 'number')).toBe(true)
    expect(wrapper.text()).not.toContain('playground.saveFailed')
  })
})
