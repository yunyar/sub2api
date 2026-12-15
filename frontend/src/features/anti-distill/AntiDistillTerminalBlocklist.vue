<template>
  <section class="card space-y-4 p-5" data-test="anti-distill-terminals">
    <div>
      <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.terminals.title') }}</h2>
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.terminals.hint') }}</p>
    </div>
    <div class="grid grid-cols-1 gap-2 md:grid-cols-[2fr_1fr_2fr_auto]">
      <input v-model="deviceInput" class="input font-mono text-sm" :placeholder="t('admin.antiDistill.terminals.deviceIdPlaceholder')" data-test="terminal-device-input" />
      <input v-model="userInput" type="number" min="1" class="input text-sm" :placeholder="t('admin.antiDistill.terminals.userIdPlaceholder')" data-test="terminal-user-input" />
      <input v-model="noteInput" maxlength="200" class="input text-sm" :placeholder="t('admin.antiDistill.terminals.note')" />
      <button type="button" class="btn btn-primary whitespace-nowrap" :disabled="saving" data-test="terminal-add" @click="add">
        {{ t('admin.antiDistill.terminals.add') }}
      </button>
    </div>
    <div class="overflow-x-auto">
      <table class="min-w-full divide-y divide-gray-100 dark:divide-dark-700">
        <thead class="bg-gray-50 dark:bg-dark-900/40">
          <tr class="text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
            <th class="px-4 py-2">{{ t('admin.antiDistill.terminals.deviceId') }}</th>
            <th class="px-4 py-2">{{ t('admin.antiDistill.terminals.userId') }}</th>
            <th class="px-4 py-2">{{ t('admin.antiDistill.terminals.note') }}</th>
            <th class="px-4 py-2">{{ t('admin.antiDistill.terminals.createdAt') }}</th>
            <th class="px-4 py-2"></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-800 dark:bg-dark-800">
          <tr v-if="items.length === 0">
            <td colspan="5" class="px-4 py-6 text-center text-sm text-gray-500 dark:text-gray-400">{{ loading ? t('common.loading') : t('admin.antiDistill.terminals.empty') }}</td>
          </tr>
          <tr v-for="item in items" :key="item.device_id + ':' + item.user_id" data-test="terminal-row">
            <td class="break-all px-4 py-2 font-mono text-xs text-gray-800 dark:text-gray-200">{{ item.device_id }}</td>
            <td class="whitespace-nowrap px-4 py-2 text-sm text-gray-700 dark:text-gray-300">
              {{ item.user_id ? t('admin.antiDistill.terminals.scopeUser', { id: item.user_id }) : t('admin.antiDistill.terminals.scopeAll') }}
            </td>
            <td class="max-w-xs px-4 py-2 text-sm text-gray-500 dark:text-gray-400"><div class="truncate" :title="item.note">{{ item.note || '-' }}</div></td>
            <td class="whitespace-nowrap px-4 py-2 text-sm text-gray-500 dark:text-gray-400">{{ item.created_at ? formatDateTime(item.created_at) : '-' }}</td>
            <td class="whitespace-nowrap px-4 py-2 text-right">
              <button type="button" class="btn btn-secondary btn-sm" :disabled="saving" @click="remove(item)">{{ t('admin.antiDistill.terminals.remove') }}</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AntiDistillTerminalBlock } from '@/api/admin/antiDistill'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'

const { t } = useI18n()
const appStore = useAppStore()

const items = ref<AntiDistillTerminalBlock[]>([])
const loading = ref(false)
const saving = ref(false)
const deviceInput = ref('')
const userInput = ref<number | string>('')
const noteInput = ref('')

async function reload() {
  loading.value = true
  try {
    items.value = await adminAPI.antiDistill.listTerminals()
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.antiDistill.terminals.failed')))
  } finally {
    loading.value = false
  }
}

async function add() {
  const deviceID = deviceInput.value.trim().toLowerCase()
  if (!/^[a-z0-9_.:-]{8,128}$/.test(deviceID)) {
    appStore.showError(t('admin.antiDistill.terminals.invalid'))
    return
  }
  const userID = Number(userInput.value) > 0 ? Math.floor(Number(userInput.value)) : 0
  saving.value = true
  try {
    await adminAPI.antiDistill.addTerminal({ device_id: deviceID, user_id: userID, note: noteInput.value.trim() })
    appStore.showSuccess(t('admin.antiDistill.terminals.added'))
    deviceInput.value = ''
    userInput.value = ''
    noteInput.value = ''
    await reload()
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.antiDistill.terminals.failed')))
  } finally {
    saving.value = false
  }
}

async function remove(item: AntiDistillTerminalBlock) {
  saving.value = true
  try {
    await adminAPI.antiDistill.removeTerminal(item.device_id, item.user_id)
    appStore.showSuccess(t('admin.antiDistill.terminals.removed'))
    await reload()
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.antiDistill.terminals.failed')))
  } finally {
    saving.value = false
  }
}

defineExpose({ reload })
onMounted(reload)
</script>
