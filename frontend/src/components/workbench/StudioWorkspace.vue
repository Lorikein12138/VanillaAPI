<template>
  <div class="wb wb-shell">
    <header class="wb-header">
      <nav class="wb-tabs" :aria-label="t('workbench.title')">
        <button v-for="key in panels" :key="key" class="wb-btn" :data-panel="key"
          :aria-pressed="s.panel === key" @click="s.navigate(key)">
          <Icon :name="icons[key]" /><span>{{ t('workbench.' + key) }}</span>
        </button>
      </nav>
      <RouterLink v-if="!recordsOnly && s.balance != null" class="wb-wallet" to="/usage?source=workbench">
        <Icon name="creditCard" /> {{ t('workbench.balance') }} <b :title="money(s.balance)">{{ wallet(s.balance) }}</b>
      </RouterLink>
      <RouterLink v-if="recordsOnly" class="wb-btn" to="/profile"><Icon name="arrowLeft" />{{ t('nav.profile') }}</RouterLink>
    </header>

    <div v-if="s.error" class="wb-banner wb-warn" role="alert">
      <Icon name="exclamationCircle" /><span>{{ t('workbench.error.' + s.error) }}</span>
      <button v-if="s.error === 'conflict'" class="wb-btn" @click="s.navigate('drafts')">{{ t('workbench.drafts') }}</button>
      <button class="wb-btn" :aria-label="t('workbench.close')" @click="s.error = ''"><Icon name="x" /></button>
    </div>
    <div v-if="s.notice" class="wb-banner" role="status">
      <Icon name="infoCircle" />{{ t('workbench.' + s.notice) }}
      <button class="wb-btn" :aria-label="t('workbench.close')" @click="s.notice = ''"><Icon name="x" /></button>
    </div>
    <div v-if="s.unresolved && !s.sending && !s.uncertain" class="wb-banner wb-warn" role="status">
      <Icon name="clock" />
      <span>{{ t('workbench.unresolved', { n: s.unresolved }) }}</span>
      <small v-if="s.limitedStorage">{{ t('workbench.limitedStorage') }}</small>
      <button class="wb-btn" data-action="recover" :disabled="s.recovering" @click="s.recover">
        <Icon name="refresh" />{{ t(s.recovering ? 'common.loading' : 'workbench.recover') }}
      </button>
      <RouterLink class="wb-btn" to="/usage?source=workbench">{{ t('workbench.bill') }}</RouterLink>
    </div>
    <template v-if="!recordsOnly">
      <div v-if="s.loading && !s.options.length" class="wb-empty" role="status">{{ t('common.loading') }}</div>
      <EditorPanel v-else-if="s.panel === 'create'" />
      <KeepAlive>
        <ToolsPanel v-if="s.panel === 'tools'" />
        <CanvasPanel v-else-if="s.panel === 'canvas'" />
      </KeepAlive>
      <BaseDialog :show="!!s.replacement" :title="t('workbench.replace')" width="narrow" @close="s.replacement = undefined">
        <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('workbench.replaceHint') }}</p>
        <template #footer>
          <button class="btn btn-secondary" @click="s.replacement = undefined">{{ t('common.cancel') }}</button>
          <button v-if="s.replacement" class="btn btn-primary" @click="s.replace(s.replacement)">{{ t('workbench.replace') }}</button>
        </template>
      </BaseDialog>
      <QuoteDialog />
    </template>

    <LibraryPanel v-if="['history','files','drafts'].includes(s.panel)" />
    <ConversationDialog />
    <BaseDialog :show="!!lib.deleting" :title="t('workbench.remove')" width="narrow" @close="!lib.pending && (lib.deleting = undefined)">
      <div class="wb wb-stack" v-if="lib.deleting">
        <b class="wb-break">{{ lib.deleting.name }}</b>
        <p>{{ t('workbench.deleteHint') }}</p>
      </div>
      <template #footer>
        <button class="btn btn-secondary" :disabled="lib.pending" @click="lib.deleting = undefined">{{ t('common.cancel') }}</button>
        <button class="btn btn-danger" data-action="confirm-delete" :disabled="lib.pending" @click="lib.remove">{{ t('workbench.remove') }}</button>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, provide, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { createWorkbench, studioKey, type Panel } from './useWorkbench'
import { money, wallet } from './creation'
import EditorPanel from './EditorPanel.vue'
import ToolsPanel from './ToolsPanel.vue'
import CanvasPanel from './CanvasPanel.vue'
import QuoteDialog from './QuoteDialog.vue'
import LibraryPanel from './LibraryPanel.vue'
import ConversationDialog from './ConversationDialog.vue'
import './studio.css'

const props = defineProps<{ recordsOnly: boolean }>()
const emit = defineEmits<{ disabled: []; prompt: [value: string] }>()
const { t } = useI18n()
const s = createWorkbench(props.recordsOnly, () => emit('disabled'))
provide(studioKey, s)
watch(() => s.input.prompt, value => emit('prompt', value))
const lib = s.collection
const icons = { create: 'sparkles', history: 'clock', files: 'inbox', drafts: 'cloud', tools: 'grid', canvas: 'cube' } as const
const panels = computed<Panel[]>(() => props.recordsOnly
  ? ['history', 'files', 'drafts']
  : ['create', 'tools', 'canvas', 'history', 'files', 'drafts'])
</script>
