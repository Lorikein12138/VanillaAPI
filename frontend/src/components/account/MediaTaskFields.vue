<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'

defineProps<{ platform: string }>()
const audioSpeech = defineModel<boolean>('audioSpeech', { required: true })
const imageTasks = defineModel<boolean>('imageTasks', { required: true })
const videoGenerations = defineModel<boolean>('videoGenerations', { required: true })
const { t } = useI18n()
</script>

<template>
  <div
    v-if="platform === 'openai'"
    class="flex items-start justify-between gap-4 border-t border-gray-200 pt-4 dark:border-dark-600"
  >
    <div>
      <label class="input-label mb-0">{{ t('admin.accounts.openai.audioSpeech') }}</label>
      <p class="input-hint">{{ t('admin.accounts.openai.audioSpeechDesc') }}</p>
    </div>
    <Toggle v-model="audioSpeech" data-testid="openai-audio-speech-enabled" :aria-label="t('admin.accounts.openai.audioSpeech')" />
  </div>

  <div
    v-if="platform === 'openai'"
    class="flex items-start justify-between gap-4 border-t border-gray-200 pt-4 dark:border-dark-600"
  >
    <div>
      <label class="input-label mb-0">{{ t('admin.accounts.openai.imageTasks') }}</label>
      <p class="input-hint">{{ t('admin.accounts.openai.imageTasksDesc') }}</p>
    </div>
    <Toggle v-model="imageTasks" data-testid="openai-image-tasks-enabled" :aria-label="t('admin.accounts.openai.imageTasks')" />
  </div>

  <div
    v-if="platform === 'openai' || platform === 'grok'"
    class="flex items-start justify-between gap-4 border-t border-gray-200 pt-4 dark:border-dark-600"
  >
    <div>
      <label class="input-label mb-0">{{ t('admin.accounts.openai.videoGenerations') }}</label>
      <p class="input-hint">{{ t('admin.accounts.openai.videoGenerationsDesc') }}</p>
    </div>
    <Toggle v-model="videoGenerations" data-testid="openai-video-generations-enabled" :aria-label="t('admin.accounts.openai.videoGenerations')" />
  </div>
</template>
