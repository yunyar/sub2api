<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
        <div>
          <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('admin.requestContent.title') }}</h1>
          <p class="mt-1 max-w-3xl text-sm text-gray-500 dark:text-gray-400">{{ t('admin.requestContent.description') }}</p>
        </div>
        <button type="button" class="btn btn-secondary inline-flex items-center gap-2" :disabled="loading" @click="loadStatus">
          <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
          {{ t('admin.requestContent.refresh') }}
        </button>
      </div>

      <div class="grid gap-6 xl:grid-cols-2">
        <section class="card space-y-4 p-5">
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.requestContent.settings') }}</h2>
          <label class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
            <span>{{ t('admin.requestContent.enabled') }}</span>
            <Toggle v-model="form.enabled" />
          </label>
          <div>
            <label class="input-label">{{ t('admin.requestContent.quotaGb') }}</label>
            <input v-model.number="form.quota_gb" type="number" min="1" max="10240" step="1" class="input" data-test="quota-input" />
            <p class="input-hint">{{ t('admin.requestContent.quotaHint') }}</p>
          </div>
          <div class="space-y-3 border-t border-gray-100 pt-4 dark:border-dark-700" data-test="refused-settings">
            <label class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
              <span>{{ t('admin.requestContent.refusedEnabled') }}</span>
              <Toggle v-model="form.refused_enabled" />
            </label>
            <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div>
                <label class="input-label">{{ t('admin.requestContent.refusedQuotaGb') }}</label>
                <input v-model.number="form.refused_quota_gb" type="number" min="1" max="10240" class="input" />
              </div>
              <div>
                <label class="input-label">{{ t('admin.requestContent.refusedDays') }}</label>
                <input v-model.number="form.refused_days" type="number" min="1" max="3650" class="input" data-test="refused-days" />
              </div>
            </div>
            <p class="input-hint">{{ t('admin.requestContent.refusedHint') }}</p>
            <p v-if="status" class="text-sm text-gray-600 dark:text-gray-400" data-test="refused-usage">{{ t('admin.requestContent.refusedUsed') }}：{{ formatBytes(status.refused_used_bytes) }} / {{ formatBytes(status.refused_quota_bytes) }}</p>
          </div>
          <div v-if="status">
            <div class="mb-1 flex justify-between text-sm text-gray-600 dark:text-gray-400">
              <span>{{ t('admin.requestContent.used') }}</span>
              <span data-test="usage-text">{{ formatBytes(status.used_bytes) }} / {{ formatBytes(status.quota_bytes) }}</span>
            </div>
            <div class="h-2 overflow-hidden rounded bg-gray-100 dark:bg-dark-700">
              <div class="h-full bg-primary-500" :style="{ width: usagePercent + '%' }"></div>
            </div>
            <div class="mt-3 grid grid-cols-3 gap-3 text-sm text-gray-600 dark:text-gray-400">
              <div>{{ t('admin.requestContent.written') }}<div class="text-base font-semibold text-gray-900 dark:text-white">{{ status.written }}</div></div>
              <div>{{ t('admin.requestContent.dropped') }}<div class="text-base font-semibold text-gray-900 dark:text-white">{{ status.dropped }}</div></div>
              <div>{{ t('admin.requestContent.queued') }}<div class="text-base font-semibold text-gray-900 dark:text-white">{{ status.queued }}</div></div>
            </div>
          </div>
          <button type="button" class="btn btn-primary" :disabled="saving" data-test="save" @click="save">{{ t('admin.requestContent.save') }}</button>
        </section>

        <section class="card p-5">
          <h2 class="mb-3 text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.requestContent.days') }}</h2>
          <div class="max-h-80 overflow-y-auto">
            <table class="min-w-full text-sm">
              <thead class="text-left text-xs text-gray-500 dark:text-gray-400">
                <tr>
                  <th class="py-2">{{ t('admin.requestContent.day') }}</th>
                  <th class="py-2">{{ t('admin.requestContent.size') }}</th>
                  <th class="py-2">{{ t('admin.requestContent.files') }}</th>
                  <th class="py-2">{{ t('admin.requestContent.pending') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 text-gray-700 dark:divide-dark-700 dark:text-gray-300">
                <tr v-if="days.length === 0"><td colspan="4" class="py-6 text-center text-gray-500">{{ t('admin.requestContent.noDays') }}</td></tr>
                <tr v-for="d in days" :key="d.date" class="cursor-pointer hover:bg-gray-50 dark:hover:bg-dark-700/60" @click="query.date = d.date">
                  <td class="py-2 font-mono">{{ d.date }}</td>
                  <td class="py-2">{{ formatBytes(d.bytes) }}</td>
                  <td class="py-2">{{ d.files }}</td>
                  <td class="py-2">{{ d.uncompressed }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>

      <section class="card space-y-4 p-5">
        <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.requestContent.search') }}</h2>
        <div class="grid gap-3 md:grid-cols-6">
          <div>
            <label class="input-label">{{ t('admin.requestContent.date') }}</label>
            <input v-model="query.date" type="date" class="input" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.requestContent.hour') }}</label>
            <select v-model="query.hour" class="input">
              <option value="">{{ t('admin.requestContent.allDay') }}</option>
              <option v-for="h in 24" :key="h" :value="h - 1">{{ String(h - 1).padStart(2, '0') }}:00</option>
            </select>
          </div>
          <div>
            <label class="input-label">{{ t('admin.requestContent.userId') }}</label>
            <input v-model.number="query.user_id" type="number" min="1" class="input" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.requestContent.requestId') }}</label>
            <input v-model.trim="query.request_id" class="input font-mono" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.requestContent.keyword') }}</label>
            <input v-model.trim="query.keyword" class="input" @keyup.enter="runSearch" />
          </div>
          <div class="flex items-end">
            <button type="button" class="btn btn-primary w-full" :disabled="searching || !query.date" data-test="search" @click="runSearch">{{ t('admin.requestContent.searchBtn') }}</button>
          </div>
        </div>
        <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
          <input v-model="query.refused" type="checkbox" data-test="refused-only" @change="onRefusedChange" />
          {{ t('admin.requestContent.refusedOnly') }}
        </label>
        <p class="input-hint">{{ t('admin.requestContent.searchHint') }}</p>
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-100 dark:divide-dark-700">
            <thead class="bg-gray-50 dark:bg-dark-900/40">
              <tr class="text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                <th class="px-4 py-3">{{ t('admin.requestContent.time') }}</th>
                <th class="px-4 py-3">{{ t('admin.requestContent.user') }}</th>
                <th class="px-4 py-3">{{ t('admin.requestContent.model') }}</th>
                <th class="px-4 py-3">{{ t('admin.requestContent.excerpt') }}</th>
                <th class="px-4 py-3">{{ t('admin.requestContent.bytes') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-800 dark:bg-dark-800">
              <tr v-if="results.length === 0">
                <td colspan="5" class="px-4 py-10 text-center text-sm text-gray-500 dark:text-gray-400">{{ searching ? t('common.loading') : t('admin.requestContent.empty') }}</td>
              </tr>
              <tr v-for="row in results" :key="row.request_id + row.t" data-test="result-row" class="cursor-pointer hover:bg-gray-50 dark:hover:bg-dark-700/60" @click="openDetail(row)">
                <td class="whitespace-nowrap px-4 py-3 text-sm text-gray-700 dark:text-gray-300">
                  <div>{{ formatDateTime(row.t) }}</div>
                  <div class="font-mono text-xs text-gray-400">{{ row.request_id || '-' }}</div>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-sm text-gray-700 dark:text-gray-300">
                  <div>{{ row.user_email || row.user_id }}</div>
                  <div class="text-xs text-gray-400">{{ row.api_key_name || '-' }} · {{ row.group_name || '-' }}</div>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-sm text-gray-700 dark:text-gray-300">{{ row.model || '-' }}</td>
                <td class="max-w-md px-4 py-3 text-sm text-gray-500 dark:text-gray-400"><div class="line-clamp-2">{{ row.excerpt || '-' }}</div><div v-if="row.refusal_category" class="text-xs text-rose-600 dark:text-rose-400">{{ row.refusal_category }}</div></td>
                <td class="whitespace-nowrap px-4 py-3 text-sm text-gray-700 dark:text-gray-300">{{ formatBytes(row.body_bytes) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>

    <BaseDialog :show="detail !== null" :title="t('admin.requestContent.detailTitle')" width="wide" @close="detail = null">
      <div v-if="detail" class="space-y-3 text-sm">
        <div class="grid gap-2 text-gray-600 dark:text-gray-400 md:grid-cols-2">
          <div>{{ t('admin.requestContent.time') }}：{{ formatDateTime(detail.t) }}</div>
          <div class="font-mono">{{ t('admin.requestContent.requestId') }}：{{ detail.request_id }}</div>
          <div>{{ t('admin.requestContent.user') }}：{{ detail.user_email || detail.user_id }} · {{ detail.api_key_name || '-' }} · {{ detail.group_name || '-' }}</div>
          <div>{{ t('admin.requestContent.model') }}：{{ detail.model || '-' }} · {{ detail.endpoint || '-' }}</div>
        </div>
        <p v-if="detail.refusal_category || detail.refusal_message" class="text-rose-600 dark:text-rose-400" data-test="refusal-reason">{{ t('admin.requestContent.refusalReason') }}：{{ detail.refusal_status || '-' }} · {{ detail.refusal_category || '-' }} · {{ detail.refusal_message || '-' }}</p>
        <p v-if="detail.truncated" class="text-amber-600">{{ t('admin.requestContent.truncated', { size: formatBytes(detail.body_bytes) }) }}</p>
        <div class="flex justify-end">
          <button type="button" class="btn btn-secondary btn-sm" @click="copyBody">{{ t('admin.requestContent.copy') }}</button>
        </div>
        <pre class="max-h-[60vh] overflow-auto whitespace-pre-wrap break-all rounded bg-gray-50 p-3 font-mono text-xs dark:bg-dark-900" data-test="detail-body">{{ prettyBody }}</pre>
      </div>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import { adminAPI } from '@/api/admin'
import type { RequestContentQuery, RequestContentRecord, RequestContentStatus } from '@/api/admin/requestContent'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatBytes, formatDateTime as formatDateTimeValue } from '@/utils/format'

const { t } = useI18n()
const appStore = useAppStore()

const status = ref<RequestContentStatus | null>(null)
const form = reactive({ enabled: true, quota_gb: 10, refused_enabled: true, refused_quota_gb: 5, refused_days: 365 })
const loading = ref(false)
const saving = ref(false)
const searching = ref(false)
const results = ref<RequestContentRecord[]>([])
const detail = ref<RequestContentRecord | null>(null)

const now = new Date()
const pad = (n: number) => String(n).padStart(2, '0')
const query = reactive<RequestContentQuery>({
  date: `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`,
  hour: now.getHours(),
  user_id: '',
  request_id: '',
  keyword: '',
  refused: false,
})

const days = computed(() => status.value?.days || [])
const usagePercent = computed(() => {
  const s = status.value
  if (!s || !s.quota_bytes) return 0
  return Math.min(100, Math.round((s.used_bytes / s.quota_bytes) * 100))
})
const prettyBody = computed(() => {
  const body = detail.value?.body || ''
  if (detail.value?.truncated) return body
  try {
    return JSON.stringify(JSON.parse(body), null, 2)
  } catch {
    return body
  }
})

function formatDateTime(value: string): string {
  return formatDateTimeValue(value) || value
}

async function loadStatus() {
  loading.value = true
  try {
    status.value = await adminAPI.requestContent.getStatus()
    form.enabled = status.value.config.enabled
    form.quota_gb = status.value.config.quota_gb
    form.refused_enabled = status.value.config.refused_enabled
    form.refused_quota_gb = status.value.config.refused_quota_gb
    form.refused_days = status.value.config.refused_days
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.requestContent.loadFailed')))
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  try {
    await adminAPI.requestContent.updateConfig({
      enabled: form.enabled,
      quota_gb: Number(form.quota_gb) || 10,
      refused_enabled: form.refused_enabled,
      refused_quota_gb: Number(form.refused_quota_gb) || 5,
      refused_days: Number(form.refused_days) || 365,
    })
    appStore.showSuccess(t('admin.requestContent.saved'))
    await loadStatus()
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.requestContent.saveFailed')))
  } finally {
    saving.value = false
  }
}

// 拒答请求很少，默认查整天；切换后清空旧结果，避免详情查错目录。
function onRefusedChange() {
  results.value = []
  if (query.refused) query.hour = ''
}

async function runSearch() {
  if (!query.date) return
  searching.value = true
  try {
    results.value = await adminAPI.requestContent.search({ ...query })
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.requestContent.loadFailed')))
  } finally {
    searching.value = false
  }
}

async function openDetail(row: RequestContentRecord) {
  try {
    // 用检索时的日期/小时定位文件（文件按服务器写入时间分小时）
    detail.value = await adminAPI.requestContent.detail({ date: query.date, hour: query.hour, request_id: row.request_id, refused: query.refused })
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.requestContent.loadFailed')))
  }
}

async function copyBody() {
  try {
    await navigator.clipboard.writeText(detail.value?.body || '')
    appStore.showSuccess(t('admin.requestContent.copied'))
  } catch {
    /* 剪贴板不可用时忽略 */
  }
}

onMounted(loadStatus)
</script>
