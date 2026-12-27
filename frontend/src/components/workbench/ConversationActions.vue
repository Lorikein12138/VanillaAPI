<template>
  <div class="wb-row wb-chat-actions">
    <button class="wb-btn wb-choice" data-action="export-conversation" :disabled="!!chats.exporting"
      @click="chats.saveFile(item)"><Icon name="download" size="sm" />
      {{ t(chats.exporting === item.id ? 'common.loading' : 'workbench.exportChat') }}
    </button>
    <button v-if="!s.recordsOnly" class="wb-btn" data-action="rename-conversation" :disabled="chats.busy"
      @click="chats.begin('rename', item)"><Icon name="edit" size="sm" />{{ t('workbench.renameChat') }}</button>
    <button v-if="!s.recordsOnly" class="wb-btn" data-action="favorite-conversation" :aria-pressed="item.favorite"
      :title="t('workbench.favoriteHint')" :disabled="chats.busy" @click="chats.favorite(item)">
      <Icon name="badge" size="sm" />{{ t(item.favorite ? 'workbench.unfavorite' : 'workbench.favorite') }}
    </button>
    <button class="wb-btn wb-danger" data-action="delete-conversation" :disabled="chats.busy || !!item.active_job_id"
      @click="chats.begin('delete', item)"><Icon name="trash" size="sm" />{{ t('workbench.removeChat') }}</button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { Conversation } from '@/api/workbench'
import { useWorkbench } from './useWorkbench'

defineProps<{ item: Conversation }>()
const { t } = useI18n()
const s = useWorkbench()
const chats = s.conversations
</script>
