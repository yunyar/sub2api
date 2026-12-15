<template>
  <AppLayout>
    <div class="space-y-6">
      <div>
        <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('riskRequests.title') }}</h1>
        <p class="mt-1 max-w-3xl text-sm text-gray-500 dark:text-gray-400">{{ t('riskRequests.description') }}</p>
      </div>

      <section class="card space-y-4 p-5">
        <div class="grid gap-3 md:grid-cols-5">
          <div>
            <label class="input-label">{{ t('riskRequests.since') }}</label>
            <input v-model="query.since" type="date" class="input" />
          </div>
          <div>
            <label class="input-label">{{ t('riskRequests.until') }}</label>
            <input v-model="query.until" type="date" class="input" />
          </div>
          <div class="md:col-span-2">
            <label class="input-label">{{ t('riskRequests.search') }}</label>
            <input v-model.trim="query.q" class="input" :placeholder="t('riskRequests.searchPlaceholder')" @keyup.enter="load(1)" />
          </div>
          <div class="flex items-end gap-2">
            <button type="button" class="btn btn-primary flex-1" :disabled="loading" data-test="risk-search" @click="load(1)">{{ t('riskRequests.searchBtn') }}</button>
            <button type="button" class="btn btn-secondary flex-1" :disabled="exporting" data-test="risk-export" @click="exportCSV">{{ t('riskRequests.export') }}</button>
          </div>
        </div>
        <p class="input-hint">{{ t('riskRequests.apiHint') }}</p>

        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-100 dark:divide-dark-700" data-test="risk-table">
            <thead class="bg-gray-50 dark:bg-dark-900/40">
              <tr class="text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                <th class="px-4 py-3">{{ t('riskRequests.time') }}</th>
                <th class="px-4 py-3">{{ t('riskRequests.kind') }}</th>
                <th class="px-4 py-3">{{ t('riskRequests.score') }}</th>
                <th class="px-4 py-3">{{ t('riskRequests.reason') }}</th>
                <th class="px-4 py-3">{{ t('riskRequests.key') }}</th>
                <th class="px-4 py-3">{{ t('riskRequests.excerpt') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-800 dark:bg-dark-800">
              <tr v-if="items.length === 0">
                <td colspan="6" class="px-4 py-10 text-center text-sm text-gray-500 dark:text-gray-400">{{ loading ? t('common.loading') : t('riskRequests.empty') }}</td>
              </tr>
              <tr v-for="row in items" :key="row.request_id + row.created_at + row.action">
                <td class="whitespace-nowrap px-4 py-3 text-sm text-gray-700 dark:text-gray-300">
                  <div>{{ formatDateTime(row.created_at) }}</div>
                  <div class="font-mono text-xs text-gray-400">{{ row.request_id || '-' }}</div>
                </td>
                <td class="whitespace-nowrap px-4 py-3">
                  <span class="inline-flex rounded-md px-2 py-1 text-xs font-medium" :class="kindClass(row.kind)">{{ t(`riskRequests.kinds.${row.kind}`) }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-sm font-semibold text-gray-900 dark:text-white">{{ row.score }}</td>
                <td class="max-w-sm px-4 py-3 text-sm text-gray-700 dark:text-gray-300">{{ row.reason }}</td>
                <td class="whitespace-nowrap px-4 py-3 text-sm text-gray-500 dark:text-gray-400">
                  <div>{{ row.api_key_name || '-' }}</div>
                  <div class="text-xs">{{ row.model || '-' }}</div>
                  <div v-if="row.device_id" class="font-mono text-xs text-gray-400" :title="row.device_id" data-test="risk-device">{{ t('riskRequests.device') }} {{ row.device_id.slice(0, 12) }}</div>
                </td>
                <td class="max-w-md px-4 py-3 text-sm text-gray-500 dark:text-gray-400"><div class="line-clamp-2" :title="row.excerpt">{{ row.excerpt || '-' }}</div></td>
              </tr>
            </tbody>
          </table>
        </div>
        <Pagination v-if="total > 0" :page="page" :total="total" :page-size="pageSize" @update:page="load" @update:pageSize="onPageSize" />
      </section>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { reactive, ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import { fetchAllRiskRequests, listRiskRequests, riskRequestsToCSV, type RiskRequest } from '@/api/riskRequests'
import { saveBlob } from '@/api/batchImage'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime as formatDateTimeValue } from '@/utils/format'

const { t } = useI18n()
const appStore = useAppStore()

const items = ref<RiskRequest[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const exporting = ref(false)
const query = reactive({ since: '', until: '', q: '' })

function formatDateTime(value: string): string {
  return formatDateTimeValue(value) || value
}

function kindClass(kind: string): string {
  if (kind === 'blocked' || kind === 'upstream_refused') return 'bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300'
  return 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
}

function params() {
  // until 取当天结束，便于按日期筛选
  return { since: query.since, until: query.until ? `${query.until} 23:59:59` : '', q: query.q }
}

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await listRiskRequests({ ...params(), page: p, page_size: pageSize.value })
    items.value = res.items || []
    total.value = res.total || 0
    page.value = res.page || p
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('riskRequests.loadFailed')))
  } finally {
    loading.value = false
  }
}

function onPageSize(size: number) {
  pageSize.value = size
  void load(1)
}

async function exportCSV() {
  exporting.value = true
  try {
    const all = await fetchAllRiskRequests(params())
    saveBlob(new Blob([riskRequestsToCSV(all)], { type: 'text/csv;charset=utf-8' }), 'risk-requests.csv')
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('riskRequests.loadFailed')))
  } finally {
    exporting.value = false
  }
}

onMounted(() => load(1))
</script>
