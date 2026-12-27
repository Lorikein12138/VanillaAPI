<template>
  <header class="wb-toolbar" @keydown.esc="dismiss(true)">
    <div class="wb-bar-start">
      <button class="wb-btn wb-menu" aria-controls="studio-rail" :aria-expanded="drawer" :title="t('workbench.openNavigation')"
        :aria-label="t('workbench.openNavigation')" @click="emit('models')"><Icon name="menu" /></button>
      <template v-if="s.panel === 'create'">
        <button class="wb-btn wb-new" data-action="new-conversation" :disabled="s.locked"
          :title="t(s.kind === 'text' ? 'workbench.newChat' : 'workbench.new')"
          :aria-label="t(s.kind === 'text' ? 'workbench.newChat' : 'workbench.new')" @click="s.clear">
          <Icon name="plus" /><span>{{ t('workbench.new') }}</span>
        </button>
        <button class="wb-btn wb-history-nav" data-panel="history" :title="t('workbench.history')"
          :aria-label="t('workbench.history')" @click="s.navigate('history')">
          <Icon name="clock" /><span>{{ t('workbench.showHistory') }}</span>
        </button>
        <template v-if="s.kind === 'text'">
          <button class="wb-btn wb-recent-trigger" :aria-expanded="menu === 'recent'" aria-controls="studio-recent"
            :aria-label="t('workbench.recentChats')" :title="t('workbench.recentChats')" @click="toggle('recent', $event)">
            <Icon name="chevronDown" size="sm" />
          </button>
          <div v-show="menu === 'recent'" id="studio-recent" class="wb-pop wb-recent">
            <div class="wb-between">
              <b>{{ t('workbench.recentChats') }}</b>
              <button class="wb-btn" :disabled="chats.loading" :aria-label="t('workbench.refreshChats')" @click="chats.refresh">
                <Icon name="refresh" size="sm" />
              </button>
            </div>
            <small v-if="!chats.items.length">{{ t(chats.loading ? 'common.loading' : 'workbench.firstReply') }}</small>
            <button v-for="row in chats.items" :key="row.id" :aria-pressed="row.id === current?.id"
              :data-conversation="row.id" :title="row.title" :disabled="s.locked" @click="dismiss(); s.openConversation(row)">
              <Icon :name="row.favorite ? 'badge' : 'chat'" size="sm" />
              <span class="wb-ellipsis">
                <b class="wb-ellipsis">{{ row.title }}</b>
                <small>{{ t('workbench.totalTurns', { n: row.revision }) }} · {{ date(row.last_active_at) }}</small>
              </span>
              <span v-if="row.active_job_id" class="wb-progress" :aria-label="t('workbench.status.processing')"></span>
            </button>
          </div>
        </template>
      </template>
      <button v-else class="wb-btn" :aria-label="t('workbench.create')" @click="s.navigate('create')">
        <Icon name="arrowLeft" /><span>{{ t('workbench.create') }}</span>
      </button>
    </div>
    <button v-if="s.panel === 'create'" class="wb-selected" :title="s.option ? s.option.group_name + ' · ' + s.option.model : t('workbench.chooseModel')"
      :disabled="s.locked" @click="emit('models', true)">
      <span v-if="s.option" class="wb-model-icon" aria-hidden="true"><ModelIcon :model="s.option.model" size="18px" /></span>
      <span class="wb-ellipsis">{{ s.option?.model ?? t('workbench.chooseModel') }}</span>
      <Icon name="chevronDown" size="sm" />
    </button>
    <b v-else class="wb-ellipsis">{{ t('workbench.' + s.panel) }}</b>
    <div class="wb-bar-end">
      <template v-if="current && s.panel === 'create'">
        <button class="wb-btn" :title="t('workbench.chatActions')" :aria-label="t('workbench.chatActions')"
          :aria-expanded="menu === 'actions'" aria-controls="studio-actions" @click="toggle('actions', $event)"><Icon name="more" /></button>
        <div v-show="menu === 'actions'" id="studio-actions" class="wb-pop wb-actions-pop">
          <b class="wb-break">{{ current.title }}</b>
          <small>{{ t('workbench.latestExpiry', { time: date(current.expires_at) }) }}</small>
          <ConversationActions :item="current" @click="dismiss()" />
        </div>
      </template>
      <button class="wb-btn wb-theme" :aria-label="themeTitle" :title="themeTitle" @click="toggleTheme">
        <Icon :name="isDark ? 'sun' : 'moon'" />
      </button>
      <button class="wb-btn wb-locale" :title="locale === 'zh' ? 'English' : '中文'" @click="emit('language')">
        {{ locale === 'zh' ? 'EN' : '中' }}
      </button>
      <RouterLink to="/profile" class="wb-user" :title="t('nav.profile')" :aria-label="t('nav.profile')">
        <span v-if="initial">{{ initial }}</span><Icon v-else name="user" size="sm" />
      </RouterLink>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useThemeToggle } from '@/composables/useThemeToggle'
import Icon from '@/components/icons/Icon.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import { useAuthStore } from '@/stores/auth'
import { useWorkbench } from './useWorkbench'
import { date } from './creation'
import ConversationActions from './ConversationActions.vue'

defineProps<{ drawer: boolean }>()
const emit = defineEmits<{ models: [search?: boolean]; language: [] }>()
const s = useWorkbench()
const { t, locale } = useI18n()
const auth = useAuthStore()
const initial = computed(() => Array.from(auth.user?.username || auth.user?.email || '')[0]?.toUpperCase())
const { isDark, toggleTheme } = useThemeToggle()
const themeTitle = computed(() => t(isDark.value ? 'nav.lightMode' : 'nav.darkMode'))
const chats = s.conversations
const current = computed(() => s.kind === 'text' ? chats.editor.summary : undefined)
const menu = ref<'recent' | 'actions'>()
let trigger: HTMLElement | undefined
function toggle(name: 'recent' | 'actions', event: MouseEvent) {
  trigger = event.currentTarget as HTMLElement
  menu.value = menu.value === name ? undefined : name
}
function dismiss(restore = false) {
  if (menu.value && restore) trigger?.focus()
  menu.value = undefined
}
function outside(event: Event) {
  if (menu.value && !(event.target as HTMLElement)?.closest?.('.wb-toolbar [aria-expanded], .wb-toolbar .wb-pop')) dismiss()
}
watch([() => s.kind, () => s.panel, () => current.value?.id], () => dismiss())
onMounted(() => {
  document.addEventListener('pointerdown', outside)
  document.addEventListener('focusin', outside)
})
onUnmounted(() => {
  document.removeEventListener('pointerdown', outside)
  document.removeEventListener('focusin', outside)
})
</script>
