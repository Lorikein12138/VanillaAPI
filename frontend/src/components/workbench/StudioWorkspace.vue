<template>
  <div class="wb" :class="recordsOnly ? 'wb-shell' : 'wb-workspace'" :style="recordsOnly ? undefined : viewport">
    <header v-if="recordsOnly" class="wb-header">
      <nav class="wb-tabs" :aria-label="t('workbench.title')">
        <button v-for="key in panels" :key="key" class="wb-btn" :data-panel="key"
          :aria-pressed="s.panel === key" @click="s.navigate(key)">
          <Icon :name="icons[key]" /><span>{{ t('workbench.' + key) }}</span>
        </button>
      </nav>
      <RouterLink class="wb-btn" to="/profile"><Icon name="arrowLeft" />{{ t('nav.profile') }}</RouterLink>
    </header>
    <template v-else>
      <div v-if="drawer" class="wb-rail-backdrop" @click="closeRail" />
      <StudioModelRail ref="rail" :drawer="drawer" @dismiss="closeRail" @language="changeLanguage" />
    </template>
    <div :class="recordsOnly ? 'wb-stack' : 'wb-main'" :role="recordsOnly ? undefined : 'main'" :inert="drawer || undefined">
      <StudioToolbar v-if="!recordsOnly" :drawer="drawer" @models="openRail" @language="changeLanguage" />
      <div class="wb-transients" v-if="s.error || s.notice || (s.unresolved && !s.sending && !s.uncertain)">
        <div v-if="s.error" class="wb-banner wb-warn" role="alert">
          <Icon name="exclamationCircle" />
          <span>{{ t('workbench.error.' + s.error) }}
            <template v-if="s.error === 'insufficient' && s.insufficientLimit != null">
              {{ t('workbench.ceiling') }} {{ money(s.insufficientLimit) }}
            </template>
          </span>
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
      </div>
      <EditorPanel v-if="!recordsOnly && s.panel === 'create'" :short="short" @models="openRail" />
      <div v-show="s.panel !== 'create'" ref="library" :class="{ 'wb-library': !recordsOnly }">
        <KeepAlive v-if="!recordsOnly">
          <ToolsPanel v-if="s.panel === 'tools'" />
          <CanvasPanel v-else-if="s.panel === 'canvas'" />
        </KeepAlive>
        <LibraryPanel v-if="['history','files','drafts'].includes(s.panel)" />
      </div>
    </div>
    <template v-if="!recordsOnly">
      <BaseDialog :show="!!s.replacement" :title="t('workbench.replace')" width="narrow" @close="s.replacement = undefined">
        <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('workbench.replaceHint') }}</p>
        <template #footer>
          <button class="btn btn-secondary" @click="s.replacement = undefined">{{ t('common.cancel') }}</button>
          <button v-if="s.replacement" class="btn btn-primary" @click="s.replace(s.replacement)">{{ t('workbench.replace') }}</button>
        </template>
      </BaseDialog>
      <QuoteDialog v-if="s.uncertain || s.intent?.reuse || s.intent?.separate" />
    </template>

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
import { nextTick, onMounted, onUnmounted, provide, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { setLocale } from '@/i18n'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { createWorkbench, studioKey } from './useWorkbench'
import { money } from './creation'
import StudioModelRail from './StudioModelRail.vue'
import StudioToolbar from './StudioToolbar.vue'
import EditorPanel from './EditorPanel.vue'
import ToolsPanel from './ToolsPanel.vue'
import CanvasPanel from './CanvasPanel.vue'
import QuoteDialog from './QuoteDialog.vue'
import LibraryPanel from './LibraryPanel.vue'
import ConversationDialog from './ConversationDialog.vue'
import './studio.css'
import './chat.css'

const props = defineProps<{ recordsOnly: boolean }>()
const emit = defineEmits<{ disabled: []; prompt: [value: string] }>()
const { t, locale } = useI18n()
const s = createWorkbench(props.recordsOnly, () => emit('disabled'))
provide(studioKey, s)
watch(() => s.input.prompt, value => emit('prompt', value))
const lib = s.collection
let switching = false
async function changeLanguage() {
  if (switching) return
  switching = true
  try {
    await setLocale(locale.value === 'zh' ? 'en' : 'zh')
  } catch {
    s.report('failed')
  } finally {
    switching = false
  }
}
const icons = { history: 'clock', files: 'inbox', drafts: 'cloud' } as const
const panels = ['history', 'files', 'drafts'] as const
const library = ref<HTMLElement>()
watch(() => s.panel, () => { if (library.value) library.value.scrollTop = 0 })

const rail = ref<InstanceType<typeof StudioModelRail>>()
const drawer = ref(false)
let previous: HTMLElement | null = null
async function openRail() {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  drawer.value = window.innerWidth <= 900
  await nextTick()
  rail.value?.focusGroup()
}
function closeRail() {
  if (!drawer.value) return
  drawer.value = false
  void nextTick(() => previous?.focus({ preventScroll: true }))
}

const viewport = ref<Record<string, string>>({})
const short = ref(window.innerHeight <= 430)
function resize() {
  if (window.innerWidth > 900) drawer.value = false
  const visual = window.visualViewport
  short.value = (visual?.scale === 1 ? visual.height : window.innerHeight) <= 430
  // Mobile keyboards can shrink and pan only the visual viewport. Leave
  // pinch zoom alone so a magnified workspace is still freely pannable.
  viewport.value = visual && visual.scale === 1
    ? { '--wb-height': visual.height + 'px', '--wb-top': visual.offsetTop + 'px' }
    : {}
}
onMounted(() => {
  if (props.recordsOnly) return
  resize()
  window.addEventListener('resize', resize)
  window.visualViewport?.addEventListener('resize', resize)
  window.visualViewport?.addEventListener('scroll', resize)
})
onUnmounted(() => {
  window.removeEventListener('resize', resize)
  window.visualViewport?.removeEventListener('resize', resize)
  window.visualViewport?.removeEventListener('scroll', resize)
})
</script>
