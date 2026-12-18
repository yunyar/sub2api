<template>
  <div class="border-t border-gray-200 pt-4 dark:border-dark-600" data-test="client-restriction">
    <div class="flex items-center justify-between gap-4">
      <div>
        <label class="input-label mb-0">{{ t('admin.accounts.clientRestriction.title') }}</label>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.clientRestriction.desc') }}</p>
      </div>
      <button
        type="button"
        data-test="client-restriction-toggle"
        :class="[
          'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
          model.enabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
        ]"
        @click="update({ enabled: !model.enabled })"
      >
        <span
          :class="[
            'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
            model.enabled ? 'translate-x-5' : 'translate-x-0'
          ]"
        />
      </button>
    </div>
    <div v-if="model.enabled" class="mt-3 space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
      <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input type="checkbox" :checked="model.claudeCodeOnly" data-test="client-restriction-cc" @change="update({ claudeCodeOnly: ($event.target as HTMLInputElement).checked })" />
        {{ t('admin.accounts.clientRestriction.claudeCodeOnly') }}
      </label>
      <div>
        <label class="input-label text-xs">{{ t('admin.accounts.clientRestriction.minVersion') }}</label>
        <input
          :value="model.minVersion"
          class="input"
          placeholder="2.1.330"
          data-test="client-restriction-version"
          @input="update({ minVersion: ($event.target as HTMLInputElement).value })"
        />
        <p class="input-hint" :class="versionValid ? '' : 'text-red-500'">
          {{ versionValid ? t('admin.accounts.clientRestriction.minVersionHint') : t('admin.accounts.clientRestriction.minVersionInvalid') }}
        </p>
      </div>
      <div>
        <label class="input-label text-xs">{{ t('admin.accounts.clientRestriction.os') }}</label>
        <div class="flex flex-wrap gap-4">
          <label v-for="os in CLIENT_RESTRICTION_OS_OPTIONS" :key="os" class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
            <input type="checkbox" :checked="model.os.includes(os)" :data-test="`client-restriction-os-${os}`" @change="toggleOS(os, ($event.target as HTMLInputElement).checked)" />
            {{ t(`admin.accounts.clientRestriction.osNames.${os}`) }}
          </label>
        </div>
        <p class="input-hint">{{ t('admin.accounts.clientRestriction.osHint') }}</p>
      </div>
      <div>
        <label class="input-label text-xs">{{ t('admin.accounts.clientRestriction.blockedEntrypoints') }}</label>
        <input
          :value="model.blockedEntrypoints"
          class="input"
          placeholder="sdk-ts, claude-desktop-3p"
          data-test="client-restriction-entrypoints"
          @input="update({ blockedEntrypoints: ($event.target as HTMLInputElement).value })"
        />
        <p class="input-hint">{{ t('admin.accounts.clientRestriction.blockedEntrypointsHint') }}</p>
      </div>
      <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.clientRestriction.fallbackNote') }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CLIENT_RESTRICTION_OS_OPTIONS, isValidClientVersion, type ClientRestrictionState } from './clientRestriction'

const props = defineProps<{ modelValue: ClientRestrictionState }>()
const emit = defineEmits<{ (e: 'update:modelValue', value: ClientRestrictionState): void }>()
const { t } = useI18n()

const model = computed(() => props.modelValue)
const versionValid = computed(() => isValidClientVersion(props.modelValue.minVersion))

function update(patch: Partial<ClientRestrictionState>) {
  emit('update:modelValue', { ...props.modelValue, ...patch })
}

function toggleOS(os: string, checked: boolean) {
  const next = props.modelValue.os.filter((v) => v !== os)
  if (checked) next.push(os)
  update({ os: next })
}
</script>
