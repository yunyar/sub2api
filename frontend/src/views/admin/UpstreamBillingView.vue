<template>
  <AppLayout>
    <div class="mx-auto w-full max-w-7xl space-y-6">
      <div class="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('adminUpstreamBilling.title') }}</h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.description') }}</p>
        </div>
        <button type="button" class="btn btn-primary" :disabled="running" @click="runAll">
          <Icon name="refresh" size="sm" class="mr-1.5" />
          {{ t('adminUpstreamBilling.actions.runAll') }}
        </button>
      </div>

      <div class="flex gap-2 border-b border-gray-200 dark:border-dark-700">
        <button
          v-for="tab in tabs"
          :key="tab"
          type="button"
          class="-mb-px border-b-2 px-4 py-2 text-sm font-medium"
          :class="activeTab === tab ? 'border-primary-600 text-primary-600' : 'border-transparent text-gray-500 hover:text-gray-700 dark:text-dark-400'"
          @click="switchTab(tab)"
        >
          {{ t(`adminUpstreamBilling.tabs.${tab}`) }}
        </button>
      </div>

      <div v-if="activeTab !== 'autoPause'" class="flex flex-wrap items-end gap-3">
        <label class="flex flex-col text-xs text-gray-500 dark:text-dark-400">
          {{ t('adminUpstreamBilling.filters.account') }}
          <input v-model="filters.accountId" type="number" min="1" class="input mt-1 w-32" />
        </label>
        <label class="flex flex-col text-xs text-gray-500 dark:text-dark-400">
          {{ t('adminUpstreamBilling.filters.startDate') }}
          <input v-model="filters.startDate" type="date" class="input mt-1" />
        </label>
        <label class="flex flex-col text-xs text-gray-500 dark:text-dark-400">
          {{ t('adminUpstreamBilling.filters.endDate') }}
          <input v-model="filters.endDate" type="date" class="input mt-1" />
        </label>
        <template v-if="activeTab === 'anomalies'">
          <label class="flex flex-col text-xs text-gray-500 dark:text-dark-400">
            {{ t('adminUpstreamBilling.filters.status') }}
            <select v-model="filters.status" class="input mt-1">
              <option value="">{{ t('adminUpstreamBilling.filters.all') }}</option>
              <option v-for="s in anomalyStatuses" :key="s" :value="s">{{ t(`adminUpstreamBilling.status.${s}`) }}</option>
            </select>
          </label>
          <label class="flex flex-col text-xs text-gray-500 dark:text-dark-400">
            {{ t('adminUpstreamBilling.filters.kind') }}
            <select v-model="filters.kind" class="input mt-1">
              <option value="">{{ t('adminUpstreamBilling.filters.all') }}</option>
              <option v-for="k in anomalyKinds" :key="k" :value="k">{{ t(`adminUpstreamBilling.kind.${k}`) }}</option>
            </select>
          </label>
        </template>
        <label v-else class="flex items-center gap-2 pb-2 text-sm text-gray-600 dark:text-dark-300">
          <input v-model="filters.onlyIssue" type="checkbox" />
          {{ t('adminUpstreamBilling.filters.onlyIssue') }}
        </label>
        <button type="button" class="btn btn-secondary" :disabled="loading" @click="load">
          {{ t('adminUpstreamBilling.filters.search') }}
        </button>
        <button v-if="activeTab === 'anomalies'" type="button" class="btn btn-secondary" @click="exportAnomalies">
          {{ t('adminUpstreamBilling.actions.exportCsv') }}
        </button>
      </div>

      <div v-if="loading" class="flex min-h-48 items-center justify-center">
        <div class="h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"></div>
      </div>

      <!-- 每日对账 -->
      <div v-else-if="activeTab === 'reconcile'" class="overflow-x-auto rounded border border-gray-200 dark:border-dark-700">
        <table class="min-w-full text-sm">
          <thead class="bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-800 dark:text-dark-400">
            <tr>
              <th class="px-3 py-2">{{ t('adminUpstreamBilling.reconcile.date') }}</th>
              <th class="px-3 py-2">{{ t('adminUpstreamBilling.reconcile.account') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.reconcile.upstreamRequests') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.reconcile.localRequests') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.reconcile.upstreamCost') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.reconcile.localCost') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.reconcile.upstreamActual') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.reconcile.rate') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.reconcile.waived') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.reconcile.overcharge') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.reconcile.balance') }}</th>
              <th class="px-3 py-2">{{ t('adminUpstreamBilling.reconcile.status') }}</th>
              <th class="px-3 py-2">{{ t('adminUpstreamBilling.reconcile.message') }}</th>
              <th class="px-3 py-2"></th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-if="reconciliations.length === 0">
              <td colspan="14" class="px-3 py-8 text-center text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.reconcile.empty') }}</td>
            </tr>
            <tr v-for="r in reconciliations" :key="`${r.account_id}-${r.usage_date}`" class="text-gray-800 dark:text-dark-200">
              <td class="whitespace-nowrap px-3 py-2">{{ r.usage_date }}</td>
              <td class="whitespace-nowrap px-3 py-2">#{{ r.account_id }} {{ r.account_name }}</td>
              <td class="px-3 py-2 text-right">{{ r.upstream_requests }}</td>
              <td class="px-3 py-2 text-right" :class="r.request_diff > 0 ? 'text-red-600' : ''">{{ r.local_requests }}</td>
              <td class="px-3 py-2 text-right">{{ money(r.upstream_cost) }}</td>
              <td class="px-3 py-2 text-right" :class="r.cost_diff > 1 ? 'text-red-600' : ''">{{ money(r.local_cost) }}</td>
              <td class="px-3 py-2 text-right">{{ money(r.upstream_actual_cost) }}</td>
              <td class="whitespace-nowrap px-3 py-2 text-right">{{ rate(r.observed_rate) }} / {{ rate(r.expected_rate) }}</td>
              <td class="whitespace-nowrap px-3 py-2 text-right">{{ r.local_waived_requests }} / {{ money(r.local_waived_cost) }}</td>
              <td class="px-3 py-2 text-right font-medium" :class="r.overcharge_estimate > 0 ? 'text-red-600' : ''">{{ money(r.overcharge_estimate) }}</td>
              <td class="px-3 py-2 text-right">{{ r.upstream_balance == null ? '-' : money(r.upstream_balance) }}</td>
              <td class="whitespace-nowrap px-3 py-2"><span class="badge" :class="statusClass(r.status)">{{ t(`adminUpstreamBilling.status.${r.status}`) }}</span></td>
              <td class="min-w-64 px-3 py-2 text-xs text-gray-500 dark:text-dark-400">{{ r.message }}</td>
              <td class="whitespace-nowrap px-3 py-2">
                <button type="button" class="text-xs text-primary-600 hover:underline" :disabled="running" @click="runOne(r.account_id)">
                  {{ t('adminUpstreamBilling.actions.runOne') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 异常台账 -->
      <div v-else-if="activeTab === 'anomalies'" class="space-y-4">
        <div v-if="summary.length" class="rounded border border-gray-200 p-3 dark:border-dark-700">
          <div class="mb-2 text-sm font-medium text-gray-900 dark:text-white">{{ t('adminUpstreamBilling.anomalies.summaryTitle') }}</div>
          <div class="flex flex-wrap gap-3">
            <div v-for="s in summary" :key="s.account_id" class="rounded bg-gray-50 px-3 py-2 text-xs dark:bg-dark-800">
              <div class="font-medium text-gray-800 dark:text-dark-200">#{{ s.account_id }} {{ s.account_name }}</div>
              <div class="text-gray-500 dark:text-dark-400">
                {{ t('adminUpstreamBilling.anomalies.requests') }} {{ s.requests }} ·
                {{ t('adminUpstreamBilling.anomalies.estCost') }} {{ money(s.estimated_upstream_cost) }} ·
                {{ t('adminUpstreamBilling.anomalies.waived') }} {{ money(s.waived_downstream_cost) }}
              </div>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-secondary btn-sm" @click="setStatus('disputed')">{{ t('adminUpstreamBilling.actions.markDisputed') }}</button>
          <button type="button" class="btn btn-secondary btn-sm" @click="setStatus('resolved')">{{ t('adminUpstreamBilling.actions.markResolved') }}</button>
          <button type="button" class="btn btn-secondary btn-sm" @click="setStatus('ignored')">{{ t('adminUpstreamBilling.actions.markIgnored') }}</button>
          <button type="button" class="btn btn-secondary btn-sm" @click="setStatus('open')">{{ t('adminUpstreamBilling.actions.reopen') }}</button>
        </div>

        <div class="overflow-x-auto rounded border border-gray-200 dark:border-dark-700">
          <table class="min-w-full text-sm">
            <thead class="bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-800 dark:text-dark-400">
              <tr>
                <th class="px-3 py-2"><input type="checkbox" :checked="allSelected" @change="toggleAll" /></th>
                <th class="px-3 py-2">{{ t('adminUpstreamBilling.anomalies.time') }}</th>
                <th class="px-3 py-2">{{ t('adminUpstreamBilling.anomalies.account') }}</th>
                <th class="px-3 py-2">{{ t('adminUpstreamBilling.anomalies.request') }}</th>
                <th class="px-3 py-2">{{ t('adminUpstreamBilling.anomalies.model') }}</th>
                <th class="px-3 py-2">{{ t('adminUpstreamBilling.anomalies.kind') }}</th>
                <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.anomalies.tokens') }}</th>
                <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.anomalies.estCost') }}</th>
                <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.anomalies.waived') }}</th>
                <th class="px-3 py-2">{{ t('adminUpstreamBilling.anomalies.status') }}</th>
                <th class="px-3 py-2">{{ t('adminUpstreamBilling.anomalies.detail') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-if="anomalies.length === 0">
                <td colspan="11" class="px-3 py-8 text-center text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.anomalies.empty') }}</td>
              </tr>
              <tr v-for="a in anomalies" :key="a.id" class="text-gray-800 dark:text-dark-200">
                <td class="px-3 py-2"><input v-model="selected" type="checkbox" :value="a.id" /></td>
                <td class="whitespace-nowrap px-3 py-2">{{ formatTime(a.created_at) }}</td>
                <td class="whitespace-nowrap px-3 py-2">#{{ a.account_id }} {{ a.account_name }}</td>
                <td class="px-3 py-2 font-mono text-xs">
                  <div>{{ a.request_id || '-' }}</div>
                  <div class="text-gray-400">{{ a.upstream_request_id || '-' }}</div>
                </td>
                <td class="whitespace-nowrap px-3 py-2">{{ a.model }}</td>
                <td class="px-3 py-2 text-xs">{{ kindLabel(a.kind) }}</td>
                <td class="whitespace-nowrap px-3 py-2 text-right text-xs">
                  {{ a.input_tokens }} / {{ a.output_tokens }} / {{ a.cache_creation_tokens }} / {{ a.cache_read_tokens }}
                </td>
                <td class="px-3 py-2 text-right">{{ a.estimated_upstream_cost == null ? '-' : money(a.estimated_upstream_cost) }}</td>
                <td class="px-3 py-2 text-right">{{ money(a.waived_downstream_cost) }}</td>
                <td class="whitespace-nowrap px-3 py-2"><span class="badge" :class="statusClass(a.status)">{{ t(`adminUpstreamBilling.status.${a.status}`) }}</span></td>
                <td class="max-w-xs truncate px-3 py-2 text-xs text-gray-500 dark:text-dark-400" :title="a.detail">{{ a.note || a.detail }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="pages > 1" class="flex items-center justify-end gap-2 text-sm">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1" @click="goPage(page - 1)">‹</button>
          <span>{{ page }} / {{ pages }} ({{ total }})</span>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="page >= pages" @click="goPage(page + 1)">›</button>
        </div>
      </div>

      <!-- 自动暂停 -->
      <div v-else class="overflow-x-auto rounded border border-gray-200 dark:border-dark-700">
        <table class="min-w-full text-sm">
          <thead class="bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-800 dark:text-dark-400">
            <tr>
              <th class="px-3 py-2">{{ t('adminUpstreamBilling.autoPause.account') }}</th>
              <th class="px-3 py-2">{{ t('adminUpstreamBilling.autoPause.kind') }}</th>
              <th class="px-3 py-2">{{ t('adminUpstreamBilling.autoPause.pausedAt') }}</th>
              <th class="px-3 py-2">{{ t('adminUpstreamBilling.autoPause.nextProbe') }}</th>
              <th class="px-3 py-2 text-right">{{ t('adminUpstreamBilling.autoPause.attempts') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-if="autoPaused.length === 0">
              <td colspan="5" class="px-3 py-8 text-center text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.autoPause.empty') }}</td>
            </tr>
            <tr v-for="p in autoPaused" :key="p.account_id" class="text-gray-800 dark:text-dark-200">
              <td class="px-3 py-2">#{{ p.account_id }}</td>
              <td class="px-3 py-2">{{ p.kind === 'no_available_accounts' ? t('adminUpstreamBilling.autoPause.kindNoAvailable') : t('adminUpstreamBilling.autoPause.kindQuota') }}</td>
              <td class="px-3 py-2">{{ formatTime(p.paused_at) }}</td>
              <td class="px-3 py-2">{{ formatTime(p.next_probe_at) }}</td>
              <td class="px-3 py-2 text-right">{{ p.probe_attempts }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { adminAPI } from '@/api'
import { useAppStore } from '@/stores'
import type {
  AutoPauseProbeStatus,
  UpstreamBillingAnomaly,
  UpstreamBillingAnomalySummary,
  UpstreamBillingReconciliation
} from '@/api/admin/upstreamBilling'

type Tab = 'reconcile' | 'anomalies' | 'autoPause'

const { t } = useI18n()
const appStore = useAppStore()

const tabs: Tab[] = ['reconcile', 'anomalies', 'autoPause']
const anomalyStatuses = ['open', 'disputed', 'resolved', 'ignored']
const anomalyKinds = ['waived_upstream_incomplete', 'waived_client_gone', 'upstream_error_event']

const activeTab = ref<Tab>('reconcile')
const loading = ref(false)
const running = ref(false)

const today = new Date()
const weekAgo = new Date(today.getTime() - 6 * 86400000)
const ymd = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

const filters = reactive({
  accountId: '' as string | number,
  startDate: ymd(weekAgo),
  endDate: ymd(today),
  status: '',
  kind: '',
  onlyIssue: false
})

const reconciliations = ref<UpstreamBillingReconciliation[]>([])
const anomalies = ref<UpstreamBillingAnomaly[]>([])
const summary = ref<UpstreamBillingAnomalySummary[]>([])
const autoPaused = ref<AutoPauseProbeStatus[]>([])
const selected = ref<number[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)
const pageSize = 50

const accountIdParam = () => {
  const n = Number(filters.accountId)
  return Number.isFinite(n) && n > 0 ? n : undefined
}

const allSelected = computed(() => anomalies.value.length > 0 && selected.value.length === anomalies.value.length)

function toggleAll() {
  selected.value = allSelected.value ? [] : anomalies.value.map((a) => a.id)
}

function money(v: number | undefined | null) {
  if (v == null || Number.isNaN(v)) return '-'
  return `$${v.toFixed(4)}`
}

function rate(v: number | undefined | null) {
  return v == null ? '-' : v.toFixed(3)
}

function formatTime(v: string) {
  if (!v) return '-'
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? v : d.toLocaleString()
}

function kindLabel(kind: string) {
  return anomalyKinds.includes(kind) ? t(`adminUpstreamBilling.kind.${kind}`) : kind
}

function statusClass(status: string) {
  switch (status) {
    case 'ok':
    case 'resolved':
      return 'badge-success'
    case 'mismatch':
    case 'rate_mismatch':
    case 'no_local_usage':
    case 'open':
      return 'badge-danger'
    case 'disputed':
    case 'in_progress':
      return 'badge-warning'
    default:
      return 'badge-gray'
  }
}

function errorMessage(err: unknown) {
  return (err as { message?: string })?.message || String(err)
}

async function loadReconcile() {
  reconciliations.value = await adminAPI.upstreamBilling.listReconciliations({
    account_id: accountIdParam(),
    start_date: filters.startDate || undefined,
    end_date: filters.endDate || undefined,
    only_issue: filters.onlyIssue || undefined
  })
}

async function loadAnomalies() {
  const params = {
    account_id: accountIdParam(),
    start_date: filters.startDate || undefined,
    end_date: filters.endDate || undefined,
    status: filters.status || undefined,
    kind: filters.kind || undefined
  }
  const [list, sum] = await Promise.all([
    adminAPI.upstreamBilling.listAnomalies({ ...params, page: page.value, page_size: pageSize }),
    adminAPI.upstreamBilling.summarizeAnomalies(params)
  ])
  anomalies.value = list.items || []
  total.value = list.total || 0
  pages.value = list.pages || 1
  summary.value = sum
  selected.value = []
}

async function load() {
  loading.value = true
  try {
    if (activeTab.value === 'reconcile') await loadReconcile()
    else if (activeTab.value === 'anomalies') await loadAnomalies()
    else autoPaused.value = await adminAPI.upstreamBilling.listAutoPause()
  } catch (err) {
    appStore.showError(errorMessage(err))
  } finally {
    loading.value = false
  }
}

function switchTab(tab: Tab) {
  activeTab.value = tab
  page.value = 1
  void load()
}

function goPage(p: number) {
  page.value = p
  void load()
}

async function runAll() {
  running.value = true
  try {
    const res = await adminAPI.upstreamBilling.runReconcile(undefined, 7)
    appStore.showSuccess(t('adminUpstreamBilling.reconcile.runDone', { count: res.accounts }))
    if (activeTab.value === 'reconcile') await loadReconcile()
  } catch (err) {
    appStore.showError(errorMessage(err))
  } finally {
    running.value = false
  }
}

async function runOne(accountId: number) {
  running.value = true
  try {
    await adminAPI.upstreamBilling.runReconcile(accountId, 7)
    appStore.showSuccess(t('adminUpstreamBilling.reconcile.runDone', { count: 1 }))
    await loadReconcile()
  } catch (err) {
    appStore.showError(errorMessage(err))
  } finally {
    running.value = false
  }
}

async function setStatus(status: string) {
  if (selected.value.length === 0) {
    appStore.showError(t('adminUpstreamBilling.anomalies.selectFirst'))
    return
  }
  try {
    const res = await adminAPI.upstreamBilling.updateAnomalyStatus(selected.value, status)
    appStore.showSuccess(t('adminUpstreamBilling.anomalies.updated', { count: res.updated }))
    await loadAnomalies()
  } catch (err) {
    appStore.showError(errorMessage(err))
  }
}

function csvCell(v: unknown) {
  const s = v == null ? '' : String(v)
  return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

function exportAnomalies() {
  const header = ['id', 'created_at', 'account_id', 'account_name', 'request_id', 'upstream_request_id', 'model', 'kind', 'input_tokens', 'output_tokens', 'cache_creation_tokens', 'cache_read_tokens', 'estimated_upstream_cost', 'waived_downstream_cost', 'status', 'detail']
  const rows = anomalies.value.map((a) => [a.id, a.created_at, a.account_id, a.account_name, a.request_id, a.upstream_request_id, a.model, a.kind, a.input_tokens, a.output_tokens, a.cache_creation_tokens, a.cache_read_tokens, a.estimated_upstream_cost, a.waived_downstream_cost, a.status, a.detail])
  const csv = '﻿' + [header, ...rows].map((r) => r.map(csvCell).join(',')).join('\n')
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url
  link.download = `upstream-billing-anomalies-${filters.startDate}-${filters.endDate}.csv`
  link.click()
  URL.revokeObjectURL(url)
}

onMounted(load)
</script>
