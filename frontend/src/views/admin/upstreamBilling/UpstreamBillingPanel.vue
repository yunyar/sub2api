<template>
  <div class="mx-auto w-full min-w-0 max-w-7xl">
    <div v-show="!shareOpen" class="space-y-6">
    <header class="flex flex-wrap items-center justify-between gap-4">
      <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('adminUpstreamBilling.title') }}</h1>
      <div class="flex flex-wrap items-center gap-2">
        <div class="inline-flex rounded-lg bg-gray-100 p-1 dark:bg-dark-800">
          <button
            v-for="r in ranges"
            :key="r.days"
            type="button"
            :aria-pressed="rangeDays === r.days"
            class="rounded-md px-3 py-1.5 text-sm font-medium transition"
            :class="rangeDays === r.days ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white' : 'text-gray-500 hover:text-gray-700 dark:text-dark-400 dark:hover:text-dark-200'"
            @click="setRange(r.days)"
          >
            {{ t(r.label) }}
          </button>
        </div>
        <button type="button" class="btn btn-secondary" @click="openPolicy">
          <Icon name="edit" size="sm" class="mr-1.5" />
          {{ t('adminUpstreamBilling.policy.title') }}
        </button>
        <button type="button" class="btn btn-primary" :disabled="running" @click="runAll">
          <Icon name="refresh" size="sm" class="mr-1.5" :class="running && 'animate-spin'" />
          {{ running ? t('adminUpstreamBilling.running') : t('adminUpstreamBilling.runNow') }}
        </button>
      </div>
    </header>

    <section class="grid grid-cols-2 border-y border-gray-200 dark:border-dark-700 lg:grid-cols-4">
      <div
        v-for="s in stats"
        :key="s.key"
        class="min-w-0 px-3 py-3 sm:px-5"
      >
        <p class="text-sm font-medium text-gray-500 dark:text-dark-400">{{ s.label }}</p>
        <p class="mt-1 break-words text-xl font-semibold tabular-nums sm:text-2xl" :class="s.valueClass">{{ s.value }}</p>
        <p class="mt-1.5 text-xs text-gray-400 dark:text-dark-500">{{ s.hint }}</p>
      </div>
    </section>

    <div class="flex items-center gap-5 border-b border-gray-200 dark:border-dark-700">
      <button
        v-for="view in views"
        :key="view"
        type="button"
        :aria-pressed="activeView === view"
        class="border-b-2 px-1 pb-2 text-sm font-medium"
        :class="activeView === view ? 'border-primary-600 text-primary-700 dark:text-primary-300' : 'border-transparent text-gray-500 dark:text-dark-400'"
        @click="activeView = view"
      >
        {{ t(`adminUpstreamBilling.views.${view}`) }}
      </button>
    </div>
    <p v-if="overviewFailed" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('adminUpstreamBilling.loadFailed') }}</p>

    <section v-if="activeView === 'accounts' && paused.length" class="border-l-2 border-amber-400 bg-amber-50 px-4 py-3 dark:bg-amber-500/10">
      <div class="flex items-center gap-2 text-sm font-semibold text-amber-800 dark:text-amber-300">
        {{ t('adminUpstreamBilling.paused.title') }}
      </div>
      <ul class="mt-3 grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        <li v-for="p in paused" :key="p.account_id" class="min-w-0 break-words text-sm">
          <div class="font-medium text-gray-900 dark:text-white">{{ accountName(p.account_id) }}</div>
          <div class="mt-0.5 text-xs text-amber-700 dark:text-amber-300">
            {{ p.kind === 'no_available_accounts' ? t('adminUpstreamBilling.paused.noAvailable') : t('adminUpstreamBilling.paused.quota') }}
          </div>
          <div class="mt-1.5 flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-gray-500 dark:text-dark-400">
            <span>{{ t('adminUpstreamBilling.paused.since', { time: shortTime(p.paused_at) }) }}</span>
            <span>{{ t('adminUpstreamBilling.paused.nextProbe', { time: shortTime(p.next_probe_at) }) }}</span>
            <span>{{ t('adminUpstreamBilling.paused.attempts', { count: p.probe_attempts }) }}</span>
          </div>
        </li>
      </ul>
    </section>

    <section v-if="activeView === 'accounts'" class="space-y-3">
      <div class="flex flex-wrap items-baseline justify-between gap-2">
        <p class="text-xs text-gray-400 dark:text-dark-500">
          {{ lastChecked ? t('adminUpstreamBilling.lastChecked', { time: shortTime(lastChecked) }) : t('adminUpstreamBilling.neverChecked') }}
        </p>
      </div>

      <div v-if="loading && accounts.length === 0" class="space-y-2" aria-busy="true">
        <div v-for="i in 3" :key="i" class="h-12 animate-pulse rounded-md bg-gray-100 dark:bg-dark-800"></div>
      </div>

      <div v-else-if="!overviewFailed && accounts.length === 0" class="flex flex-col items-center px-6 py-12 text-center">
        <div class="flex h-14 w-14 items-center justify-center rounded-2xl bg-gray-100 dark:bg-dark-700">
          <Icon name="chart" size="lg" class="text-gray-400" />
        </div>
        <p class="mt-4 font-medium text-gray-900 dark:text-white">{{ t('adminUpstreamBilling.accounts.empty') }}</p>
        <p class="mt-1 max-w-md text-sm text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.emptyHint') }}</p>
      </div>

      <div v-else-if="accounts.length" class="grid min-w-0 gap-3 lg:grid-cols-2">
        <article v-for="a in accounts" :key="a.accountId" class="min-w-0 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <h3 class="break-words text-base font-semibold text-gray-900 dark:text-white">{{ a.name }}</h3>
              <p class="mt-0.5 text-xs text-gray-400 dark:text-dark-500">
                #{{ a.accountId }}
                <template v-if="a.balance != null"> · {{ t('adminUpstreamBilling.accounts.balance') }} {{ formatMoney(a.balance) }}</template>
              </p>
            </div>
            <span class="inline-flex shrink-0 items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium" :class="verdictStyle(a.verdict).pill">
              <span class="h-1.5 w-1.5 rounded-full" :class="verdictStyle(a.verdict).dot"></span>
              {{ t(`adminUpstreamBilling.verdict.${a.verdict}`) }}
            </span>
          </div>

          <div class="mt-4 grid grid-cols-3 gap-2 border-y border-gray-100 py-3 dark:border-dark-700">
            <div class="min-w-0">
              <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.charged') }}</p>
              <p class="mt-1 break-words font-semibold tabular-nums text-gray-900 dark:text-white">{{ formatMoney(a.charged) }}</p>
            </div>
            <div class="min-w-0">
              <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.shouldPay') }}</p>
              <p class="mt-1 break-words font-semibold tabular-nums text-gray-900 dark:text-white">{{ formatMoney(a.shouldPay) }}</p>
            </div>
            <div class="min-w-0">
              <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.diff') }}</p>
              <p class="mt-1 break-words font-semibold tabular-nums text-gray-900 dark:text-white">{{ signedMoney(a.shouldPay == null || a.charged == null ? null : a.charged - a.shouldPay) }}</p>
            </div>
          </div>

          <dl class="mt-3 space-y-2 text-sm">
            <div class="flex flex-wrap items-center justify-between gap-x-3">
              <dt class="text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.requests') }}</dt>
              <dd class="tabular-nums text-gray-800 dark:text-dark-200">
                {{ t('adminUpstreamBilling.accounts.upstream') }} {{ a.upstreamRequests.toLocaleString() }}
                <span class="mx-1 text-gray-300 dark:text-dark-600">/</span>
                {{ t('adminUpstreamBilling.accounts.ours') }} {{ a.localRequests.toLocaleString() }}
              </dd>
            </div>
            <div class="flex flex-wrap items-center justify-between gap-x-3">
              <dt class="text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.rate') }}</dt>
              <dd class="tabular-nums" :class="rateMismatch(a) ? 'font-medium text-amber-600 dark:text-amber-400' : 'text-gray-800 dark:text-dark-200'">
                {{ t('adminUpstreamBilling.accounts.actual') }} {{ fmtRate(a.observedRate) }}
                <span class="mx-1 text-gray-300 dark:text-dark-600">/</span>
                {{ t('adminUpstreamBilling.accounts.agreed') }} {{ fmtRate(a.expectedRate) }}
              </dd>
            </div>
          </dl>

          <p v-if="a.waivedRequests > 0" class="mt-3 rounded-lg bg-sky-50 px-3 py-2 text-xs leading-relaxed text-sky-700 dark:bg-sky-500/10 dark:text-sky-300">
            {{ t('adminUpstreamBilling.accounts.waivedNote', { count: a.waivedRequests }) }}
          </p>

          <div class="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-gray-100 pt-3 dark:border-dark-700">
            <button type="button" class="inline-flex items-center gap-1 text-sm font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400" :aria-expanded="expanded.has(a.accountId)" @click="toggleExpanded(a.accountId)">
              {{ expanded.has(a.accountId) ? t('adminUpstreamBilling.accounts.hideDetail') : t('adminUpstreamBilling.accounts.showDetail') }}
              <Icon name="chevronDown" size="sm" class="transition" :class="expanded.has(a.accountId) && 'rotate-180'" />
            </button>
            <button type="button" class="btn btn-ghost btn-sm" :disabled="running" @click="runOne(a.accountId)">
              <Icon name="refresh" size="xs" class="mr-1" />
              {{ t('adminUpstreamBilling.accounts.recheck') }}
            </button>
          </div>

          <div v-if="expanded.has(a.accountId)" class="mt-3 overflow-x-auto">
            <table class="w-full text-sm">
              <thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-900/40 dark:text-dark-400">
                <tr>
                  <th class="px-3 py-2 text-left font-medium">{{ t('adminUpstreamBilling.accounts.date') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('adminUpstreamBilling.accounts.charged') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('adminUpstreamBilling.accounts.shouldPay') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('adminUpstreamBilling.accounts.diff') }}</th>
                  <th class="px-3 py-2 text-left font-medium">{{ t('adminUpstreamBilling.accounts.conclusion') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
                <tr v-for="d in a.days" :key="d.date" class="align-top">
                  <td class="whitespace-nowrap px-3 py-2 tabular-nums text-gray-700 dark:text-dark-300">{{ d.date.slice(5) }}</td>
                  <td class="whitespace-nowrap px-3 py-2 text-right tabular-nums">{{ formatMoney(d.charged) }}</td>
                  <td class="whitespace-nowrap px-3 py-2 text-right tabular-nums">{{ formatMoney(d.shouldPay) }}</td>
                  <td class="whitespace-nowrap px-3 py-2 text-right tabular-nums">{{ signedMoney(d.diff) }}</td>
                  <td class="px-3 py-2">
                    <span class="inline-flex items-center gap-1.5 text-xs font-medium" :class="verdictStyle(d.verdict).text">
                      <span class="h-1.5 w-1.5 rounded-full" :class="verdictStyle(d.verdict).dot"></span>
                      {{ t(`adminUpstreamBilling.verdict.${d.verdict}`) }}
                    </span>
                    <p v-if="d.verdict !== 'ok' && d.message" class="mt-0.5 text-xs leading-snug text-gray-500 dark:text-dark-400">{{ d.message }}</p>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </article>
      </div>
    </section>

    <section v-else class="min-w-0 space-y-4">

      <div class="card overflow-hidden">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-5 py-3 dark:border-dark-700">
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="f in statusFilters"
              :key="f"
              type="button"
              class="inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-sm transition"
              :class="statusFilter === f ? 'bg-gray-900 text-white dark:bg-white dark:text-gray-900' : 'text-gray-600 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-700'"
              @click="setStatusFilter(f)"
            >
              {{ t(`adminUpstreamBilling.filter.${f}`) }}
              <span v-if="statusCounts[f] != null" class="rounded-full px-1.5 text-xs tabular-nums" :class="statusFilter === f ? 'bg-white/20' : 'bg-gray-100 dark:bg-dark-700'">{{ statusCounts[f] }}</span>
            </button>
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-5 py-3 dark:border-dark-700">
          <div class="flex max-w-full flex-wrap items-center gap-2">
            <select v-model="accountFilter" class="input h-9 w-48 max-w-full py-1 text-sm" :aria-label="t('adminUpstreamBilling.anomalies.account')" @change="reloadAnomalies">
              <option :value="0">{{ t('adminUpstreamBilling.anomalies.allAccounts') }}</option>
              <option v-for="o in accountOptions" :key="o.id" :value="o.id">{{ o.name }}</option>
            </select>
            <select v-model="kindFilter" class="input h-9 w-48 max-w-full py-1 text-sm" :aria-label="t('adminUpstreamBilling.anomalies.what')" @change="reloadAnomalies">
              <option value="">{{ t('adminUpstreamBilling.anomalies.allKinds') }}</option>
              <option v-for="kind in anomalyKinds" :key="kind" :value="kind">{{ kindLabel(kind) }}</option>
            </select>
            <form class="flex max-w-full items-center gap-2" @submit.prevent="applyUserFilter">
              <input v-model.trim="userFilterInput" class="input h-9 min-w-0 w-32 py-1 text-sm" inputmode="numeric" pattern="[1-9][0-9]*" :aria-label="t('adminUpstreamBilling.anomalies.userId')" :placeholder="t('adminUpstreamBilling.anomalies.userId')" />
              <button class="btn btn-secondary btn-sm h-9" type="submit">{{ t('adminUpstreamBilling.anomalies.filterUser') }}</button>
            </form>
          </div>
          <div class="flex max-w-full flex-wrap items-center gap-2">
            <button type="button" class="btn btn-secondary btn-sm h-9" :disabled="anomaliesLoading || anomalies.length === 0" @click="openShare">
              <Icon name="eye" size="xs" class="mr-1" />
              {{ t('adminUpstreamBilling.share.title') }}
            </button>
            <button type="button" class="btn btn-secondary btn-sm h-9" :disabled="anomaliesLoading || anomalies.length === 0" @click="exportCsv">
              <Icon name="download" size="xs" class="mr-1" />
              {{ t('adminUpstreamBilling.anomalies.exportCsv') }}
            </button>
          </div>
        </div>

        <div v-if="selected.length" class="flex flex-wrap items-center gap-2 bg-primary-50 px-5 py-2.5 text-sm dark:bg-primary-500/10">
          <span class="font-medium text-primary-700 dark:text-primary-300">{{ t('adminUpstreamBilling.anomalies.selected', { count: selected.length }) }}</span>
          <button type="button" class="btn btn-secondary btn-sm" @click="openHandling()">
            {{ t('adminUpstreamBilling.handling.batch') }}
          </button>
          <button type="button" class="ml-auto text-gray-500 hover:text-gray-700 dark:text-dark-400" @click="selected = []">{{ t('adminUpstreamBilling.anomalies.clear') }}</button>
        </div>

        <div v-if="anomaliesLoading" class="space-y-2 p-5">
          <div v-for="i in 4" :key="i" class="h-10 animate-pulse rounded-lg bg-gray-50 dark:bg-dark-800"></div>
        </div>

        <p v-else-if="anomaliesFailed" role="alert" class="p-5 text-sm text-red-600 dark:text-red-400">{{ t('adminUpstreamBilling.loadFailed') }}</p>
        <div v-else-if="anomalies.length === 0" class="flex flex-col items-center px-6 py-14 text-center">
          <div class="flex h-12 w-12 items-center justify-center rounded-full bg-emerald-50 dark:bg-emerald-500/10">
            <Icon name="check" size="md" class="text-emerald-500" />
          </div>
          <p class="mt-3 font-medium text-gray-900 dark:text-white">{{ t('adminUpstreamBilling.anomalies.empty') }}</p>
          <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.anomalies.emptyHint') }}</p>
        </div>

        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead class="text-xs text-gray-500 dark:text-dark-400">
              <tr class="border-b border-gray-100 dark:border-dark-700">
                <th class="w-10 px-5 py-2.5"><input type="checkbox" class="rounded" :aria-label="t('adminUpstreamBilling.anomalies.selectAll')" :checked="allSelected" @change="toggleAll" /></th>
                <th class="px-3 py-2.5 text-left font-medium">{{ t('adminUpstreamBilling.anomalies.status') }}</th>
                <th class="px-3 py-2.5 text-left font-medium">{{ t('adminUpstreamBilling.anomalies.time') }}</th>
                <th class="px-3 py-2.5 text-left font-medium">{{ t('adminUpstreamBilling.anomalies.account') }}</th>
                <th class="px-3 py-2.5 text-left font-medium">{{ t('adminUpstreamBilling.anomalies.userId') }}</th>
                <th class="px-3 py-2.5 text-left font-medium">{{ t('adminUpstreamBilling.anomalies.what') }}</th>
                <th class="px-3 py-2.5 text-left font-medium">{{ t('adminUpstreamBilling.anomalies.usage') }}</th>
                <th class="px-3 py-2.5 text-right font-medium">{{ t('adminUpstreamBilling.anomalies.upstreamCost') }}</th>
                <th class="px-3 py-2.5 text-right font-medium">{{ t('adminUpstreamBilling.anomalies.waived') }}</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="a in anomalies" :key="a.id">
                <tr
                  class="cursor-pointer border-b border-gray-50 transition hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/60"
                  :class="selected.includes(a.id) && 'bg-primary-50/50 dark:bg-primary-500/5'"
                  @click="toggleRow(a.id)"
                >
                  <td class="px-5 py-3" @click.stop><input v-model="selected" type="checkbox" class="rounded" :aria-label="t('adminUpstreamBilling.anomalies.selectRow', { id: a.id })" :value="a.id" /></td>
                  <td class="whitespace-nowrap px-3 py-3">
                    <div class="flex items-center gap-2">
                      <span class="inline-flex rounded-full px-2 py-0.5 text-xs font-medium" :class="statusChip(a.status)">{{ t(`adminUpstreamBilling.filter.${a.status}`) }}</span>
                      <button type="button" class="btn btn-secondary btn-sm" @click.stop="openHandling(a)">{{ t('adminUpstreamBilling.handling.title') }}</button>
                    </div>
                  </td>
                  <td class="whitespace-nowrap px-3 py-3 tabular-nums text-gray-600 dark:text-dark-300">
                    {{ shortTime(a.created_at) }}
                  </td>
                  <td class="px-3 py-3 text-xs text-gray-600 dark:text-dark-400">{{ a.account_name || `#${a.account_id}` }}</td>
                  <td class="px-3 py-3 text-xs tabular-nums text-gray-600 dark:text-dark-400">{{ a.user_id || '—' }}</td>
                  <td class="px-3 py-3">
                    <div class="flex items-start gap-2">
                      <span class="mt-1.5 h-2 w-2 shrink-0 rounded-full" :class="kindDot(a.kind)"></span>
                      <div>
                        <button type="button" class="text-left text-gray-800 hover:underline dark:text-dark-200" :aria-expanded="openRows.has(a.id)" @click.stop="toggleRow(a.id)">{{ kindLabel(a.kind) }}</button>
                        <div class="text-xs text-gray-400 dark:text-dark-500">{{ a.model || '—' }}</div>
                      </div>
                    </div>
                  </td>
                  <td class="whitespace-nowrap px-3 py-3 text-xs text-gray-500 dark:text-dark-400">{{ usageSummary(a) }}</td>
                  <td class="whitespace-nowrap px-3 py-3 text-right tabular-nums text-gray-800 dark:text-dark-200">{{ a.estimated_upstream_cost == null ? '—' : formatMoney(a.estimated_upstream_cost, 4) }}</td>
                  <td class="whitespace-nowrap px-3 py-3 text-right tabular-nums" :class="a.waived_downstream_cost > 0 ? 'text-emerald-600 dark:text-emerald-400' : 'text-gray-400'">{{ a.waived_downstream_cost > 0 ? formatMoney(a.waived_downstream_cost, 4) : '—' }}</td>
                </tr>
                <tr v-if="openRows.has(a.id)" class="bg-gray-50/60 dark:bg-dark-900/30">
                  <td></td>
                  <td colspan="8" class="px-3 pb-4 pt-1">
                    <div class="grid gap-3 text-xs sm:grid-cols-2">
                      <div>
                        <p class="text-gray-400 dark:text-dark-500">{{ t('adminUpstreamBilling.anomalies.requestId') }}</p>
                        <p class="mt-0.5 break-all font-mono text-gray-700 dark:text-dark-300">{{ a.request_id || '—' }}</p>
                      </div>
                      <div>
                        <p class="text-gray-400 dark:text-dark-500">{{ t('adminUpstreamBilling.anomalies.upstreamRequestId') }}</p>
                        <p class="mt-0.5 break-all font-mono text-gray-700 dark:text-dark-300">{{ a.upstream_request_id || '—' }}</p>
                      </div>
                      <p v-if="a.detail" class="break-words text-gray-500 sm:col-span-2 dark:text-dark-400">{{ a.detail }}</p>
                      <p v-if="a.note" class="break-words text-gray-700 sm:col-span-2 dark:text-dark-300">{{ t('adminUpstreamBilling.handling.note') }} · {{ a.note }}</p>
                    </div>
                    <button type="button" class="mt-2 inline-flex items-center gap-1 text-xs font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400" @click.stop="copyIds(a)">
                      <Icon name="copy" size="xs" />
                      {{ copiedId === a.id ? t('adminUpstreamBilling.anomalies.copied') : t('adminUpstreamBilling.anomalies.copy') }}
                    </button>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>

        <div v-if="pages > 1" class="flex items-center justify-between border-t border-gray-100 px-5 py-3 text-sm text-gray-500 dark:border-dark-700 dark:text-dark-400">
          <span>{{ t('adminUpstreamBilling.anomalies.page', { page, pages, total }) }}</span>
          <div class="flex gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1" @click="goPage(page - 1)">{{ t('adminUpstreamBilling.anomalies.prev') }}</button>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="page >= pages" @click="goPage(page + 1)">{{ t('adminUpstreamBilling.anomalies.next') }}</button>
          </div>
        </div>
      </div>
    </section>
    </div>

    <BaseDialog :show="shareOpen" :title="t('adminUpstreamBilling.share.title')" width="wide" @close="shareOpen = false">
      <fieldset class="mb-4 flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
        <label v-for="field in shareFields" :key="field" class="inline-flex items-center gap-2">
          <input v-model="shareColumns" :value="field" type="checkbox" class="rounded" :disabled="shareColumns.length === 1 && shareColumns.includes(field)" />
          {{ t(`adminUpstreamBilling.share.fields.${field}`) }}
        </label>
      </fieldset>
      <section class="overflow-hidden rounded-lg border border-gray-200 bg-white text-gray-900 dark:border-dark-700 dark:bg-dark-900 dark:text-dark-100">
        <h4 class="border-b border-gray-200 px-3 py-3 text-sm font-semibold dark:border-dark-700">{{ t('adminUpstreamBilling.share.heading') }}</h4>
        <table class="w-full table-fixed text-left text-xs sm:text-sm">
          <thead class="bg-gray-50 text-gray-600 dark:bg-dark-800 dark:text-dark-300">
            <tr>
              <th v-for="field in visibleShareFields" :key="field" scope="col" class="break-words px-2 py-2 font-medium sm:px-3">{{ t(`adminUpstreamBilling.share.fields.${field}`) }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-800">
            <tr v-for="(row, index) in shareRows" :key="index">
              <td v-for="field in visibleShareFields" :key="field" class="break-words px-2 py-2 align-top tabular-nums sm:px-3">{{ row[field] }}</td>
            </tr>
          </tbody>
        </table>
      </section>
      <template #footer>
        <span class="mr-auto text-xs text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.share.count', { count: shareRows.length }) }}</span>
        <button type="button" class="btn btn-secondary" @click="shareOpen = false">{{ t('common.close') }}</button>
      </template>
    </BaseDialog>

    <BaseDialog
      :show="handlingIds.length > 0"
      :title="t(handlingIds.length > 1 ? 'adminUpstreamBilling.handling.batch' : 'adminUpstreamBilling.handling.title')"
      :show-close-button="!handlingSaving"
      :close-on-escape="!handlingSaving"
      @close="handlingIds = []"
    >
      <form id="upstream-billing-handling" class="space-y-4" @submit.prevent="saveHandling">
        <label class="block">
          <span class="input-label">{{ t('adminUpstreamBilling.anomalies.status') }}</span>
          <select v-model="handlingStatus" class="input" required :disabled="handlingSaving">
            <option disabled value="">{{ t('adminUpstreamBilling.handling.selectStatus') }}</option>
            <option v-for="status in handlingStatuses" :key="status" :value="status">{{ t(`adminUpstreamBilling.filter.${status}`) }}</option>
          </select>
        </label>
        <label class="block">
          <span class="input-label">{{ t('adminUpstreamBilling.handling.note') }}</span>
          <textarea v-model="handlingNote" class="input" rows="3" :disabled="handlingSaving" />
        </label>
        <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.handling.effect') }}</p>
        <p v-if="handlingError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ handlingError }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="handlingSaving" @click="handlingIds = []">{{ t('common.cancel') }}</button>
        <button type="submit" form="upstream-billing-handling" class="btn btn-primary" :disabled="!handlingStatus || handlingSaving">{{ t(handlingSaving ? 'common.saving' : 'common.save') }}</button>
      </template>
    </BaseDialog>

    <BaseDialog
      :show="policyOpen"
      :title="t('adminUpstreamBilling.policy.title')"
      :show-close-button="!policySaving"
      :close-on-escape="!policySaving"
      @close="policyOpen = false"
    >
      <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.policy.scope') }}</p>
      <form id="upstream-billing-policy" class="mt-4 space-y-3" @submit.prevent="savePolicy">
        <p v-if="policyLoading" class="text-sm text-gray-500 dark:text-dark-400" role="status">{{ t('common.loading') }}</p>
        <fieldset v-else-if="policy" class="divide-y divide-gray-100 dark:divide-dark-700" :disabled="policySaving">
          <label v-for="key in policyOptions" :key="key" class="flex items-start gap-3 py-3">
            <input v-model="policy[key]" type="checkbox" class="mt-0.5 shrink-0 rounded" />
            <span class="text-sm text-gray-900 dark:text-dark-100">{{ t(`adminUpstreamBilling.policy.${key}`) }}</span>
          </label>
        </fieldset>
        <p v-if="policy" class="text-xs text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.policy.effect') }}</p>
        <p v-if="policyError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ policyError }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="policySaving" @click="policyOpen = false">{{ t('common.cancel') }}</button>
        <button v-if="!policy && policyError" type="button" class="btn btn-primary" @click="openPolicy">{{ t('adminUpstreamBilling.policy.retry') }}</button>
        <button v-else type="submit" form="upstream-billing-policy" class="btn btn-primary" :disabled="!policy || policyLoading || policySaving">{{ t(policySaving ? 'common.saving' : 'common.save') }}</button>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { adminAPI } from '@/api'
import { useAppStore } from '@/stores'
import type {
  AutoPauseProbeStatus,
  ClientDisconnectBillingPolicy,
  UpstreamBillingAnomaly,
  UpstreamBillingAnomalySummary,
  UpstreamBillingReconciliation
} from '@/api/admin/upstreamBilling'
import { buildAccountViews, formatCount, formatMoney, needsAttention, type AccountView, type Verdict } from './model'

type StatusFilter = 'open' | 'disputed' | 'resolved' | 'ignored' | 'all'

const { t, locale } = useI18n()
const appStore = useAppStore()

const ranges = [
  { days: 7, label: 'adminUpstreamBilling.range.d7' },
  { days: 30, label: 'adminUpstreamBilling.range.d30' }
]
const statusFilters: StatusFilter[] = ['open', 'disputed', 'resolved', 'ignored', 'all']
const handlingStatuses = ['open', 'disputed', 'resolved', 'ignored'] as const
type HandlingStatus = (typeof handlingStatuses)[number]
const handlingIds = ref<number[]>([])
const handlingStatus = ref<HandlingStatus | ''>('')
const handlingNote = ref('')
const handlingSaving = ref(false)
const handlingError = ref('')

const policyOptions = ['waive_before_content', 'waive_unverified_output', 'waive_verified_output'] as const
const policy = ref<ClientDisconnectBillingPolicy | null>(null)
const policyOpen = ref(false)
const policyLoading = ref(false)
const policySaving = ref(false)
const policyError = ref('')
const pageSize = 30
const views = ['accounts', 'anomalies'] as const
const activeView = ref<(typeof views)[number]>('accounts')

const rangeDays = ref(7)
const loading = ref(true)
const running = ref(false)
const anomaliesLoading = ref(true)
const overviewFailed = ref(false)
const anomaliesFailed = ref(false)
const reconciliations = ref<UpstreamBillingReconciliation[]>([])
const summary = ref<UpstreamBillingAnomalySummary[]>([])
const paused = ref<AutoPauseProbeStatus[]>([])
const anomalies = ref<UpstreamBillingAnomaly[]>([])
const statusFilter = ref<StatusFilter>('open')
const statusCounts = reactive<Partial<Record<StatusFilter, number>>>({})
const accountFilter = ref(0)
const kindFilter = ref('')
const userFilterInput = ref('')
const userFilter = ref('')
const shareFields = ['time', 'model', 'reason', 'waived'] as const
type ShareField = (typeof shareFields)[number]
const shareOpen = ref(false)
const shareColumns = ref<ShareField[]>([...shareFields])
const visibleShareFields = computed(() => shareFields.filter((field) => shareColumns.value.includes(field)))
const shareRows = ref<Record<ShareField, string>[]>([])
const selected = ref<number[]>([])
const expanded = reactive(new Set<number>())
const openRows = reactive(new Set<number>())
const copiedId = ref<number | null>(null)
const page = ref(1)
const pages = ref(1)
const total = ref(0)
let overviewRequest = 0
let anomaliesRequest = 0

const accounts = computed<AccountView[]>(() => buildAccountViews(reconciliations.value))
const lastChecked = computed(() => accounts.value.reduce<string | null>((l, a) => (a.checkedAt && (!l || a.checkedAt > l) ? a.checkedAt : l), null))

const accountOptions = computed(() => {
  const map = new Map<number, string>()
  for (const a of accounts.value) map.set(a.accountId, a.name)
  for (const s of summary.value) if (!map.has(s.account_id)) map.set(s.account_id, s.account_name || `#${s.account_id}`)
  return [...map].map(([id, name]) => ({ id, name }))
})

function accountName(id: number) {
  return accountOptions.value.find((o) => o.id === id)?.name ?? `#${id}`
}

const stats = computed(() => {
  const charged = accounts.value.reduce((s, a) => s + (a.charged ?? 0), 0)
  const ready = !loading.value && !overviewFailed.value
  const waivedCost = summary.value.reduce((s, x) => s + x.waived_downstream_cost, 0)
  const attention = accounts.value.filter((a) => needsAttention(a.verdict)).length
  return [
    {
      key: 'charged',
      label: t('adminUpstreamBilling.accounts.charged'),
      value: formatMoney(ready && accounts.value.some((a) => a.charged != null) ? charged : null),
      hint: t('adminUpstreamBilling.stats.closedDays'),
      valueClass: 'text-gray-900 dark:text-white'
    },
    {
      key: 'waived',
      label: t('adminUpstreamBilling.stats.waived'),
      value: formatMoney(ready ? waivedCost : null),
      hint: t('adminUpstreamBilling.stats.waivedHint'),
      valueClass: 'text-gray-900 dark:text-white'
    },
    {
      key: 'attention',
      label: t('adminUpstreamBilling.stats.attention'),
      value: ready ? String(attention) : '—',
      hint: t('adminUpstreamBilling.stats.attentionHint', { total: accounts.value.length }),
      valueClass: attention > 0 ? 'text-amber-600 dark:text-amber-400' : 'text-gray-900 dark:text-white'
    },
    {
      key: 'paused',
      label: t('adminUpstreamBilling.stats.paused'),
      value: ready ? String(paused.value.length) : '—',
      hint: t('adminUpstreamBilling.stats.pausedHint'),
      valueClass: paused.value.length > 0 ? 'text-amber-600 dark:text-amber-400' : 'text-gray-900 dark:text-white'
    }
  ]
})

const VERDICT_STYLES: Record<Verdict, { pill: string; dot: string; cell: string; text: string }> = {
  ok: { pill: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300', dot: 'bg-emerald-500', cell: 'bg-emerald-400/80', text: 'text-emerald-600 dark:text-emerald-400' },
  mismatch: { pill: 'bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-300', dot: 'bg-amber-500', cell: 'bg-amber-500', text: 'text-amber-600 dark:text-amber-400' },
  noLocal: { pill: 'bg-red-50 text-red-700 dark:bg-red-500/10 dark:text-red-300', dot: 'bg-red-500', cell: 'bg-red-400', text: 'text-red-600 dark:text-red-400' },
  rate: { pill: 'bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-300', dot: 'bg-amber-500', cell: 'bg-amber-400', text: 'text-amber-600 dark:text-amber-400' },
  partial: { pill: 'bg-sky-50 text-sky-700 dark:bg-sky-500/10 dark:text-sky-300', dot: 'bg-sky-500', cell: 'bg-sky-200 dark:bg-sky-500/40', text: 'text-sky-600 dark:text-sky-400' },
  noData: { pill: 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-300', dot: 'bg-gray-400', cell: 'bg-gray-200 dark:bg-dark-600', text: 'text-gray-500' }
}

function verdictStyle(v: Verdict) {
  return VERDICT_STYLES[v]
}

function signedMoney(v: number | null) {
  if (v == null) return formatMoney(null)
  if (Math.abs(v) < 0.005) return formatMoney(0)
  return (v > 0 ? '+' : '') + formatMoney(v)
}

function rateMismatch(a: AccountView) {
  return a.observedRate != null && a.expectedRate != null && a.observedRate - a.expectedRate > 0.02
}

function fmtRate(v: number | null) {
  return v == null ? t('adminUpstreamBilling.accounts.unknown') : v.toFixed(3)
}

function shortTime(v: string | null) {
  if (!v) return '—'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return v
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const KIND_DOTS: Record<string, string> = {
  waived_upstream_incomplete: 'bg-red-400',
  waived_client_gone: 'bg-amber-400',
  waived_unverified_usage: 'bg-amber-400',
  waived_verified_usage: 'bg-amber-400',
  upstream_error_event: 'bg-violet-400'
}
const anomalyKinds = Object.keys(KIND_DOTS)

function kindDot(kind: string) {
  return KIND_DOTS[kind] ?? 'bg-gray-300'
}

function kindLabel(kind: string) {
  return kind in KIND_DOTS ? t(`adminUpstreamBilling.kind.${kind}`) : kind
}

function usageSummary(a: UpstreamBillingAnomaly) {
  const parts: string[] = []
  const loc = String(locale.value)
  if (a.cache_creation_tokens > 0) parts.push(t('adminUpstreamBilling.usage.cacheWrite', { n: formatCount(a.cache_creation_tokens, loc) }))
  if (a.output_tokens > 0) parts.push(t('adminUpstreamBilling.usage.output', { n: formatCount(a.output_tokens, loc) }))
  if (a.input_tokens > 0) parts.push(t('adminUpstreamBilling.usage.input', { n: formatCount(a.input_tokens, loc) }))
  return parts.length ? parts.join(' · ') : t('adminUpstreamBilling.usage.none')
}

function statusChip(status: string) {
  switch (status) {
    case 'open':
      return 'bg-red-50 text-red-700 dark:bg-red-500/10 dark:text-red-300'
    case 'disputed':
      return 'bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-300'
    case 'resolved':
      return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300'
    default:
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-300'
  }
}

const allSelected = computed(() => anomalies.value.length > 0 && anomalies.value.every((a) => selected.value.includes(a.id)))

function toggleAll() {
  selected.value = allSelected.value ? [] : anomalies.value.map((a) => a.id)
}

function toggleRow(id: number) {
  if (openRows.has(id)) openRows.delete(id)
  else openRows.add(id)
}

function toggleExpanded(id: number) {
  if (expanded.has(id)) expanded.delete(id)
  else expanded.add(id)
}

function ymd(d: Date) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

function dateRange() {
  const end = new Date()
  const start = new Date(end)
  start.setDate(end.getDate() - (rangeDays.value - 1))
  return { start_date: ymd(start), end_date: ymd(end) }
}

function anomalyParams() {
  return {
    ...dateRange(),
    account_id: accountFilter.value || undefined,
    user_id: userFilter.value || undefined,
    kind: kindFilter.value || undefined,
    status: statusFilter.value === 'all' ? undefined : statusFilter.value
  }
}

function applyUserFilter() {
  userFilter.value = userFilterInput.value
  void reloadAnomalies()
}

function errorMessage(err: unknown) {
  return (err as { message?: string })?.message || String(err)
}

async function loadAnomalies() {
  const request = ++anomaliesRequest
  const filter = statusFilter.value
  anomaliesLoading.value = true
  anomaliesFailed.value = false
  selected.value = []
  try {
    const res = await adminAPI.upstreamBilling.listAnomalies({ ...anomalyParams(), page: page.value, page_size: pageSize })
    if (request !== anomaliesRequest) return
    anomalies.value = res.items || []
    total.value = res.total || 0
    pages.value = Math.max(1, res.pages || 1)
    statusCounts[filter] = total.value
  } catch (err) {
    if (request !== anomaliesRequest) return
    anomaliesFailed.value = true
    anomalies.value = []
    total.value = 0
    pages.value = 1
    appStore.showError(errorMessage(err))
  } finally {
    if (request === anomaliesRequest) anomaliesLoading.value = false
  }
}

async function reloadAnomalies() {
  page.value = 1
  for (const status of statusFilters) delete statusCounts[status]
  await loadAnomalies()
}

async function loadOverview() {
  const request = ++overviewRequest
  loading.value = true
  overviewFailed.value = false
  try {
    const range = dateRange()
    const [recs, sum, pausedList] = await Promise.all([
      adminAPI.upstreamBilling.listReconciliations(range),
      adminAPI.upstreamBilling.summarizeAnomalies(range),
      adminAPI.upstreamBilling.listAutoPause()
    ])
    if (request !== overviewRequest) return
    reconciliations.value = recs
    summary.value = sum
    paused.value = pausedList
  } catch (err) {
    if (request !== overviewRequest) return
    overviewFailed.value = true
    appStore.showError(errorMessage(err))
  } finally {
    if (request === overviewRequest) loading.value = false
  }
}

async function loadAll() {
  await Promise.all([loadOverview(), reloadAnomalies()])
}

function setRange(days: number) {
  if (rangeDays.value === days) return
  rangeDays.value = days
  reconciliations.value = []
  expanded.clear()
  openRows.clear()
  void loadAll()
}

function setStatusFilter(f: StatusFilter) {
  statusFilter.value = f
  page.value = 1
  void loadAnomalies()
}

function goPage(p: number) {
  page.value = p
  void loadAnomalies()
}

async function runAll() {
  running.value = true
  try {
    const res = await adminAPI.upstreamBilling.runReconcile(undefined, Math.max(rangeDays.value, 7))
    appStore.showSuccess(t('adminUpstreamBilling.runDone', { count: res.accounts }))
    await loadAll()
  } catch (err) {
    appStore.showError(errorMessage(err))
  } finally {
    running.value = false
  }
}

async function runOne(accountId: number) {
  running.value = true
  try {
    await adminAPI.upstreamBilling.runReconcile(accountId, Math.max(rangeDays.value, 7))
    appStore.showSuccess(t('adminUpstreamBilling.runDone', { count: 1 }))
    await loadAll()
  } catch (err) {
    appStore.showError(errorMessage(err))
  } finally {
    running.value = false
  }
}

function openHandling(anomaly?: UpstreamBillingAnomaly) {
  handlingStatus.value = handlingStatuses.find((status) => status === anomaly?.status) ?? ''
  handlingNote.value = anomaly?.note || ''
  handlingError.value = ''
  handlingIds.value = anomaly ? [anomaly.id] : [...selected.value]
}

async function saveHandling() {
  if (!handlingIds.value.length || !handlingStatus.value || handlingSaving.value) return
  handlingSaving.value = true
  handlingError.value = ''
  try {
    const res = await adminAPI.upstreamBilling.updateAnomalyStatus(handlingIds.value, handlingStatus.value, handlingNote.value.trim())
    appStore.showSuccess(t('adminUpstreamBilling.anomalies.updated', { count: res.updated }))
    handlingIds.value = []
    await loadAll()
  } catch (err) {
    handlingError.value = errorMessage(err)
  } finally {
    handlingSaving.value = false
  }
}

async function openPolicy() {
  policyOpen.value = true
  if (policyLoading.value) return
  policy.value = null
  policyError.value = ''
  policyLoading.value = true
  try {
    policy.value = await adminAPI.upstreamBilling.getClientDisconnectPolicy()
  } catch (err) {
    policyError.value = errorMessage(err)
  } finally {
    policyLoading.value = false
  }
}

async function savePolicy() {
  if (!policy.value || policySaving.value) return
  policySaving.value = true
  policyError.value = ''
  try {
    await adminAPI.upstreamBilling.setClientDisconnectPolicy({ ...policy.value })
    policyOpen.value = false
    appStore.showSuccess(t('adminUpstreamBilling.policy.saved'))
  } catch (err) {
    policyError.value = errorMessage(err)
  } finally {
    policySaving.value = false
  }
}

async function copyIds(a: UpstreamBillingAnomaly) {
  const text = [a.request_id, a.upstream_request_id].filter(Boolean).join('\n')
  try {
    await navigator.clipboard.writeText(text)
    copiedId.value = a.id
    setTimeout(() => {
      if (copiedId.value === a.id) copiedId.value = null
    }, 1500)
  } catch (err) {
    appStore.showError(errorMessage(err))
  }
}

function csvCell(v: unknown) {
  let s = v == null ? '' : String(v)
  if (typeof v === 'string' && /^[\s]*[=+@-]|^[\r\n\t]/.test(s)) s = `'${s}`
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

function openShare() {
  const rows = selected.value.length ? anomalies.value.filter((a) => selected.value.includes(a.id)) : anomalies.value
  shareRows.value = rows.map((a) => ({
    time: shortTime(a.created_at),
    model: a.model || '—',
    reason: t(`adminUpstreamBilling.share.reasons.${anomalyKinds.includes(a.kind) ? a.kind : 'other'}`),
    waived: a.waived_downstream_cost > 0 ? formatMoney(a.waived_downstream_cost, 4) : '—'
  }))
  shareOpen.value = true
}

function exportCsv() {
  const rows = selected.value.length ? anomalies.value.filter((a) => selected.value.includes(a.id)) : anomalies.value
  const header = ['time', 'account', 'request_id', 'upstream_request_id', 'model', 'what_happened', 'input_tokens', 'output_tokens', 'cache_write_tokens', 'cache_read_tokens', 'estimated_upstream_cost_usd', 'status']
  const lines = rows.map((a) => [a.created_at, a.account_name || a.account_id, a.request_id, a.upstream_request_id, a.model, kindLabel(a.kind), a.input_tokens, a.output_tokens, a.cache_creation_tokens, a.cache_read_tokens, a.estimated_upstream_cost ?? '', t(`adminUpstreamBilling.filter.${a.status}`)])
  const csv = '﻿' + [header, ...lines].map((r) => r.map(csvCell).join(',')).join('\n')
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  const range = dateRange()
  link.href = url
  link.download = `upstream-failed-requests-${range.start_date}_${range.end_date}.csv`
  link.click()
  URL.revokeObjectURL(url)
}

onMounted(loadAll)
</script>
