<template>
  <aside id="studio-rail" ref="rail" class="wb-rail" :class="{ 'wb-drawer': drawer }"
    :role="drawer ? 'dialog' : undefined" :aria-modal="drawer || undefined" :aria-label="t('workbench.title')"
    @keydown.esc.stop="emit('dismiss')" @keydown.tab="keepFocus">
    <header class="wb-rail-head">
      <RouterLink class="wb-brand" to="/dashboard" :title="t('workbench.backDashboard')">
        <img :src="logo || '/logo.svg'" width="32" height="32" alt="" />
        <b class="wb-ellipsis">{{ app.cachedPublicSettings?.site_name || 'VanillaAPI' }}</b>
      </RouterLink>
      <button v-if="drawer" class="wb-btn" data-action="language" :aria-label="locale === 'zh' ? 'English' : '中文'"
        @click="emit('language')">{{ locale === 'zh' ? 'EN' : '中' }}</button>
      <button v-if="drawer" class="wb-btn" :aria-label="t('workbench.close')" @click="emit('dismiss')"><Icon name="x" /></button>
    </header>
    <div class="wb-switch">
      <RouterLink to="/dashboard" :title="t('workbench.backDashboard')"><Icon name="grid" size="sm" />{{ t('workbench.dashboard') }}</RouterLink>
      <button aria-current="page" @click="navigate('create')"><Icon name="sparkles" size="sm" />{{ t('workbench.workspace') }}</button>
    </div>
    <nav class="wb-rail-nav" :aria-label="t('workbench.title')">
      <button v-for="panel in primary" :key="panel.id" :data-panel="panel.id" :aria-pressed="s.panel === panel.id"
        :title="t('workbench.' + panel.id)" @click="navigate(panel.id)">
        <Icon :name="panel.icon" size="sm" />{{ t('workbench.' + panel.label) }}
      </button>
    </nav>
    <label class="wb-model-search">
      <Icon name="search" size="sm" />
      <input ref="search" type="search" v-model="query" autocomplete="off"
        :aria-label="t('workbench.findGroup')" :placeholder="t('workbench.findGroup')" />
      <button v-if="query" :aria-label="t('workbench.clearSearch')" @click="query = ''; search?.focus()"><Icon name="x" size="sm" /></button>
    </label>
    <div class="wb-modes" role="group" :aria-label="t('workbench.create')">
      <button v-for="kind in kinds" :key="kind" :data-kind="kind" :aria-pressed="s.kind === kind"
        :disabled="s.locked" :title="t('workbench.optionCount', { n: s.options.filter(o => o.kind === kind).length })"
        @click="s.switchKind(kind)">{{ t('workbench.kind.' + kind) }}</button>
    </div>
    <div ref="list" class="wb-catalog" :aria-label="t('workbench.modelLibrary')" role="region">
      <div v-if="!visible.length" class="wb-none">
        <Icon name="search" />
        {{ t(s.loading ? 'common.loading' : s.choices.length ? 'workbench.noGroups' : 'workbench.noModels') }}
        <button v-if="query" class="wb-btn wb-link" @click="query = ''">{{ t('workbench.clearSearch') }}</button>
      </div>
      <section v-for="platform in visible" :key="platform.key" :data-platform-key="platform.key" :aria-label="platform.label">
        <button class="wb-platform" :aria-expanded="isExpanded(platform.key)"
          :aria-controls="'studio-groups-' + encodeURIComponent(platform.key)" @click="toggle(platform.key)">
          <PlatformIcon :platform="platform.key" :custom-label="platform.label"
            :custom-icon="s.platformIcons[platform.key]" size="sm" />
          <b class="wb-break">{{ platform.label }}</b>
          <Icon :name="isExpanded(platform.key) ? 'chevronDown' : 'chevronRight'" size="sm" />
        </button>
        <div :id="'studio-groups-' + encodeURIComponent(platform.key)" v-show="isExpanded(platform.key)">
          <button v-for="group in platform.groups" :key="group.id" :data-group-id="group.id" :disabled="s.locked"
            class="wb-catalog-entry" :aria-pressed="group.id === s.option?.group_id" @click="pick(group.id)">
            <span class="wb-catalog-meta">
              <b class="wb-break">{{ group.name }}</b>
              <small>{{ t('workbench.optionCount', { n: group.models.length }) }}</small>
            </span>
            <Icon v-if="group.id === s.option?.group_id" name="check" size="sm" />
          </button>
        </div>
      </section>
    </div>
    <div class="wb-rail-foot">
      <nav class="wb-rail-links" :aria-label="t('workbench.files')">
        <button v-for="link in personal" :key="link.id" class="wb-btn" :aria-pressed="s.panel === link.id"
          :data-panel="link.id" @click="navigate(link.id)"><Icon :name="link.icon" size="sm" />{{ t('workbench.' + link.id) }}</button>
      </nav>
      <RouterLink v-if="s.balance != null" class="wb-wallet" to="/usage?source=workbench">
        <Icon name="creditCard" size="sm" />{{ t('workbench.balance') }}
        <b class="wb-ellipsis" :title="money(s.balance)">{{ wallet(s.balance) }}</b><Icon name="chevronRight" size="sm" />
      </RouterLink>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { kinds } from '@/api/workbench'
import { useAppStore } from '@/stores/app'
import { sanitizeUrl } from '@/utils/url'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { money, wallet } from './creation'
import { useWorkbench, type Panel } from './useWorkbench'

const props = defineProps<{ drawer: boolean }>()
const emit = defineEmits<{ dismiss: []; language: [] }>()
const s = useWorkbench()
const { t, locale } = useI18n()
const app = useAppStore()
const logo = computed(() => sanitizeUrl(app.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const primary = [
  { id: 'create', label: 'modelLibrary', icon: 'cpu' },
  { id: 'tools', label: 'shortTools', icon: 'grid' },
  { id: 'canvas', label: 'canvas', icon: 'cube' }
] as const
const personal = [{ id: 'files', icon: 'inbox' }, { id: 'drafts', icon: 'cloud' }] as const
const rail = ref<HTMLElement>()
const list = ref<HTMLElement>()
const search = ref<HTMLInputElement>()
const query = ref('')
const expanded = ref(new Set<string>())
const searchOverrides = ref(new Set<string>())
const searching = computed(() => !!query.value.trim())
function isExpanded(key: string) {
  return searching.value ? !searchOverrides.value.has(key) : expanded.value.has(key)
}
function toggle(key: string) {
  const state = searching.value ? searchOverrides.value : expanded.value
  if (state.has(key)) state.delete(key)
  else state.add(key)
}
const visible = computed(() => {
  const q = query.value.toLocaleLowerCase().trim()
  if (!q) return s.platforms
  const matches = (value: string) => value.toLocaleLowerCase().includes(q)
  return s.platforms.map(platform => ({
    ...platform,
    groups: platform.groups.filter(group => matches(platform.label) || matches(group.name) ||
      group.models.some(opt => matches(opt.model) || matches(t('workbench.operation.' + opt.operation)) ||
        matches(t('workbench.operationTag.' + opt.operation))))
  })).filter(platform => platform.groups.length)
})
watch(() => s.kind, () => { query.value = '' })
watch(query, () => {
  searchOverrides.value.clear()
  if (list.value) list.value.scrollTop = 0
})
watch(() => s.option?.group_id, id => {
  if (!visible.value.some(p => p.groups.some(g => g.id === id))) query.value = ''
  void nextTick(() => {
    const selected = list.value?.querySelector<HTMLElement>('[aria-pressed="true"]')
    if (selected?.offsetParent) selected.scrollIntoView?.({ block: 'nearest' })
  })
})
function navigate(panel: Panel) {
  s.navigate(panel)
  emit('dismiss')
}
function pick(id: number) {
  if (s.panel !== 'create') s.navigate('create')
  s.selectGroup(id)
  emit('dismiss')
}
function focusGroup() {
  const current = list.value?.querySelector<HTMLElement>('[aria-pressed="true"]:enabled')
  if (current?.offsetParent) current.focus()
  else search.value?.focus()
}
function keepFocus(event: KeyboardEvent) {
  if (!props.drawer || !rail.value) return
  const controls = [...rail.value.querySelectorAll<HTMLElement>('a[href], button:enabled, input:enabled')]
    .filter(control => control.getClientRects().length)
  const first = controls[0]
  const last = controls[controls.length - 1]
  if (document.activeElement === (event.shiftKey ? first : last)) {
    event.preventDefault()
    ;(event.shiftKey ? last : first)?.focus()
  }
}
defineExpose({ focusGroup })
</script>
