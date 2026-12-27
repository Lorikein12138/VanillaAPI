<template>
  <BaseDialog :show="!!action" :title="t(renaming ? 'workbench.renameChat' : 'workbench.removeChat')"
    width="narrow" :show-close-button="!chats.busy" @close="close">
    <div v-if="action" class="wb wb-stack">
      <template v-if="renaming">
        <label for="conversation-title">{{ t('workbench.chatTitle') }}</label>
        <input id="conversation-title" v-model="chats.title" class="wb-input" :disabled="chats.busy"
          :aria-invalid="!chats.validTitle" aria-describedby="chat-title-length" @keydown.enter.prevent="submit" />
        <small id="chat-title-length" :class="{ 'wb-danger': !chats.validTitle }">{{ lengthOf(chats.title.trim()) }} / 80</small>
      </template>
      <template v-else>
        <b class="wb-break">{{ action.item.title }}</b>
        <p>{{ t('workbench.deleteChatHint', { n: action.item.revision }) }}</p>
      </template>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="chats.busy" @click="close">{{ t('common.cancel') }}</button>
      <button type="button" class="btn" :class="renaming ? 'btn-primary' : 'btn-danger'"
        :data-action="renaming ? 'confirm-rename' : 'confirm-delete-conversation'"
        :disabled="chats.busy || (renaming && !chats.validTitle)" @click="chats.confirm">
        {{ t(renaming ? 'common.save' : 'workbench.removeChat') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { lengthOf } from './creation'
import { useWorkbench } from './useWorkbench'

const { t } = useI18n()
const chats = useWorkbench().conversations
const action = computed(() => chats.action)
const renaming = computed(() => action.value?.type === 'rename')
function close() {
  if (!chats.busy) chats.action = undefined
}
function submit(event: KeyboardEvent) {
  if (!event.isComposing && renaming.value) void chats.confirm()
}
</script>
