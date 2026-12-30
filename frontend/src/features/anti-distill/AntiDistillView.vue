<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
        <div>
          <h1 class="text-2xl font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.title') }}</h1>
          <p class="mt-1 max-w-3xl text-sm text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.description') }}</p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button type="button" class="btn btn-secondary inline-flex items-center gap-2" :disabled="loading" @click="refreshAll">
            <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
            {{ t('admin.antiDistill.refresh') }}
          </button>
          <button type="button" class="btn btn-primary inline-flex items-center gap-2" :disabled="saving || !form" data-test="anti-distill-save" @click="save">
            <Icon :name="saving ? 'refresh' : 'check'" size="sm" :class="saving ? 'animate-spin' : ''" />
            {{ t('admin.antiDistill.save') }}
          </button>
        </div>
      </div>

      <div v-if="status" class="flex flex-wrap items-center justify-end gap-2" data-test="anti-distill-stats-range">
        <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.stats.range') }}</span>
        <div class="w-44"><Select v-model="statsRange" :options="statsRangeOptions" /></div>
      </div>
      <div v-if="status" class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-5">
        <div class="card p-5">
          <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.stats.status') }}</p>
          <p class="mt-2 text-lg font-semibold" :class="status.config.enabled ? 'text-emerald-600 dark:text-emerald-400' : 'text-gray-500'">
            {{ status.config.enabled ? t('admin.antiDistill.stats.enabled') : t('admin.antiDistill.stats.disabled') }}
            <span class="text-sm font-normal text-gray-500 dark:text-gray-400">· {{ t(`admin.antiDistill.mode.${status.config.mode}`) }}</span>
          </p>
          <p v-if="!status.store_ready" class="mt-1 text-xs text-amber-600 dark:text-amber-400">{{ t('admin.antiDistill.stats.storeUnavailable') }}</p>
        </div>
        <div class="card p-5">
          <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.stats.checked') }}</p>
          <p class="mt-2 text-2xl font-semibold text-gray-900 dark:text-white" data-test="stat-checked">{{ selectedStats.checked }}</p>
          <p class="text-xs text-gray-400">{{ statsRangeLabel }}</p>
        </div>
        <button type="button" class="card p-5 text-left transition hover:ring-2 hover:ring-red-200 dark:hover:ring-red-900/50" @click="filterRecords('distill_block')">
          <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.stats.blocked') }}</p>
          <p class="mt-2 text-2xl font-semibold text-red-600 dark:text-red-400" data-test="stat-blocked">{{ selectedStats.blocked }}</p>
          <p class="text-xs text-gray-400">{{ statsRangeLabel }}</p>
        </button>
        <button type="button" class="card p-5 text-left transition hover:ring-2 hover:ring-indigo-200 dark:hover:ring-indigo-900/50" data-test="stat-jev-card" @click="filterRecords('distill_jev')">
          <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.stats.jevReviewed') }}</p>
          <p class="mt-2 text-2xl font-semibold text-indigo-600 dark:text-indigo-400" data-test="stat-jev">{{ selectedStats.jev_reviewed }}</p>
          <p class="text-xs text-gray-400" data-test="stat-jev-ratio">
            {{ statsRangeLabel }} · {{ t('admin.antiDistill.stats.jevRatio', { ratio: jevRatio }) }}
          </p>
        </button>
        <div class="card p-5">
          <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.stats.suspended') }}</p>
          <p class="mt-2 text-2xl font-semibold text-orange-600 dark:text-orange-400">{{ status.suspended.length }}</p>
        </div>
      </div>

      <div v-if="form" class="grid grid-cols-1 gap-6 xl:grid-cols-2">
        <!-- 检测规则 -->
        <section class="card space-y-4 p-5">
          <div>
            <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.sections.detection') }}</h2>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.sections.detectionHint') }}</p>
          </div>
          <label v-for="key in detectionToggles" :key="key" class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
            <span>{{ t(toggleLabels[key]) }}</span>
            <Toggle v-model="form[key]" />
          </label>
          <div>
            <label class="input-label">{{ t('admin.antiDistill.fields.mode') }}</label>
            <Select v-model="form.mode" :options="modeOptions" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.antiDistill.fields.groupIds') }}</label>
            <input v-model="form.group_ids" class="input" placeholder="31" />
            <p class="input-hint">{{ t('admin.antiDistill.fields.groupIdsHint') }}</p>
          </div>
          <div data-test="anti-distill-breaker">
            <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div>
                <label class="input-label">{{ t('admin.antiDistill.fields.breakerThreshold') }}</label>
                <input v-model.number="form.breaker_threshold" type="number" min="1" max="100" class="input" />
              </div>
              <div>
                <label class="input-label">{{ t('admin.antiDistill.fields.breakerHours') }}</label>
                <input v-model.number="form.breaker_hours" type="number" min="1" max="720" class="input" />
              </div>
            </div>
            <p class="input-hint">{{ t('admin.antiDistill.fields.breakerHint') }}</p>
          </div>
          <div>
            <label class="input-label">{{ t('admin.antiDistill.fields.fingerprintTtl') }}</label>
            <input v-model.number="form.fingerprint_ttl_days" type="number" min="1" max="365" class="input" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.antiDistill.fields.blockMessage') }}</label>
            <textarea v-model="form.block_message" class="input min-h-20 resize-y text-sm"></textarea>
          </div>
          <div>
            <label class="input-label">{{ t('admin.antiDistill.fields.customPatterns') }}</label>
            <textarea v-model="form.custom_patterns" class="input min-h-24 resize-y font-mono text-sm"></textarea>
          </div>
        </section>

        <!-- 积分 + 方案预览 -->
        <section class="card space-y-4 p-5">
          <div>
            <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.sections.points') }}</h2>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.sections.pointsHint') }}</p>
          </div>
          <div data-test="anti-distill-frontier-penalty">
            <label class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
              <span>{{ t(toggleLabels.frontier_penalty_enabled) }}</span>
              <Toggle v-model="form.frontier_penalty_enabled" />
            </label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.fields.frontierPenaltyHint') }}</p>
          </div>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div v-for="field in pointFields" :key="field.key">
              <label class="input-label">{{ t(field.label) }}</label>
              <input v-model.number="form[field.key]" type="number" :min="field.min" :max="field.max" class="input" />
            </div>
          </div>
          <div class="rounded-lg border border-primary-100 bg-primary-50/60 p-4 dark:border-primary-900/50 dark:bg-primary-900/10" data-test="anti-distill-preview">
            <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.sections.preview') }}</p>
            <ul class="mt-2 list-disc space-y-1 pl-5 text-sm text-gray-700 dark:text-gray-300">
              <li v-for="(line, i) in previewLines" :key="i">{{ line }}</li>
            </ul>
          </div>
        </section>

        <!-- 逐条风险打分 -->
        <section class="card space-y-4 p-5 xl:col-span-2" data-test="anti-distill-risk">
          <div class="flex items-center justify-between gap-4">
            <div>
              <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.sections.risk') }}</h2>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.sections.riskHint') }}</p>
            </div>
            <Toggle v-model="form.risk_enabled" />
          </div>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
            <div v-for="field in riskFields" :key="field.key">
              <label class="input-label">{{ t(field.label) }}</label>
              <input v-model.number="form[field.key]" type="number" :min="field.min" :max="field.max" class="input" />
              <p v-if="field.hint" class="input-hint">{{ t(field.hint) }}</p>
            </div>
          </div>
          <div>
            <p class="input-label">{{ t('admin.antiDistill.fields.riskWeights') }}</p>
            <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
              <div v-for="key in riskWeightKeys" :key="key">
                <label class="text-xs text-gray-500 dark:text-gray-400">{{ t(`admin.antiDistill.riskFeatures.${key}`) }}</label>
                <input v-model.number="form.risk_weights[key]" type="number" min="-100" max="100" class="input" />
              </div>
            </div>
          </div>
          <div class="space-y-3 rounded-lg border border-gray-100 p-4 dark:border-dark-700" data-test="anti-distill-jev">
            <div class="flex items-center justify-between gap-4">
              <div>
                <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.sections.jev') }}</p>
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.sections.jevHint') }}</p>
                <p class="mt-1 text-xs" :class="jevReady ? 'text-green-600' : 'text-amber-600'" data-test="jev-status">
                  {{ (status?.jev_keys || 0) > 0
                    ? t('admin.antiDistill.jevStatus.readyKeys', { keys: status?.jev_keys || 0, used: status?.jev_used_24h || 0, limit: form.jev_daily_limit })
                    : (status?.jev_accounts || 0) > 0
                      ? t('admin.antiDistill.jevStatus.ready', { accounts: status?.jev_accounts || 0, used: status?.jev_used_24h || 0, limit: form.jev_daily_limit })
                      : t('admin.antiDistill.jevStatus.noAccount') }}
                </p>
              </div>
              <Toggle v-model="form.jev_enabled" />
            </div>
            <div class="grid grid-cols-1 gap-4 sm:grid-cols-3 lg:grid-cols-6">
              <div v-for="field in jevFields" :key="field.key">
                <label class="input-label">{{ t(field.label) }}</label>
                <input v-model.number="form[field.key]" type="number" :min="field.min" :max="field.max" class="input" />
                <p v-if="field.hint" class="input-hint">{{ t(field.hint) }}</p>
              </div>
            </div>
            <div class="grid grid-cols-1 gap-4 border-t border-gray-100 pt-3 dark:border-dark-700 sm:grid-cols-3" data-test="anti-distill-jev-penalty">
              <div class="sm:col-span-2">
                <label class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
                  <span>{{ t('admin.antiDistill.fields.jevPenaltyReview') }}</span>
                  <Toggle v-model="form.jev_penalty_review" />
                </label>
                <p class="input-hint">{{ t('admin.antiDistill.fields.jevPenaltyReviewHint') }}</p>
              </div>
              <div>
                <label class="input-label">{{ t('admin.antiDistill.fields.jevPenaltyMinProb') }}</label>
                <input v-model.number="form.jev_penalty_min_prob" type="number" min="0" max="100" class="input" :disabled="!form.jev_penalty_review" />
                <p class="input-hint">{{ t('admin.antiDistill.fields.jevPenaltyMinProbHint') }}</p>
              </div>
              <div class="sm:col-span-3">
                <label class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
                  <span>{{ t('admin.antiDistill.fields.jevFlagPenalty') }}</span>
                  <Toggle v-model="form.jev_flag_penalty" />
                </label>
                <p class="input-hint">{{ t('admin.antiDistill.fields.jevFlagPenaltyHint') }}</p>
              </div>
            </div>
          </div>
        </section>

        <!-- 分级处置 -->
        <section class="card space-y-5 p-5 xl:col-span-2">
          <div class="flex items-center justify-between gap-4">
            <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.sections.penalties') }}</h2>
            <label class="flex items-center gap-3 text-sm text-gray-700 dark:text-gray-300">
              {{ t('admin.antiDistill.fields.penaltiesEnabled') }}
              <Toggle v-model="form.penalties_enabled" />
            </label>
          </div>
          <div class="rounded-lg border border-gray-100 p-4 dark:border-dark-700" :class="form.penalties_enabled ? '' : 'pointer-events-none opacity-50'" data-test="anti-distill-device-penalty">
            <label class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
              <span>{{ t('admin.antiDistill.fields.devicePenalty') }}</span>
              <Toggle v-model="form.device_penalty_enabled" />
            </label>
            <p class="input-hint">{{ t('admin.antiDistill.fields.devicePenaltyHint') }}</p>
            <div class="mt-3 grid grid-cols-1 gap-4 border-t border-gray-100 pt-3 dark:border-dark-700 sm:grid-cols-4" :class="form.device_penalty_enabled ? '' : 'opacity-50'" data-test="anti-distill-device-cooldown">
              <div v-for="field in deviceCooldownFields" :key="field.key">
                <label class="input-label">{{ t(field.label) }}</label>
                <input v-model.number="form[field.key]" type="number" :min="field.min" :max="field.max" class="input" :disabled="!form.device_penalty_enabled" />
                <p v-if="field.hint" class="input-hint">{{ t(field.hint) }}</p>
              </div>
              <div>
                <label class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
                  <span>{{ t('admin.antiDistill.fields.deviceCooldownOnRefusal') }}</span>
                  <Toggle v-model="form.device_cooldown_on_refusal" />
                </label>
                <p class="input-hint">{{ t('admin.antiDistill.fields.deviceCooldownOnRefusalHint') }}</p>
              </div>
            </div>
          </div>
          <div class="grid grid-cols-1 gap-5 lg:grid-cols-3" :class="form.penalties_enabled ? '' : 'pointer-events-none opacity-50'">
            <div v-for="group in penaltyGroups" :key="group.title" class="space-y-3 rounded-lg border border-gray-100 p-4 dark:border-dark-700">
              <div class="flex items-center justify-between gap-3">
                <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t(group.title) }}</h3>
                <Toggle v-model="form[group.toggle]" />
              </div>
              <p v-if="group.hint" class="text-xs text-amber-600 dark:text-amber-400">{{ t(group.hint) }}</p>
              <div v-if="group.toggle === 'charge_enabled'">
                <label class="input-label">{{ t('admin.antiDistill.fields.chargeMode') }}</label>
                <Select v-model="form.charge_mode" :options="chargeModeOptions" />
              </div>
              <template v-for="field in group.fields" :key="field.key">
                <div v-if="!field.visible || field.visible()">
                  <label class="input-label">{{ t(field.label) }}</label>
                  <input v-if="field.list" v-model="form[field.key]" class="input" />
                  <input v-else v-model.number="form[field.key]" type="number" :min="field.min" :max="field.max" :step="field.step || 1" class="input" />
                  <p v-if="field.hint" class="input-hint">{{ t(field.hint) }}</p>
                </div>
              </template>
              <label v-for="key in group.toggles" :key="key" class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
                <span>{{ t(toggleLabels[key]) }}</span>
                <Toggle v-model="form[key]" />
              </label>
            </div>
          </div>
          <div class="grid grid-cols-1 gap-4 border-t border-gray-100 pt-4 dark:border-dark-700 lg:grid-cols-2">
            <label class="flex items-center justify-between gap-4 text-sm text-gray-700 dark:text-gray-300">
              <span>{{ t('admin.antiDistill.fields.exemptAdmins') }}</span>
              <Toggle v-model="form.exempt_admins" />
            </label>
            <div>
              <label class="input-label">{{ t('admin.antiDistill.fields.exemptUserIds') }}</label>
              <input v-model="form.exempt_user_ids" class="input" />
              <p class="input-hint">{{ t('admin.antiDistill.fields.exemptUserIdsHint') }}</p>
            </div>
          </div>
        </section>
      </div>

      <!-- 暂停中的用户 -->
      <section v-if="status" class="card p-5">
        <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.sections.suspended') }}</h2>
        <p v-if="status.suspended.length === 0" class="mt-3 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.table.noSuspended') }}</p>
        <table v-else class="mt-3 min-w-full divide-y divide-gray-100 text-sm dark:divide-dark-700">
          <thead>
            <tr class="text-left text-xs text-gray-500 dark:text-gray-400">
              <th class="py-2 pr-4">{{ t('admin.antiDistill.table.user') }}</th>
              <th class="py-2 pr-4">{{ t('admin.antiDistill.table.until') }}</th>
              <th class="py-2 pr-4">{{ t('admin.antiDistill.table.points') }}</th>
              <th class="py-2">{{ t('admin.antiDistill.table.operations') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="item in status.suspended" :key="item.user_id">
              <td class="py-2 pr-4 text-gray-700 dark:text-gray-300">{{ item.email || '-' }} <span class="text-xs text-gray-400">UID {{ item.user_id }}</span></td>
              <td class="py-2 pr-4 text-gray-700 dark:text-gray-300">{{ formatDateTime(item.until) }}</td>
              <td class="py-2 pr-4 text-gray-700 dark:text-gray-300">{{ item.points }}</td>
              <td class="py-2">
                <button type="button" class="btn btn-secondary btn-sm" :disabled="releasing === item.user_id" @click="release(item.user_id)">
                  {{ t('admin.antiDistill.release') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      <!-- 指纹 -->
      <section class="card space-y-3 p-5">
        <div>
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.sections.fingerprint') }}</h2>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.sections.fingerprintHint') }}</p>
        </div>
        <div class="flex flex-col gap-2 sm:flex-row">
          <input v-model="fingerprintInput" class="input font-mono text-sm" :placeholder="t('admin.antiDistill.fields.fingerprintInput')" />
          <button type="button" class="btn btn-secondary whitespace-nowrap" :disabled="deletingFingerprint" @click="removeFingerprint">
            {{ t('admin.antiDistill.deleteFingerprint') }}
          </button>
        </div>
      </section>

      <AntiDistillTerminalBlocklist ref="terminalList" />

      <!-- 审核记录 -->
      <section class="card overflow-hidden">
        <div class="flex flex-col gap-2 p-5 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.antiDistill.sections.records') }}</h2>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.antiDistill.sections.recordsHint') }}</p>
          </div>
          <div class="flex flex-wrap items-center gap-2" data-test="anti-distill-record-filters">
            <div class="w-40"><Select v-model="recordType" :options="recordTypeOptions" @change="loadRecords(1)" /></div>
            <input v-model="recordUser" class="input w-48" :placeholder="t('admin.antiDistill.filters.userPlaceholder')" data-test="record-user-filter" @keyup.enter="loadRecords(1)" />
            <input v-model="search" class="input w-56" :placeholder="t('admin.antiDistill.table.requestId')" @keyup.enter="loadRecords(1)" />
            <button type="button" class="btn btn-secondary whitespace-nowrap" data-test="record-filter-apply" @click="loadRecords(1)">{{ t('admin.antiDistill.filters.apply') }}</button>
            <router-link to="/admin/risk-control?result=distill" class="btn btn-secondary whitespace-nowrap">{{ t('admin.antiDistill.viewInAudit') }}</router-link>
          </div>
        </div>
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-100 dark:divide-dark-700" data-test="anti-distill-records">
            <thead class="bg-gray-50 dark:bg-dark-900/40">
              <tr class="text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                <th class="px-5 py-3">{{ t('admin.antiDistill.table.time') }}</th>
                <th class="px-5 py-3">{{ t('admin.antiDistill.table.user') }}</th>
                <th class="px-5 py-3">{{ t('admin.antiDistill.table.action') }}</th>
                <th class="px-5 py-3">{{ t('admin.antiDistill.table.reason') }}</th>
                <th class="px-5 py-3">{{ t('admin.antiDistill.table.points') }}</th>
                <th class="px-5 py-3">{{ t('admin.antiDistill.table.excerpt') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-800 dark:bg-dark-800">
              <tr v-if="records.length === 0">
                <td colspan="6" class="px-5 py-10 text-center text-sm text-gray-500 dark:text-gray-400">{{ recordsLoading ? t('common.loading') : t('admin.antiDistill.table.empty') }}</td>
              </tr>
              <tr v-for="row in records" :key="row.id" class="cursor-pointer hover:bg-gray-50 dark:hover:bg-dark-700/60" @click="detailRow = row">
                <td class="whitespace-nowrap px-5 py-3 text-sm text-gray-700 dark:text-gray-300">
                  <div>{{ formatDateTime(row.created_at) }}</div>
                  <div class="font-mono text-xs text-gray-400">{{ row.request_id || '-' }}</div>
                </td>
                <td class="whitespace-nowrap px-5 py-3 text-sm text-gray-700 dark:text-gray-300">
                  <div>{{ row.user_email || '-' }}</div>
                  <div class="text-xs text-gray-400">{{ row.api_key_name || '-' }} · {{ row.group_name || '-' }}</div>
                </td>
                <td class="whitespace-nowrap px-5 py-3">
                  <span class="inline-flex rounded-md px-2 py-1 text-xs font-medium" :class="antiDistillToneClass(describe(row).tone)">{{ describe(row).label }}</span>
                </td>
                <td class="max-w-md px-5 py-3 text-sm text-gray-700 dark:text-gray-300"><div class="line-clamp-2" :title="describe(row).reason">{{ describe(row).reason }}</div></td>
                <td class="whitespace-nowrap px-5 py-3 text-sm text-gray-700 dark:text-gray-300">{{ row.violation_count || '-' }}</td>
                <td class="max-w-sm px-5 py-3 text-sm text-gray-500 dark:text-gray-400"><div class="truncate">{{ row.input_excerpt || '-' }}</div></td>
              </tr>
            </tbody>
          </table>
        </div>
        <Pagination
          v-if="recordsTotal > 0"
          :page="recordsPage"
          :total="recordsTotal"
          :page-size="recordsPageSize"
          @update:page="loadRecords"
          @update:pageSize="onPageSizeChange"
        />
      </section>
    </div>

    <AntiDistillRecordDialog :row="detailRow" @close="detailRow = null" @terminal-blocked="terminalList?.reload()" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Pagination from '@/components/common/Pagination.vue'
import AntiDistillRecordDialog from './AntiDistillRecordDialog.vue'
import AntiDistillTerminalBlocklist from './AntiDistillTerminalBlocklist.vue'
import { adminAPI } from '@/api/admin'
import type { AntiDistillStatus } from '@/api/admin/antiDistill'
import type { ContentModerationLog } from '@/api/admin/riskControl'
import type { SelectOption } from '@/types'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime as formatDateTimeValue } from '@/utils/format'
import { antiDistillToneClass, describeAntiDistillLog } from '@/utils/antiDistillLog'
import {
  AntiDistillFormError,
  buildAntiDistillPreview,
  fromAntiDistillForm,
  toAntiDistillForm,
  type AntiDistillForm,
} from './form'

type BoolKey = { [K in keyof AntiDistillForm]: AntiDistillForm[K] extends boolean ? K : never }[keyof AntiDistillForm]
type NumberOrListKey = { [K in keyof AntiDistillForm]: AntiDistillForm[K] extends number | string ? K : never }[keyof AntiDistillForm]

interface FieldDef {
  key: NumberOrListKey
  label: string
  hint?: string
  min?: number
  max?: number
  step?: number
  list?: boolean
  visible?: () => boolean
}

const { t } = useI18n()
const appStore = useAppStore()

const status = ref<AntiDistillStatus | null>(null)
const form = ref<AntiDistillForm | null>(null)
const loading = ref(false)
const saving = ref(false)
const releasing = ref<number | null>(null)
const fingerprintInput = ref('')
const deletingFingerprint = ref(false)
const terminalList = ref<InstanceType<typeof AntiDistillTerminalBlocklist> | null>(null)
const records = ref<ContentModerationLog[]>([])
const recordsLoading = ref(false)
const recordsPage = ref(1)
const recordsPageSize = ref(20)
const recordsTotal = ref(0)
const search = ref('')
const recordType = ref('distill')
const recordUser = ref('')
const statsRange = ref('today')
const detailRow = ref<ContentModerationLog | null>(null)

const toggleLabels: Record<BoolKey, string> = {
  enabled: 'admin.antiDistill.fields.enabled',
  block_invalid_params: 'admin.antiDistill.fields.blockInvalidParams',
  prompt_rules_enabled: 'admin.antiDistill.fields.promptRules',
  fingerprint_enabled: 'admin.antiDistill.fields.fingerprint',
  penalties_enabled: 'admin.antiDistill.fields.penaltiesEnabled',
  device_penalty_enabled: 'admin.antiDistill.fields.devicePenalty',
  device_cooldown_on_refusal: 'admin.antiDistill.fields.deviceCooldownOnRefusal',
  refusal_similarity_enabled: 'admin.antiDistill.fields.refusalSimilarity',
  safeguard_learning_enabled: 'admin.antiDistill.fields.safeguardLearning',
  frontier_learning_enabled: 'admin.antiDistill.fields.frontierLearning',
  frontier_penalty_enabled: 'admin.antiDistill.fields.frontierPenalty',
  breaker_enabled: 'admin.antiDistill.fields.breaker',
  jev_flag_penalty: 'admin.antiDistill.fields.jevFlagPenalty',
  email_enabled: 'admin.antiDistill.fields.emailEnabled',
  email_on_suspend: 'admin.antiDistill.fields.emailOnSuspend',
  email_on_charge: 'admin.antiDistill.fields.emailOnCharge',
  suspend_enabled: 'admin.antiDistill.fields.suspendEnabled',
  suspend_stack: 'admin.antiDistill.fields.suspendStack',
  reset_points_after_suspend: 'admin.antiDistill.fields.resetAfterSuspend',
  charge_enabled: 'admin.antiDistill.fields.chargeEnabled',
  reset_points_after_charge: 'admin.antiDistill.fields.resetAfterCharge',
  exempt_admins: 'admin.antiDistill.fields.exemptAdmins',
  risk_enabled: 'admin.antiDistill.sections.risk',
  jev_enabled: 'admin.antiDistill.sections.jev',
  jev_penalty_review: 'admin.antiDistill.fields.jevPenaltyReview',
}

const detectionToggles: BoolKey[] = ['enabled', 'block_invalid_params', 'prompt_rules_enabled', 'fingerprint_enabled', 'refusal_similarity_enabled', 'safeguard_learning_enabled', 'frontier_learning_enabled', 'breaker_enabled']

const riskFields: FieldDef[] = [
  { key: 'risk_observe_score', label: 'admin.antiDistill.fields.riskObserveScore', min: 1, max: 100 },
  { key: 'risk_block_score', label: 'admin.antiDistill.fields.riskBlockScore', hint: 'admin.antiDistill.fields.riskBlockScoreHint', min: 0, max: 100 },
  { key: 'points_risk', label: 'admin.antiDistill.fields.pointsRisk', min: 0, max: 100 },
  { key: 'risk_window_minutes', label: 'admin.antiDistill.fields.riskWindow', min: 5, max: 1440 },
  { key: 'risk_template_min', label: 'admin.antiDistill.fields.riskTemplateMin', hint: 'admin.antiDistill.fields.riskTemplateMinHint', min: 2 },
  { key: 'risk_duplicate_min', label: 'admin.antiDistill.fields.riskDuplicateMin', min: 2 },
  { key: 'risk_model_fanout_min', label: 'admin.antiDistill.fields.riskModelFanoutMin', hint: 'admin.antiDistill.fields.riskModelFanoutMinHint', min: 0, max: 100 },
]
const jevReady = computed(() => (status.value?.jev_keys || 0) > 0 || (status.value?.jev_accounts || 0) > 0)

const jevFields: FieldDef[] = [
  { key: 'jev_sample_percent', label: 'admin.antiDistill.fields.jevSamplePercent', hint: 'admin.antiDistill.fields.jevSamplePercentHint', min: 0, max: 100 },
  { key: 'jev_min_score', label: 'admin.antiDistill.fields.jevMinScore', min: 0, max: 100 },
  { key: 'jev_max_score', label: 'admin.antiDistill.fields.jevMaxScore', min: 0, max: 100 },
  { key: 'jev_adjust', label: 'admin.antiDistill.fields.jevAdjust', hint: 'admin.antiDistill.fields.jevAdjustHint', min: 0, max: 50 },
  { key: 'jev_daily_limit', label: 'admin.antiDistill.fields.jevDailyLimit', min: 1 },
  { key: 'jev_per_template_limit', label: 'admin.antiDistill.fields.jevPerTemplateLimit', min: 1, max: 1000 },
]
const riskWeightKeys = ['template_reuse', 'duplicate', 'single_turn', 'no_tools', 'exam_style', 'long_output', 'cache_control', 'multi_turn', 'agent_client', 'forged_identity', 'version_mismatch', 'think_harvest', 'contest_harvest', 'model_fanout'] as const

const deviceCooldownFields: FieldDef[] = [
  { key: 'device_cooldown_strikes', label: 'admin.antiDistill.fields.deviceCooldownStrikes', hint: 'admin.antiDistill.fields.deviceCooldownStrikesHint', min: 0, max: 100 },
  { key: 'device_cooldown_window_minutes', label: 'admin.antiDistill.fields.deviceCooldownWindow', min: 5, max: 1440 },
  { key: 'device_cooldown_minutes', label: 'admin.antiDistill.fields.deviceCooldownMinutes', min: 1, max: 1440 },
]

const pointFields: FieldDef[] = [
  { key: 'points_prompt', label: 'admin.antiDistill.fields.pointsPrompt', min: 0, max: 100 },
  { key: 'points_upstream_refusal', label: 'admin.antiDistill.fields.pointsUpstream', min: 0, max: 100 },
  { key: 'points_safeguard', label: 'admin.antiDistill.fields.pointsSafeguard', hint: 'admin.antiDistill.fields.pointsSafeguardHint', min: 0, max: 100 },
  { key: 'points_frontier', label: 'admin.antiDistill.fields.pointsFrontier', min: 0, max: 100 },
  { key: 'points_fingerprint', label: 'admin.antiDistill.fields.pointsFingerprint', min: 0, max: 100 },
  { key: 'points_param', label: 'admin.antiDistill.fields.pointsParam', min: 0, max: 100 },
  { key: 'points_window_hours', label: 'admin.antiDistill.fields.pointsWindow', min: 1, max: 720 },
]

const penaltyGroups = computed<Array<{ title: string; toggle: BoolKey; hint?: string; fields: FieldDef[]; toggles: BoolKey[] }>>(() => [
  {
    title: 'admin.antiDistill.sections.email',
    toggle: 'email_enabled',
    fields: [
      { key: 'warn_points', label: 'admin.antiDistill.fields.warnPoints', hint: 'admin.antiDistill.fields.warnPointsHint', min: 1 },
      { key: 'email_max_per_hour', label: 'admin.antiDistill.fields.emailMaxPerHour', min: 1, max: 60 },
    ],
    toggles: ['email_on_suspend', 'email_on_charge'],
  },
  {
    title: 'admin.antiDistill.sections.suspend',
    toggle: 'suspend_enabled',
    fields: [
      { key: 'suspend_points', label: 'admin.antiDistill.fields.suspendPoints', min: 1 },
      { key: 'suspend_minutes', label: 'admin.antiDistill.fields.suspendMinutes', hint: 'admin.antiDistill.fields.suspendMinutesHint', list: true },
      { key: 'suspend_history_days', label: 'admin.antiDistill.fields.suspendHistoryDays', min: 1, max: 90 },
    ],
    toggles: ['suspend_stack', 'reset_points_after_suspend'],
  },
  {
    title: 'admin.antiDistill.sections.charge',
    toggle: 'charge_enabled',
    hint: 'admin.antiDistill.sections.chargeHint',
    fields: [
      { key: 'charge_points', label: 'admin.antiDistill.fields.chargePoints', min: 1 },
      { key: 'charge_after_suspensions', label: 'admin.antiDistill.fields.chargeAfterSuspensions', hint: 'admin.antiDistill.fields.chargeAfterSuspensionsHint', min: 0, max: 100 },
      { key: 'charge_amount', label: 'admin.antiDistill.fields.chargeAmount', min: 0, step: 0.01, visible: () => form.value?.charge_mode !== 'ladder' },
      { key: 'charge_ladder', label: 'admin.antiDistill.fields.chargeLadder', hint: 'admin.antiDistill.fields.chargeLadderHint', list: true, visible: () => form.value?.charge_mode === 'ladder' },
      { key: 'charge_history_days', label: 'admin.antiDistill.fields.chargeHistoryDays', min: 1, max: 365, visible: () => form.value?.charge_mode === 'ladder' },
      { key: 'charge_cooldown_hours', label: 'admin.antiDistill.fields.chargeCooldownHours', min: 1, max: 720 },
      { key: 'charge_suspend_hours', label: 'admin.antiDistill.fields.chargeSuspendHours', hint: 'admin.antiDistill.fields.chargeSuspendHoursHint', min: 0, max: 720 },
    ],
    toggles: ['reset_points_after_charge'],
  },
])

const modeOptions = computed<SelectOption[]>(() => [
  { value: 'enforce', label: t('admin.antiDistill.mode.enforce') },
  { value: 'observe', label: t('admin.antiDistill.mode.observe') },
])

const chargeModeOptions = computed<SelectOption[]>(() => [
  { value: 'fixed', label: t('admin.antiDistill.chargeModes.fixed') },
  { value: 'ladder', label: t('admin.antiDistill.chargeModes.ladder') },
])

const previewLines = computed(() => {
  if (!form.value) return []
  try {
    return buildAntiDistillPreview(fromAntiDistillForm(form.value), t)
  } catch {
    return buildAntiDistillPreview({ ...fromAntiDistillForm({ ...form.value, suspend_minutes: '', charge_ladder: '', group_ids: '', exempt_user_ids: '' }) }, t)
  }
})

const recordTypeOptions = computed<SelectOption[]>(() => [
  { value: 'distill', label: t('admin.antiDistill.filters.all') },
  { value: 'distill_observe', label: t('admin.antiDistill.filters.observe') },
  { value: 'distill_block', label: t('admin.antiDistill.filters.block') },
  { value: 'distill_jev', label: t('admin.antiDistill.filters.jev') },
  { value: 'distill_points', label: t('admin.antiDistill.filters.points') },
  { value: 'distill_penalty', label: t('admin.antiDistill.filters.penalty') },
])

const dailyStats = computed(() => status.value?.daily || [])

const statsRangeOptions = computed<SelectOption[]>(() => {
  const days = dailyStats.value
  const options: SelectOption[] = days.map((d, i) => ({
    value: d.date,
    label: i === 0 ? t('admin.antiDistill.stats.today', { date: d.date }) : i === 1 ? t('admin.antiDistill.stats.yesterday', { date: d.date }) : d.date,
  }))
  if (options.length > 0) options[0] = { ...options[0], value: 'today' }
  options.push({ value: 'week', label: t('admin.antiDistill.stats.last7Days') })
  return options
})

const selectedStats = computed(() => {
  const days = dailyStats.value
  if (days.length === 0) {
    return { checked: status.value?.checked || 0, blocked: status.value?.blocked || 0, jev_reviewed: status.value?.jev_reviewed || 0 }
  }
  if (statsRange.value === 'week') {
    return days.reduce((acc, d) => ({ checked: acc.checked + d.checked, blocked: acc.blocked + d.blocked, jev_reviewed: acc.jev_reviewed + d.jev_reviewed }), { checked: 0, blocked: 0, jev_reviewed: 0 })
  }
  const day = statsRange.value === 'today' ? days[0] : days.find((d) => d.date === statsRange.value) || days[0]
  return { checked: day.checked, blocked: day.blocked, jev_reviewed: day.jev_reviewed }
})

const jevRatio = computed(() => {
  const checked = selectedStats.value.checked
  if (!checked) return '0'
  const pct = (selectedStats.value.jev_reviewed / checked) * 100
  return pct >= 10 ? pct.toFixed(0) : pct.toFixed(1)
})

const statsRangeLabel = computed(() => {
  if (dailyStats.value.length === 0) return t('admin.antiDistill.stats.sinceRestart')
  if (statsRange.value === 'week') return t('admin.antiDistill.stats.last7Days')
  return statsRange.value === 'today' ? t('admin.antiDistill.stats.todayShort') : statsRange.value
})

function recordUserParams(): { user_id?: number; user_email?: string } {
  const raw = recordUser.value.trim()
  if (!raw) return {}
  const uid = raw.replace(/^uid[:：\s]*/i, '')
  if (/^\d+$/.test(uid)) return { user_id: Number(uid) }
  return { user_email: raw }
}

function filterRecords(type: string) {
  recordType.value = type
  loadRecords(1)
}

const describeCache = new WeakMap<ContentModerationLog, ReturnType<typeof describeAntiDistillLog>>()
function describe(row: ContentModerationLog) {
  let v = describeCache.get(row)
  if (!v) {
    v = describeAntiDistillLog(row, t)
    describeCache.set(row, v)
  }
  return v
}

function formatDateTime(value: string) {
  return formatDateTimeValue(value)
}

async function loadStatus() {
  loading.value = true
  try {
    status.value = await adminAPI.antiDistill.getStatus()
    form.value = toAntiDistillForm(status.value.config)
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.antiDistill.loadFailed')))
  } finally {
    loading.value = false
  }
}

async function loadRecords(page = recordsPage.value) {
  recordsLoading.value = true
  try {
    const result = await adminAPI.riskControl.listLogs({
      result: recordType.value || 'distill',
      page,
      page_size: recordsPageSize.value,
      search: search.value.trim() || undefined,
      ...recordUserParams(),
    })
    records.value = result.items
    recordsTotal.value = result.total
    recordsPage.value = result.page
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.riskControl.logsFailed')))
  } finally {
    recordsLoading.value = false
  }
}

function onPageSizeChange(size: number) {
  recordsPageSize.value = size
  loadRecords(1)
}

async function refreshAll() {
  await Promise.all([loadStatus(), loadRecords()])
}

async function save() {
  if (!form.value) return
  let payload
  try {
    payload = fromAntiDistillForm(form.value)
  } catch (err: unknown) {
    if (err instanceof AntiDistillFormError) {
      const labels: Record<string, string> = {
        group_ids: 'admin.antiDistill.fields.groupIds',
        exempt_user_ids: 'admin.antiDistill.fields.exemptUserIds',
        suspend_minutes: 'admin.antiDistill.fields.suspendMinutes',
        charge_ladder: 'admin.antiDistill.fields.chargeLadder',
      }
      appStore.showError(t('admin.antiDistill.invalidList', { field: t(labels[err.field]) }))
      return
    }
    throw err
  }
  saving.value = true
  try {
    const saved = await adminAPI.antiDistill.updateConfig(payload)
    form.value = toAntiDistillForm(saved)
    if (status.value) status.value = { ...status.value, config: saved }
    appStore.showSuccess(t('admin.antiDistill.saved'))
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.antiDistill.saveFailed')))
  } finally {
    saving.value = false
  }
}

async function release(userID: number) {
  releasing.value = userID
  try {
    await adminAPI.antiDistill.releaseUser(userID)
    appStore.showSuccess(t('admin.antiDistill.released'))
    await loadStatus()
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.antiDistill.releaseFailed')))
  } finally {
    releasing.value = null
  }
}

async function removeFingerprint() {
  const fp = fingerprintInput.value.trim().toLowerCase()
  if (!/^[0-9a-f]{64}$/.test(fp)) {
    appStore.showError(t('admin.antiDistill.fingerprintInvalid'))
    return
  }
  deletingFingerprint.value = true
  try {
    const result = await adminAPI.antiDistill.deleteFingerprint(fp)
    if (result.deleted) {
      appStore.showSuccess(t('admin.antiDistill.fingerprintDeleted'))
      fingerprintInput.value = ''
    } else {
      appStore.showError(t('admin.antiDistill.fingerprintNotFound'))
    }
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.antiDistill.fingerprintNotFound')))
  } finally {
    deletingFingerprint.value = false
  }
}

onMounted(refreshAll)
</script>
