<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import type { OpenAIAstraAudioMode } from '@/types'

defineProps<{ bulk?: boolean }>()
const mode = defineModel<OpenAIAstraAudioMode>({ required: true })
const apply = defineModel<boolean>('apply')
const { t } = useI18n()
const hintId = useId()
const options = computed(() => [
  { value: 'auto', label: t('admin.accounts.openai.responsesModeAuto') },
  { value: 'enabled', label: t('admin.accounts.openai.astraAudioEnabled') },
  { value: 'disabled', label: t('admin.accounts.openai.astraAudioDisabled') }
])
</script>

<template>
  <div class="flex flex-col gap-3" :class="{ 'sm:flex-row sm:items-center sm:gap-4': !bulk }">
    <div class="flex flex-1 items-center justify-between gap-4">
      <div>
        <label class="input-label mb-0" :for="bulk ? 'bulk-edit-openai-astra-audio-mode-enabled' : undefined">
          {{ t('admin.accounts.openai.astraAudioMode') }}
        </label>
        <p :id="hintId" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.openai.astraAudioModeDesc') }}
        </p>
      </div>
      <input
        v-if="bulk"
        id="bulk-edit-openai-astra-audio-mode-enabled"
        v-model="apply"
        type="checkbox"
        class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
      />
    </div>
    <div :class="{ 'sm:w-56': !bulk }">
      <Select
        v-model="mode"
        :options="options"
        :disabled="bulk && !apply"
        :aria-label="t('admin.accounts.openai.astraAudioMode')"
        :aria-describedby="hintId"
        :data-testid="bulk ? 'bulk-edit-openai-astra-audio-mode-select' : 'openai-astra-audio-mode-select'"
      />
    </div>
  </div>
</template>
