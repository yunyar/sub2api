<template>
  <div class="w-full min-w-0">
    <div v-show="!shareOpen" class="space-y-6">
    <header class="flex flex-wrap items-center justify-between gap-4">
      <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('adminUpstreamBilling.title') }}</h1>
      <div class="flex flex-wrap items-center gap-2">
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

    <DateRangePicker :start-date="range.start_date" :end-date="range.end_date" @change="setRange" />
    <section class="grid grid-cols-[repeat(auto-fit,minmax(min(100%,10rem),1fr))] border-y border-gray-200 dark:border-dark-700">
      <div
        v-for="s in stats"
        :key="s.key"
        class="min-w-0 px-3 py-3 sm:px-5"
      >
        <p class="text-sm font-medium text-gray-500 dark:text-dark-400">{{ s.label }}</p>
        <p class="mt-1 whitespace-nowrap text-lg font-semibold tabular-nums sm:text-xl" :class="s.valueClass">{{ s.value }}</p>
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
        <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.basis') }}</p>
        <p class="text-xs text-gray-400 dark:text-dark-500">
          {{ lastChecked ? t('adminUpstreamBilling.lastChecked', { time: shortTime(lastChecked) }) : t('adminUpstreamBilling.neverChecked') }}
        </p>
      </div>

      <div v-if="loading && siteViews.length === 0" class="space-y-2" aria-busy="true">
        <div v-for="i in 3" :key="i" class="h-12 animate-pulse rounded-md bg-gray-100 dark:bg-dark-800"></div>
      </div>

      <div v-else-if="!overviewFailed && siteViews.length === 0" class="flex flex-col items-center px-6 py-12 text-center">
        <div class="flex h-14 w-14 items-center justify-center rounded-2xl bg-gray-100 dark:bg-dark-700">
          <Icon name="chart" size="lg" class="text-gray-400" />
        </div>
        <p class="mt-4 font-medium text-gray-900 dark:text-white">{{ t('adminUpstreamBilling.accounts.empty') }}</p>
        <p class="mt-1 max-w-md text-sm text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.emptyHint') }}</p>
      </div>

      <div v-else-if="siteViews.length" class="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(100%,25rem),1fr))] gap-3">
        <article v-for="a in siteViews" :key="a.accountId" class="min-w-0 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <h3 class="break-words text-base font-semibold text-gray-900 dark:text-white">{{ a.name }}</h3>
              <p class="mt-0.5 text-xs text-gray-400 dark:text-dark-500">
                {{ a.memberIds.map((id) => `#${id}`).join(' · ') }}
                · {{ t(a.rateSource === 'upstream_probe' ? 'adminUpstreamBilling.accounts.rateUpstream' : 'adminUpstreamBilling.accounts.rateAccount', { rate: a.rate.toFixed(3) }) }}
                <template v-if="balanceOf(a.accountId) != null"> · {{ t('adminUpstreamBilling.accounts.balance') }} {{ formatMoney(balanceOf(a.accountId)) }}</template>
              </p>
            </div>
            <span class="inline-flex shrink-0 items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium" :class="a.lossRequests ? 'bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-300' : 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300'">
              <span class="h-1.5 w-1.5 rounded-full" :class="a.lossRequests ? 'bg-amber-500' : 'bg-emerald-500'"></span>
              {{ a.lossRequests ? t('adminUpstreamBilling.accounts.lossPill', { count: a.lossRequests.toLocaleString() }) : t('adminUpstreamBilling.accounts.okPill') }}
            </span>
          </div>

          <div class="mt-4 grid grid-cols-3 gap-2 border-y border-gray-100 py-3 dark:border-dark-700">
            <div class="min-w-0">
              <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.userCharged') }}</p>
              <p class="mt-1 break-words font-semibold tabular-nums text-gray-900 dark:text-white">{{ formatMoney(a.userCharged) }}</p>
            </div>
            <div class="min-w-0">
              <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.upstreamCharged') }}</p>
              <p class="mt-1 break-words font-semibold tabular-nums text-gray-900 dark:text-white">{{ formatMoney(a.upstreamCharged) }}</p>
            </div>
            <div class="min-w-0">
              <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.margin') }}</p>
              <p class="mt-1 break-words font-semibold tabular-nums" :class="a.margin < 0 ? 'text-red-600 dark:text-red-400' : 'text-gray-900 dark:text-white'">{{ signedMoney(a.margin) }}</p>
            </div>
          </div>

          <dl class="mt-3 space-y-2 text-sm">
            <div class="flex flex-wrap items-center justify-between gap-x-3">
              <dt class="text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.siteRequests') }}</dt>
              <dd class="tabular-nums text-gray-800 dark:text-dark-200">{{ a.requests.toLocaleString() }}</dd>
            </div>
            <div class="flex flex-wrap items-center justify-between gap-x-3">
              <dt class="text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.loss') }}</dt>
              <dd class="tabular-nums" :class="a.lossAmount > 0.005 ? 'text-amber-700 dark:text-amber-300' : 'text-gray-800 dark:text-dark-200'">
                {{ formatMoney(a.lossAmount) }}
                <span class="text-xs text-gray-400 dark:text-dark-500">{{ t('adminUpstreamBilling.accounts.requestCount', { count: a.lossRequests.toLocaleString() }) }}</span>
              </dd>
            </div>
            <div class="flex flex-wrap items-center justify-between gap-x-3">
              <dt class="text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.waivedUser') }}</dt>
              <dd class="tabular-nums text-gray-800 dark:text-dark-200">
                {{ formatMoney(a.waivedUserAmount) }}
                <span class="text-xs text-gray-400 dark:text-dark-500">{{ t('adminUpstreamBilling.accounts.requestCount', { count: a.waivedRequests.toLocaleString() }) }}</span>
              </dd>
            </div>
            <div v-if="a.cutRequests" class="flex flex-wrap items-center justify-between gap-x-3">
              <dt class="text-gray-500 dark:text-dark-400">{{ t('adminUpstreamBilling.accounts.cut') }}</dt>
              <dd class="tabular-nums text-amber-700 dark:text-amber-300">{{ t('adminUpstreamBilling.accounts.requestCount', { count: a.cutRequests.toLocaleString() }) }}</dd>
            </div>
          </dl>

          <p v-if="a.keyBillActual != null" class="mt-3 rounded-lg bg-gray-50 px-3 py-2 text-xs leading-relaxed text-gray-500 dark:bg-dark-900/40 dark:text-dark-400">
            {{ t('adminUpstreamBilling.accounts.keyBill', { days: a.keyBillDays, amount: formatMoney(a.keyBillActual), count: (a.keyBillRequests ?? 0).toLocaleString() }) }}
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
                  <th class="px-3 py-2 text-right font-medium">{{ t('adminUpstreamBilling.accounts.siteRequests') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('adminUpstreamBilling.accounts.userCharged') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('adminUpstreamBilling.accounts.upstreamCharged') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('adminUpstreamBilling.accounts.margin') }}</th>
                  <th class="px-3 py-2 text-right font-medium">{{ t('adminUpstreamBilling.accounts.loss') }}</th>
                  <th class="px-3 py-2 text-right font-medium text-gray-400">{{ t('adminUpstreamBilling.accounts.keyBillColumn') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="d in a.days" :key="d.date" class="border-t border-gray-100 align-top dark:border-dark-700">
                  <td class="whitespace-nowrap px-3 py-2 tabular-nums text-gray-700 dark:text-dark-300">{{ d.date.slice(5) }}</td>
                  <td class="whitespace-nowrap px-3 py-2 text-right tabular-nums">{{ d.requests.toLocaleString() }}</td>
                  <td class="whitespace-nowrap px-3 py-2 text-right tabular-nums">{{ formatMoney(d.userCharged) }}</td>
                  <td class="whitespace-nowrap px-3 py-2 text-right tabular-nums">{{ formatMoney(d.upstreamCharged) }}</td>
                  <td class="whitespace-nowrap px-3 py-2 text-right tabular-nums" :class="d.margin < 0 ? 'text-red-600 dark:text-red-400' : 'text-gray-600 dark:text-dark-300'">{{ signedMoney(d.margin) }}</td>
                  <td class="whitespace-nowrap px-3 py-2 text-right tabular-nums" :class="d.lossAmount > 0.005 ? 'text-amber-700 dark:text-amber-300' : 'text-gray-400 dark:text-dark-500'">
                    {{ d.lossRequests ? `${formatMoney(d.lossAmount)} · ${t('adminUpstreamBilling.accounts.requestCount', { count: d.lossRequests.toLocaleString() })}` : '—' }}
                  </td>
                  <td class="whitespace-nowrap px-3 py-2 text-right tabular-nums text-gray-400 dark:text-dark-500">{{ d.keyBillActual == null ? '—' : formatMoney(d.keyBillActual) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </article>
      </div>
    </section>

    <section v-else class="min-w-0 space-y-4">

      <div class="card">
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
            <form class="flex max-w-full flex-wrap items-center gap-2" @submit.prevent="applyUserFilter">
              <input v-model.trim="requestFilterInput" class="input h-9 min-w-0 w-44 py-1 text-sm" :aria-label="t('adminUpstreamBilling.proof.search')" :placeholder="t('adminUpstreamBilling.proof.search')" />
              <input v-model.trim="userFilterInput" class="input h-9 min-w-0 w-32 py-1 text-sm" inputmode="numeric" pattern="[1-9][0-9]*" :aria-label="t('adminUpstreamBilling.anomalies.userId')" :placeholder="t('adminUpstreamBilling.anomalies.userId')" />
              <button class="btn btn-secondary btn-sm h-9" type="submit">{{ t('adminUpstreamBilling.anomalies.filterUser') }}</button>
            </form>
          </div>
          <div class="flex max-w-full flex-wrap items-center gap-2">
            <div ref="columnMenu" class="relative" @keydown.esc="columnMenuOpen = false">
              <button type="button" class="btn btn-secondary btn-sm h-9" :aria-expanded="columnMenuOpen" @click="columnMenuOpen = !columnMenuOpen">
                <Icon name="cog" size="sm" class="mr-1" />{{ t('admin.users.columnSettings') }}
              </button>
              <div v-if="columnMenuOpen" class="absolute left-0 top-full z-50 mt-1 max-h-80 w-52 overflow-y-auto rounded-lg border border-gray-200 bg-white p-1 shadow-lg dark:border-dark-600 dark:bg-dark-800">
                <label v-for="key in allAnomalyColumns" :key="key" class="flex cursor-pointer items-center gap-2 px-3 py-1.5 text-sm">
                  <input type="checkbox" :checked="columns.includes(key)" :disabled="columns.length === 1 && columns[0] === key" @change="toggleColumn(key)" />
                  {{ t(anomalyColumns[key]) }}
                </label>
                <button type="button" class="btn btn-ghost btn-sm w-full" @click="columnPreference = [...defaultColumns]">{{ t('common.reset') }}</button>
              </div>
            </div>
            <button type="button" class="btn btn-secondary btn-sm h-9" :disabled="selecting || anomaliesLoading || anomalies.length === 0" @click="openShare">
              <Icon name="eye" size="xs" class="mr-1" />
              {{ t('adminUpstreamBilling.share.title') }}
            </button>
            <button type="button" class="btn btn-secondary btn-sm h-9" :disabled="selecting || anomaliesLoading || anomalies.length === 0" @click="exportCsv">
              <Icon name="download" size="xs" class="mr-1" />
              {{ t('adminUpstreamBilling.anomalies.exportCsv') }}
            </button>
          </div>
        </div>

        <div v-if="selected.size || total > anomalies.length" class="flex flex-wrap items-center gap-2 bg-primary-50 px-5 py-2.5 text-sm dark:bg-primary-500/10">
          <span class="font-medium text-primary-700 dark:text-primary-300">{{ t('adminUpstreamBilling.anomalies.selected', { count: selected.size }) }}</span>
          <button v-if="selected.size < total" type="button" class="btn btn-ghost btn-sm" :disabled="selecting || anomaliesLoading" @click="selectMatching">{{ t(selecting ? 'common.loading' : 'adminUpstreamBilling.proof.selectMatching', { count: total }) }}</button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="!selected.size || selecting" @click="openHandling()">
            {{ t('adminUpstreamBilling.handling.batch') }}
          </button>
          <button type="button" class="ml-auto text-gray-500 hover:text-gray-700 dark:text-dark-400" @click="clearSelection">{{ t('adminUpstreamBilling.anomalies.clear') }}</button>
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
                <th class="w-10 px-5 py-2.5"><input type="checkbox" class="rounded" :disabled="selecting" :indeterminate="!allSelected && anomalies.some(a => selected.has(a.id))" :aria-label="t('adminUpstreamBilling.anomalies.selectAll')" :checked="allSelected" @change="toggleAll" /></th>
                <th v-for="key in columns" :key="key" scope="col" class="whitespace-nowrap px-3 py-2.5 font-medium" :class="moneyColumns.includes(key) ? 'text-right' : 'text-left'">{{ t(anomalyColumns[key]) }}</th>
                <th scope="col" class="px-3 py-2.5 text-right">{{ t('common.actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="a in anomalies" :key="a.id">
                <tr
                  class="border-b border-gray-50 transition hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/60"
                  :class="selected.has(a.id) && 'bg-primary-50/50 dark:bg-primary-500/5'"
                >
                  <td class="px-5 py-3" @click.stop><input :checked="selected.has(a.id)" :disabled="selecting" type="checkbox" class="rounded" :aria-label="t('adminUpstreamBilling.anomalies.selectRow', { id: a.id })" @change="toggleRow(a)" /></td>
                  <td v-for="key in columns" :key="key" class="px-3 py-2.5 text-sm" :class="moneyColumns.includes(key) ? 'whitespace-nowrap text-right tabular-nums' : 'min-w-24 max-w-sm [overflow-wrap:anywhere]'">
                    <span v-if="key === 'status'" class="inline-flex whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-medium" :class="statusChip(a.status)">{{ cell(a, key) }}</span>
                    <span v-else>{{ cell(a, key) }}</span>
                  </td>
                  <td class="whitespace-nowrap px-3 py-2.5 text-right">
                    <button type="button" class="btn btn-ghost btn-sm" @click="evidence = a">{{ t('adminUpstreamBilling.proof.title') }}</button>
                    <button type="button" class="btn btn-secondary btn-sm" @click="openHandling(a)">{{ t('adminUpstreamBilling.handling.title') }}</button>
                    <button v-if="a.request_id || a.upstream_request_id" type="button" class="btn btn-ghost btn-sm" :title="t('adminUpstreamBilling.anomalies.copy')" :aria-label="t('adminUpstreamBilling.anomalies.copy')" @click="copyIds(a)"><Icon :name="copiedId === a.id ? 'check' : 'copy'" size="xs" /></button>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>

        <div v-if="pages > 1" class="flex flex-wrap items-center justify-between gap-2 border-t border-gray-100 px-5 py-3 text-sm text-gray-500 dark:border-dark-700 dark:text-dark-400">
          <span>{{ t('adminUpstreamBilling.anomalies.page', { page, pages, total }) }}</span>
          <div class="flex gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1" @click="goPage(page - 1)">{{ t('adminUpstreamBilling.anomalies.prev') }}</button>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="page >= pages" @click="goPage(page + 1)">{{ t('adminUpstreamBilling.anomalies.next') }}</button>
          </div>
        </div>
      </div>
    </section>
    </div>

    <BaseDialog :show="!!evidence" :title="t('adminUpstreamBilling.proof.title')" @close="evidence = null">
      <template v-if="evidence">
        <p class="mb-3 text-sm font-semibold">{{ kindLabel(evidence.kind) }}</p>
        <section v-if="evidence.timing" class="border-t py-3 dark:border-dark-700">
          <h4 class="mb-2 text-xs font-semibold text-gray-500">{{ t('adminUpstreamBilling.timing.title', { v: evidence.timing.version }) }}</h4>
          <dl class="grid grid-cols-[minmax(6rem,1fr)_minmax(0,2fr)] gap-x-3 gap-y-1 text-sm">
            <template v-for="key in (['start', 'first', 'last', 'observed'] as const)" :key="key">
              <dt>{{ t(`adminUpstreamBilling.timing.${key}`) }}</dt>
              <dd class="text-right tabular-nums [overflow-wrap:anywhere]">{{ evidence.timing[key] ? new Date(evidence.timing[key]!).toLocaleString(locale) : '—' }}</dd>
            </template>
            <dt>{{ t('adminUpstreamBilling.timing.firstWait') }}</dt>
            <dd class="text-right tabular-nums">{{ evidence.timing.first_wait_ms ?? '—' }} / {{ evidence.timing.first_limit_ms }} ms</dd>
            <dt>{{ t('adminUpstreamBilling.timing.maxGap') }}</dt>
            <dd class="text-right tabular-nums">{{ evidence.timing.max_gap_ms }} / {{ evidence.timing.gap_limit_ms }} ms</dd>
          </dl>
        </section>
        <section v-for="group in evidenceGroups" :key="group.title" class="border-t py-3 dark:border-dark-700">
          <h4 class="mb-2 text-xs font-semibold text-gray-500">{{ t(group.title) }}</h4>
          <dl class="grid grid-cols-[minmax(6rem,1fr)_minmax(0,2fr)] gap-x-3 gap-y-1 text-sm">
            <template v-for="key in group.keys" :key="key">
              <dt>{{ t(anomalyColumns[key]) }}</dt>
              <dd class="text-right tabular-nums [overflow-wrap:anywhere]">{{ key === 'time' ? new Date(evidence.created_at).toLocaleString(locale) : cell(evidence, key) }}</dd>
            </template>
          </dl>
        </section>
        <section v-if="evidence.usage_log_id != null" class="border-t py-3 dark:border-dark-700">
          <h4 class="mb-2 text-xs font-semibold text-gray-500">{{ t('adminUpstreamBilling.proof.pricing', { id: evidence.usage_log_id }) }}</h4>
          <dl class="grid grid-cols-2 gap-y-1 text-sm">
            <template v-for="[label, amount] in [['input', evidence.input_cost], ['cacheWrite', evidence.cache_creation_cost], ['cacheRead', evidence.cache_read_cost], ['output', evidence.output_cost]] as const" :key="label">
              <dt>{{ t(`adminUpstreamBilling.site.${label}`) }}</dt><dd class="text-right tabular-nums">{{ formatMoney(amount, 8) }}</dd>
            </template>
            <dt>{{ t('adminUpstreamBilling.proof.multiplier') }}</dt><dd class="text-right">{{ evidence.rate_multiplier ?? '—' }}</dd>
          </dl>
        </section>
        <p class="text-xs text-gray-500">{{ t('adminUpstreamBilling.proof.source') }}</p>
      </template>
    </BaseDialog>
    <BaseDialog :show="shareOpen" :title="t('adminUpstreamBilling.share.title')" width="wide" @close="shareOpen = false">
      <fieldset class="mb-4 flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
        <label v-for="field in shareFields" :key="field" class="inline-flex items-center gap-2">
          <input v-model="shareColumns" :value="field" type="checkbox" class="rounded" :disabled="shareColumns.length === 1 && shareColumns.includes(field)" />
          {{ t(`adminUpstreamBilling.share.fields.${field}`) }}
        </label>
      </fieldset>
      <section class="overflow-hidden rounded-lg border border-gray-200 bg-white text-gray-900 dark:border-dark-700 dark:bg-dark-900 dark:text-dark-100">
        <h4 class="border-b border-gray-200 px-3 py-3 text-sm font-semibold dark:border-dark-700">{{ t('adminUpstreamBilling.share.heading') }}</h4>
        <div class="overflow-x-auto"><table class="w-full text-left text-xs sm:text-sm">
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
        </table></div>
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
          <label class="flex items-start gap-3 py-3">
            <input v-model="policy.use_legacy_rules" type="checkbox" class="mt-0.5 shrink-0 rounded" />
            <span class="text-sm">{{ t('adminUpstreamBilling.policy.legacy') }}</span>
          </label>
          <label v-for="key in policy.use_legacy_rules ? policyOptions : []" :key="key" class="flex items-start gap-3 py-3">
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
import { onClickOutside, useStorage } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import { adminAPI } from '@/api'
import { useAppStore } from '@/stores'
import type {
  AutoPauseProbeStatus,
  ClientDisconnectBillingPolicy,
  UpstreamBillingAnomaly,
  SiteRequestReconciliation,
  UpstreamBillingAnomalySummary,
  UpstreamBillingReconciliation
} from '@/api/admin/upstreamBilling'
import { buildAccountViews, buildSiteViews, formatMoney, rateByAccount, signedMoney, siteRateByAccount, type AccountView, type SiteUpstreamView } from './model'
import { allAnomalyColumns, anomalyColumns, anomalyValue, defaultColumns, moneyColumns, visibleAnomalyColumns, type AnomalyColumn } from './anomalyColumns'

type StatusFilter = 'open' | 'disputed' | 'resolved' | 'ignored' | 'all'

const { t, locale } = useI18n()
const appStore = useAppStore()
const columnPreference = useStorage<AnomalyColumn[]>('admin-upstream-anomaly-columns-v2', [...defaultColumns])
const columns = computed(() => visibleAnomalyColumns(columnPreference.value))
const columnMenu = ref<HTMLElement | null>(null)
const columnMenuOpen = ref(false)
onClickOutside(columnMenu, () => { columnMenuOpen.value = false })

function toggleColumn(key: AnomalyColumn) {
  const shown = columns.value
  if (shown.includes(key) && shown.length === 1) return
  columnPreference.value = shown.includes(key) ? shown.filter(k => k !== key) : [...shown, key]
}

const evidence = ref<UpstreamBillingAnomaly | null>(null)
const evidenceGroups: { title: string; keys: AnomalyColumn[] }[] = [
  { title: 'adminUpstreamBilling.proof.identifiers', keys: ['time', 'model', 'userId', 'requestId', 'upstreamRequestId'] },
  { title: 'adminUpstreamBilling.proof.settlement', keys: ['gross', 'waived', 'charged'] },
  { title: 'adminUpstreamBilling.proof.metering', keys: ['input', 'cacheRead', 'cacheWrite', 'output', 'delivered'] },
  { title: 'adminUpstreamBilling.handling.title', keys: ['status', 'detail', 'note'] }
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

const today = new Date()
const weekStart = new Date(today)
weekStart.setDate(today.getDate() - 6)
const range = ref({ start_date: ymd(weekStart), end_date: ymd(today) })
const lifetime = ref<number | null>(null)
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
const requestFilterInput = ref('')
const requestFilter = ref('')
const shareFields = ['time', 'model', 'reason', 'waived', 'requestId', 'charged', 'delivered'] as const
type ShareField = (typeof shareFields)[number]
const shareOpen = ref(false)
const shareColumns = ref<ShareField[]>(['time', 'model', 'reason', 'waived'])
const visibleShareFields = computed(() => shareFields.filter((field) => shareColumns.value.includes(field)))
const shareRows = ref<Record<ShareField, string>[]>([])
const selected = ref(new Map<number, UpstreamBillingAnomaly>())
const selecting = ref(false)
let selectionVersion = 0
const expanded = reactive(new Set<number>())
const copiedId = ref<number | null>(null)
const page = ref(1)
const pages = ref(1)
const total = ref(0)
let overviewRequest = 0
let anomaliesRequest = 0

const accounts = computed<AccountView[]>(() => buildAccountViews(reconciliations.value))
const siteRows = ref<SiteRequestReconciliation[]>([])
const siteViews = computed<SiteUpstreamView[]>(() => buildSiteViews(siteRows.value))
const balances = computed(() => new Map(accounts.value.map((a) => [a.accountId, a.balance])))
function balanceOf(accountId: number) {
  return balances.value.get(accountId) ?? null
}
const lastChecked = computed(() => accounts.value.reduce<string | null>((l, a) => (a.checkedAt && (!l || a.checkedAt > l) ? a.checkedAt : l), null))

const accountOptions = computed(() => {
  const map = new Map<number, string>()
  for (const a of siteViews.value) map.set(a.accountId, a.name)
  for (const a of accounts.value) if (!map.has(a.accountId)) map.set(a.accountId, a.name)
  for (const s of summary.value) if (!map.has(s.account_id)) map.set(s.account_id, s.account_name || `#${s.account_id}`)
  return [...map].map(([id, name]) => ({ id, name }))
})

function accountName(id: number) {
  return accountOptions.value.find((o) => o.id === id)?.name ?? `#${id}`
}

const stats = computed(() => {
  const ready = !loading.value && !overviewFailed.value
  const sum = (f: (a: SiteUpstreamView) => number) => siteViews.value.reduce((acc, a) => acc + f(a), 0)
  const userCharged = sum((a) => a.userCharged)
  const upstreamCharged = sum((a) => a.upstreamCharged)
  const margin = userCharged - upstreamCharged
  const loss = sum((a) => a.lossAmount)
  const lossCount = sum((a) => a.lossRequests)
  return [
    {
      key: 'userCharged',
      label: t('adminUpstreamBilling.stats.userCharged'),
      value: ready ? formatMoney(userCharged) : '—',
      hint: t('adminUpstreamBilling.stats.userChargedHint', { count: sum((a) => a.requests).toLocaleString() }),
      valueClass: 'text-gray-900 dark:text-white'
    },
    {
      key: 'upstreamCharged',
      label: t('adminUpstreamBilling.stats.upstreamCharged'),
      value: ready ? formatMoney(upstreamCharged) : '—',
      hint: t('adminUpstreamBilling.stats.upstreamChargedHint'),
      valueClass: 'text-gray-900 dark:text-white'
    },
    {
      key: 'margin',
      label: t('adminUpstreamBilling.stats.margin'),
      value: ready ? signedMoney(margin) : '—',
      hint: t('adminUpstreamBilling.stats.marginHint'),
      valueClass: ready && margin < 0 ? 'text-red-600 dark:text-red-400' : 'text-gray-900 dark:text-white'
    },
    {
      key: 'loss',
      label: t('adminUpstreamBilling.stats.loss'),
      value: ready ? formatMoney(loss) : '—',
      hint: t('adminUpstreamBilling.stats.lossHint', { count: lossCount.toLocaleString() }),
      valueClass: ready && loss > 0.005 ? 'text-amber-600 dark:text-amber-400' : 'text-gray-900 dark:text-white'
    },
    {
      key: 'lifetime',
      label: t('adminUpstreamBilling.stats.lifetime'),
      value: formatMoney(lifetime.value),
      hint: t('adminUpstreamBilling.stats.lifetimeHint'),
      valueClass: 'text-gray-900 dark:text-white'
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

function shortTime(v: string | null) {
  if (!v) return '—'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return v
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const KIND_DOTS: Record<string, string> = {
  disconnect_timing_exceeded: 'bg-red-400',
  disconnect_timing_review: 'bg-amber-400',
  disconnect_timing_input_only: 'bg-sky-400',
  disconnect_timing_verified: 'bg-emerald-400',
  waived_upstream_incomplete: 'bg-red-400',
  waived_client_gone: 'bg-amber-400',
  waived_unverified_usage: 'bg-amber-400',
  waived_verified_usage: 'bg-amber-400',
  upstream_error_event: 'bg-violet-400',
  cut_without_usage: 'bg-orange-400'
}
const anomalyKinds = Object.keys(KIND_DOTS)

function kindLabel(kind: string) {
  return kind in KIND_DOTS ? t(`adminUpstreamBilling.kind.${kind}`) : kind
}

const accountRates = computed(() => {
  const rates = rateByAccount(reconciliations.value)
  for (const [id, rate] of siteRateByAccount(siteRows.value)) rates.set(id, rate)
  return rates
})

function cell(a: UpstreamBillingAnomaly, key: AnomalyColumn, forCsv = false) {
  const value = anomalyValue(a, key, accountRates.value.get(a.account_id))
  if (value == null || value === '') return forCsv ? '' : '—'
  if (key === 'status') return t(`adminUpstreamBilling.filter.${a.status}`)
  if (key === 'reason') return kindLabel(a.kind)
  if (forCsv) return value
  if (key === 'time') return shortTime(a.created_at)
  if (typeof value === 'number') return moneyColumns.includes(key) ? formatMoney(value, key === 'upstreamCost' ? 4 : 8) : value.toLocaleString(locale.value)
  return value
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

const allSelected = computed(() => anomalies.value.length > 0 && anomalies.value.every((a) => selected.value.has(a.id)))

function toggleAll() {
  if (selecting.value) return
  const remove = allSelected.value
  for (const a of anomalies.value) {
    if (remove) selected.value.delete(a.id)
    else selected.value.set(a.id, a)
  }
}

function toggleRow(a: UpstreamBillingAnomaly) {
  if (selected.value.has(a.id)) selected.value.delete(a.id)
  else selected.value.set(a.id, a)
}

function clearSelection() {
  selectionVersion++
  selecting.value = false
  selected.value.clear()
}

async function selectMatching() {
  const version = ++selectionVersion
  const params = anomalyParams()
  const rows = new Map<number, UpstreamBillingAnomaly>()
  let before: number | undefined
  selecting.value = true
  try {
    for (;;) {
      const res = await adminAPI.upstreamBilling.listAnomalies({ ...params, scan_by_id: true, before_id: before, page_size: 1000 })
      if (version !== selectionVersion) return
      for (const a of res.items) rows.set(a.id, a)
      if (res.items.length < 1000) break
      const last = res.items[res.items.length - 1].id
      if (before !== undefined && last >= before) throw new Error(t('adminUpstreamBilling.loadFailed'))
      before = last
    }
    selected.value = rows
  } catch (err) {
    if (version === selectionVersion) appStore.showError(errorMessage(err))
  } finally {
    if (version === selectionVersion) selecting.value = false
  }
}

function toggleExpanded(id: number) {
  if (expanded.has(id)) expanded.delete(id)
  else expanded.add(id)
}

function ymd(d: Date) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

function anomalyParams() {
  return {
    ...range.value,
    request_id: requestFilter.value || undefined,
    account_id: accountFilter.value || undefined,
    user_id: userFilter.value || undefined,
    kind: kindFilter.value || undefined,
    status: statusFilter.value === 'all' ? undefined : statusFilter.value
  }
}

function applyUserFilter() {
  userFilter.value = userFilterInput.value
  requestFilter.value = requestFilterInput.value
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
  clearSelection()
  page.value = 1
  for (const status of statusFilters) delete statusCounts[status]
  await loadAnomalies()
}

async function loadOverview() {
  const request = ++overviewRequest
  loading.value = true
  overviewFailed.value = false
  try {
    const [recs, sum, pausedList, site] = await Promise.all([
      adminAPI.upstreamBilling.listReconciliations(range.value),
      adminAPI.upstreamBilling.summarizeAnomalies(range.value),
      adminAPI.upstreamBilling.listAutoPause(),
      adminAPI.upstreamBilling.listSiteRequests(range.value)
    ])
    if (request !== overviewRequest) return
    reconciliations.value = recs
    siteRows.value = site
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

// 累计为用户免扣：全部台账记录的少收金额（用户侧金额），不受日期筛选影响。
async function loadLifetime() {
  try {
    const totals = await adminAPI.upstreamBilling.summarizeAnomalies({})
    lifetime.value = totals.reduce((sum, row) => sum + row.waived_downstream_cost, 0)
  } catch (err) {
    lifetime.value = null
    appStore.showError(errorMessage(err))
  }
}

function setRange(dates: { startDate: string; endDate: string }) {
  if (!dates.startDate || !dates.endDate || dates.endDate < dates.startDate) return
  range.value = { start_date: dates.startDate, end_date: dates.endDate }
  reconciliations.value = []
  siteRows.value = []
  expanded.clear()
  void loadAll()
}

function setStatusFilter(f: StatusFilter) {
  clearSelection()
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
    const res = await adminAPI.upstreamBilling.runReconcile(undefined, reconcileDays())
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
    await adminAPI.upstreamBilling.runReconcile(accountId, reconcileDays())
    appStore.showSuccess(t('adminUpstreamBilling.runDone', { count: 1 }))
    await loadAll()
  } catch (err) {
    appStore.showError(errorMessage(err))
  } finally {
    running.value = false
  }
}

function reconcileDays() {
  return Math.max(7, Math.round((Date.parse(ymd(new Date())) - Date.parse(range.value.start_date)) / 86400000) + 1)
}

function openHandling(anomaly?: UpstreamBillingAnomaly) {
  handlingStatus.value = handlingStatuses.find((status) => status === anomaly?.status) ?? ''
  handlingNote.value = anomaly?.note || ''
  handlingError.value = ''
  handlingIds.value = anomaly ? [anomaly.id] : [...selected.value.keys()]
}

async function saveHandling() {
  if (!handlingIds.value.length || !handlingStatus.value || handlingSaving.value) return
  handlingSaving.value = true
  handlingError.value = ''
  try {
    let updated = 0
    while (handlingIds.value.length) {
      const batch = handlingIds.value.slice(0, 1000)
      const res = await adminAPI.upstreamBilling.updateAnomalyStatus(batch, handlingStatus.value, handlingNote.value.trim())
      updated += res.updated
      for (const id of batch) selected.value.delete(id)
      handlingIds.value = handlingIds.value.slice(batch.length)
    }
    appStore.showSuccess(t('adminUpstreamBilling.anomalies.updated', { count: updated }))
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
  const rows = selected.value.size ? [...selected.value.values()] : anomalies.value
  shareRows.value = rows.map((a) => ({
    time: shortTime(a.created_at),
    model: a.model || '—',
    reason: t(`adminUpstreamBilling.share.reasons.${anomalyKinds.includes(a.kind) ? a.kind : 'other'}`),
    waived: String(cell(a, 'waived')),
    requestId: String(cell(a, 'requestId')),
    charged: String(cell(a, 'charged')),
    delivered: String(cell(a, 'delivered'))
  }))
  shareOpen.value = true
}

function exportCsv() {
  const rows = selected.value.size ? [...selected.value.values()] : anomalies.value
  const header = columns.value.map(key => t(anomalyColumns[key]))
  const lines = rows.map(a => columns.value.map(key => cell(a, key, true)))
  const csv = '﻿' + [header, ...lines].map((r) => r.map(csvCell).join(',')).join('\n')
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url
  link.download = `upstream-failed-requests-${range.value.start_date}_${range.value.end_date}.csv`
  link.click()
  URL.revokeObjectURL(url)
}

onMounted(() => Promise.all([loadAll(), loadLifetime()]))
</script>
