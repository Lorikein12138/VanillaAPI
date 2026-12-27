<template>
  <div class="wb-retention" :data-retention="place">
    <Icon name="download" size="sm" />
    <div>
      <strong>{{ t('workbench.saveNow') + ' ' }}</strong>
      <template v-if="place === 'history' || (place !== 'files' && s.kind === 'text')">
        {{ t('workbench.chatRetention', { count: storage?.max_conversations ?? 10, days: storage?.conversation_retention_days ?? 7 }) + ' ' }}
      </template>
      <template v-if="place === 'history' || place === 'files' || s.kind !== 'text'">
        {{ t('workbench.retention', { count, days }) }}
      </template>
      <p v-if="place === 'history'">{{ t('workbench.rotation') }} {{ t('workbench.favoriteHint') }} {{ t('workbench.billingSeparate') }}</p>
      <p v-if="place === 'files'">{{ t('workbench.uploadRetention', { days: storage?.upload_retention_days ?? 30 }) }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useWorkbench } from './useWorkbench'

defineProps<{ place: 'editor' | 'quote' | 'history' | 'files' }>()
const { t } = useI18n()
const s = useWorkbench()
const storage = computed(() => s.collection.storage)
const count = computed(() => storage.value?.max_generations ?? 10)
// Legacy catalogs reported upload retention as the single retention_days field.
const days = computed(() => storage.value?.max_generations == null ? 7 : storage.value.retention_days)
</script>
