<template>
  <BaseDialog :show="row !== null" :title="t('admin.antiDistill.detailTitle')" width="wide" @close="emit('close')">
    <div v-if="row && view" class="space-y-4" data-test="anti-distill-detail">
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div class="rounded-lg border border-gray-100 bg-gray-50 p-3 dark:border-dark-700 dark:bg-dark-800/70">
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.table.time') }}</p>
          <p class="mt-1 text-sm font-semibold text-gray-900 dark:text-white">{{ formatDateTimeValue(row.created_at) }}</p>
        </div>
        <div class="rounded-lg border border-gray-100 bg-gray-50 p-3 dark:border-dark-700 dark:bg-dark-800/70">
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.table.requestId') }}</p>
          <p class="mt-1 break-all font-mono text-sm font-semibold text-gray-900 dark:text-white" data-test="anti-distill-request-id">{{ row.request_id || '-' }}</p>
        </div>
        <div class="rounded-lg border border-gray-100 bg-gray-50 p-3 dark:border-dark-700 dark:bg-dark-800/70">
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.table.user') }}</p>
          <p class="mt-1 truncate text-sm font-semibold text-gray-900 dark:text-white">{{ row.user_email || '-' }}</p>
          <p class="text-xs text-gray-400">{{ row.api_key_name || '-' }}<span v-if="row.user_id"> · UID {{ row.user_id }}</span></p>
        </div>
        <div class="rounded-lg border border-gray-100 bg-gray-50 p-3 dark:border-dark-700 dark:bg-dark-800/70">
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.table.action') }}</p>
          <span class="mt-1 inline-flex rounded-md px-2 py-1 text-xs font-medium" :class="antiDistillToneClass(view.tone)">{{ view.label }}</span>
          <p class="mt-1 text-xs text-gray-400">
            {{ t('admin.antiDistill.table.points') }} {{ view.points || '-' }}
            <span v-if="row.action === 'distill_penalty'"> · {{ t('admin.antiDistill.detail.emailSent') }} {{ row.email_sent ? t('admin.antiDistill.detail.sent') : t('admin.antiDistill.detail.notSent') }}</span>
          </p>
        </div>
      </div>

      <div class="rounded-lg border border-red-100 bg-red-50 p-4 dark:border-red-900/60 dark:bg-red-900/20">
        <p class="text-xs font-medium text-red-500 dark:text-red-300">{{ t('admin.antiDistill.detail.reason') }}</p>
        <p class="mt-1 text-sm font-semibold text-red-700 dark:text-red-200" data-test="anti-distill-reason">{{ view.reason }}</p>
        <p v-if="view.matched" class="mt-2 text-xs text-red-600 dark:text-red-300">{{ t('admin.antiDistill.detail.matched') }}: {{ view.matched }}</p>
        <p v-if="view.upstreamMessage" class="mt-2 text-xs text-red-600 dark:text-red-300">{{ t('admin.antiDistill.detail.upstreamMessage') }}: {{ view.upstreamMessage }}</p>
        <p v-if="view.fingerprint" class="mt-2 break-all font-mono text-xs text-red-600 dark:text-red-300">{{ t('admin.antiDistill.detail.fingerprint') }}: {{ view.fingerprint }}</p>
      </div>

      <div class="rounded-lg border border-gray-100 bg-gray-50 p-4 dark:border-dark-700 dark:bg-dark-800/70" data-test="anti-distill-terminal">
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.detail.deviceId') }}</p>
        <template v-if="view.deviceId">
          <p class="mt-1 break-all font-mono text-sm text-gray-900 dark:text-white" data-test="anti-distill-device-id">{{ view.deviceId }}</p>
          <div v-if="row.action !== 'distill_terminal_block'" class="mt-3 flex flex-wrap gap-2">
            <button v-if="row.user_id" type="button" class="btn btn-secondary btn-sm" :disabled="blocking" data-test="block-terminal-user" @click="blockTerminal(row.user_id)">
              {{ t('admin.antiDistill.detail.blockTerminalUser') }}
            </button>
            <button type="button" class="btn btn-danger btn-sm" :disabled="blocking" data-test="block-terminal-all" @click="blockTerminal(0)">
              {{ t('admin.antiDistill.detail.blockTerminalAll') }}
            </button>
          </div>
        </template>
        <p v-else class="mt-1 text-xs text-gray-400">{{ t('admin.antiDistill.detail.noDeviceId') }}</p>
      </div>

      <div class="rounded-xl border border-gray-100 bg-white p-4 shadow-sm dark:border-dark-700 dark:bg-dark-800">
        <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.table.excerpt') }}</p>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ row.endpoint || '-' }} · {{ row.group_name || '-' }} / {{ row.model || '-' }}</p>
        <pre class="mt-3 max-h-[360px] overflow-auto whitespace-pre-wrap break-words rounded-lg bg-gray-950 p-4 text-sm leading-6 text-gray-100 dark:bg-black/50">{{ row.input_excerpt || '-' }}</pre>
      </div>

      <details class="text-xs text-gray-500 dark:text-gray-400">
        <summary class="cursor-pointer">{{ t('admin.antiDistill.detail.rawDetail') }}</summary>
        <pre class="mt-2 whitespace-pre-wrap break-all font-mono">{{ view.rawDetail || '-' }}</pre>
      </details>
    </div>
    <template #footer>
      <div class="flex justify-end">
        <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.close') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { ContentModerationLog } from '@/api/admin/riskControl'
import { formatDateTime as formatDateTimeValue } from '@/utils/format'
import { antiDistillToneClass, describeAntiDistillLog } from '@/utils/antiDistillLog'

const props = defineProps<{ row: ContentModerationLog | null }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'terminal-blocked'): void }>()
const { t } = useI18n()
const appStore = useAppStore()
const blocking = ref(false)

const view = computed(() => (props.row ? describeAntiDistillLog(props.row, t) : null))

async function blockTerminal(userID: number) {
  const deviceID = view.value?.deviceId
  if (!deviceID || blocking.value) return
  blocking.value = true
  try {
    await adminAPI.antiDistill.addTerminal({ device_id: deviceID, user_id: userID, note: props.row?.request_id || '' })
    appStore.showSuccess(t('admin.antiDistill.detail.terminalBlocked'))
    emit('terminal-blocked')
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.antiDistill.terminals.failed')))
  } finally {
    blocking.value = false
  }
}
</script>
