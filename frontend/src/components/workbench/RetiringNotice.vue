<template>
  <div class="wb-banner wb-warn" role="status" data-retiring>
    <Icon name="exclamationCircle" />
    <span class="wb-grow wb-break">{{ t('workbench.retiring', { title: item.title }) }}</span>
    <button type="button" class="wb-btn wb-choice" :disabled="!!chats.exporting || s.sending" data-action="export-conversation"
      @click="chats.saveFile(item)"><Icon name="download" size="sm" />{{ t('workbench.exportChat') }}</button>
    <small v-if="s.intent && s.error" role="alert">{{ t('workbench.error.' + s.error) }}</small>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Conversation } from '@/api/workbench'
import Icon from '@/components/icons/Icon.vue'
import { useWorkbench } from './useWorkbench'

defineProps<{ item: Conversation }>()
const { t } = useI18n()
const s = useWorkbench()
const chats = s.conversations
</script>
