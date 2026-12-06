<template>
  <div class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-3">
    <div class="flex items-center justify-between">
      <div>
        <label class="input-label mb-0">{{ t('admin.accounts.autoPauseProbe.title') }}</label>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.autoPauseProbe.hint') }}</p>
      </div>
      <Toggle :model-value="modelValue.enabled" @update:model-value="update({ enabled: $event })" />
    </div>
    <div v-if="modelValue.enabled" class="grid gap-3 sm:grid-cols-3">
      <label class="block">
        <span class="input-label">{{ t('admin.accounts.autoPauseProbe.threshold') }}</span>
        <input
          type="number"
          min="1"
          max="1000"
          class="input"
          :value="modelValue.threshold"
          @input="update({ threshold: Number(($event.target as HTMLInputElement).value) })"
        />
        <span class="input-hint">{{ t('admin.accounts.autoPauseProbe.thresholdHint') }}</span>
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.accounts.autoPauseProbe.interval') }}</span>
        <input
          type="number"
          min="10"
          max="86400"
          class="input"
          :value="modelValue.intervalSeconds"
          @input="update({ intervalSeconds: Number(($event.target as HTMLInputElement).value) })"
        />
        <span class="input-hint">{{ t('admin.accounts.autoPauseProbe.intervalHint') }}</span>
      </label>
      <label class="block">
        <span class="input-label">{{ t('admin.accounts.autoPauseProbe.model') }}</span>
        <input
          type="text"
          class="input"
          :value="modelValue.model"
          :placeholder="t('admin.accounts.autoPauseProbe.modelPlaceholder')"
          @input="update({ model: ($event.target as HTMLInputElement).value })"
        />
      </label>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import type { AutoPauseProbeForm } from './autoPauseProbe'

const props = defineProps<{ modelValue: AutoPauseProbeForm }>()
const emit = defineEmits<{ (e: 'update:modelValue', value: AutoPauseProbeForm): void }>()
const { t } = useI18n()

function update(patch: Partial<AutoPauseProbeForm>) {
  emit('update:modelValue', { ...props.modelValue, ...patch })
}
</script>
