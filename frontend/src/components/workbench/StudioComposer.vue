<template>
  <footer ref="composer" class="wb-compose" @keydown.esc="closePanel(true)">
    <div v-if="s.kind === 'text' && s.detached" class="wb-banner wb-warn" role="status">
      {{ t('workbench.detached') }}
      <button class="wb-btn wb-choice" data-action="keep-chat-input" :disabled="s.locked" @click="s.keepChatInput">
        {{ t('workbench.keepChatInput') }}
      </button>
    </div>
    <p v-if="s.choices.length && s.issue && s.issue !== 'empty' && !['conversationBusy', 'loadConversation'].includes(s.issue)"
      class="wb-danger wb-validation" role="alert">{{ t('workbench.error.' + s.issue) }}</p>
    <div class="wb-input-box">
      <div class="wb-compose-actions">
        <button v-if="s.choices.length" class="wb-btn wb-compose-model" aria-controls="studio-controls" :aria-expanded="panel === 'options'"
          :title="settingsTitle" :aria-label="settingsTitle" @click="toggle('options', $event)">
          <Icon name="cog" size="sm" />
          <span v-if="s.option && (s.kind === 'image' || s.kind === 'audio')" class="wb-operation" :data-operation="s.option.operation">
            {{ t('workbench.operationTag.' + s.option.operation) }}
          </span>
          <span class="wb-ellipsis">
            <span v-if="s.option">{{ s.option.group_name }} · {{ s.option.model }}</span>
            <span v-else>{{ t('workbench.chooseModel') }}</span>
          </span>
          <span v-if="videoRate" class="wb-compact-price">{{ videoRate }}</span>
          <Icon :name="panel === 'options' ? 'chevronUp' : 'chevronDown'" size="sm" />
        </button>
        <button v-else class="wb-btn wb-compose-model" @click="emit('models')">
          <Icon name="cpu" size="sm" /><span class="wb-ellipsis">{{ t('workbench.kind.' + s.kind) }} · {{ t('workbench.chooseModel') }}</span>
        </button>
        <button class="wb-btn wb-compose-tools" :title="t('workbench.tools')" :aria-label="t('workbench.tools')" @click="s.navigate('tools')">
          <Icon name="grid" size="sm" /><span>{{ t('workbench.shortTools') }}</span>
        </button>
        <div class="wb-compose-spacer" />
        <button v-if="!s.option && s.input.prompt" class="wb-btn" :aria-label="t('workbench.copy')" :title="t('workbench.copy')"
          @click="copyToClipboard(s.input.prompt)"><Icon name="copy" size="sm" /></button>
        <button v-if="lib.drafts[s.kind]" data-action="restore-current" class="wb-btn" :disabled="s.locked" :aria-label="t('workbench.restore')"
          :title="t('workbench.restore')" @click="s.restore(s.kind, lib.drafts[s.kind]!.data, true)">
          <Icon name="clock" size="sm" /><span>{{ t('workbench.restore') }}</span>
        </button>
        <button class="wb-btn" data-action="save-draft" :title="t('workbench.save')" :aria-label="t('workbench.save')"
          :disabled="!lib.loadedDrafts || lib.saving || s.locked" @click="s.save(s.kind, s.input)">
          <Icon name="cloud" size="sm" /><span>{{ t('workbench.save') }}</span>
        </button>
      </div>
      <section id="studio-controls" v-if="s.choices.length" v-show="panel === 'options'" class="wb-pop wb-settings" :aria-label="t('workbench.settings')">
        <button class="wb-btn wb-pop-close" :aria-label="t('workbench.close')" @click="closePanel(true)"><Icon name="x" size="sm" /></button>
        <OptionPicker />
      </section>
      <section v-if="s.option?.inputs.length" v-show="panel === 'files'" class="wb-pop wb-stack wb-attachments"
        id="studio-attachments" :aria-label="t('workbench.attachments')">
        <div class="wb-between">
          <h3>{{ t('workbench.attachments') }}</h3>
          <button class="wb-btn" :aria-label="t('workbench.close')" @click="closePanel(true)"><Icon name="x" size="sm" /></button>
        </div>
        <div v-if="s.option?.inputs.length" class="wb-slots">
          <div v-for="slot in s.option.inputs" :key="slot.role" class="wb-slot">
            <div class="wb-between">
              <b>{{ t('workbench.slot.' + slot.role) }}<span v-if="slot.required" class="wb-danger"> *</span></b>
              <small>{{ selected(slot).length }} / {{ slot.max_count }}</small>
            </div>
            <div v-for="entry in selected(slot)" :key="entry.id" class="wb-between">
              <span class="wb-ellipsis" :title="lib.known[entry.id]?.name ?? entry.id">{{ lib.known[entry.id]?.name ?? entry.id }}</span>
              <button class="wb-btn" :aria-label="t('workbench.detach')" @click="s.input.assets.splice(s.input.assets.indexOf(entry), 1)"><Icon name="x" /></button>
            </div>
            <div v-if="selected(slot).length < slot.max_count && s.input.assets.length < 4" class="wb-row">
              <button class="wb-btn wb-link" data-action="choose-asset" @click="choose(slot)">
                <Icon name="inbox" size="sm" />{{ t('workbench.files') }}
              </button>
              <FileUpload :slot-input="slot" />
            </div>
          </div>
        </div>
        <small v-if="s.option?.inputs.length">{{ t('workbench.fileHint') }}</small>
      </section>
      <div v-if="s.input.assets.length" class="wb-attached">
        <button v-for="file in s.input.assets" :key="file.id" class="wb-pill" @click="toggle('files', $event)">
          <Icon name="inbox" size="sm" /><span class="wb-ellipsis">{{ lib.known[file.id]?.name ?? file.id }}</span>
        </button>
      </div>
      <div class="wb-entry">
        <button v-if="s.option?.inputs.length" class="wb-add-asset" aria-controls="studio-attachments"
          :aria-expanded="panel === 'files'" :class="{ 'wb-required': needsInput }" :disabled="s.locked"
          :aria-label="t('workbench.attachments')" :title="t('workbench.attachments')" @click="toggle('files', $event)">
          <Icon name="plus" />
        </button>
        <textarea id="studio-prompt" ref="prompt" v-model="s.input.prompt" rows="1" :readonly="s.locked"
          :aria-label="t('workbench.prompt')" aria-describedby="studio-review"
          :placeholder="placeholder"
          @compositionstart="composing = true" @compositionend="composing = false" @focus="closePanel()" @keydown="onKey" />
        <small v-if="size" class="wb-count" :class="{ 'wb-danger': size > limit }">{{ size }} / {{ limit }}</small>
        <button class="wb-send" data-action="quote" :disabled="!!s.issue || s.locked || s.loading"
          :aria-label="t('workbench.sendForQuote')" :title="t('workbench.reviewHint')" @click="review">
          <span>{{ t(s.quoting ? 'common.loading' : 'workbench.sendForQuote') }}</span>
          <Icon name="arrowUp" />
        </button>
      </div>
    </div>
    <div class="wb-compose-notes" id="studio-review">
      <RetentionNotice v-if="!short" place="editor" />
      <small :title="t('workbench.enterQuote')">
        <Icon name="lock" size="xs" />
        <span v-if="short">{{ t('workbench.downloadSoon') }} ·</span>{{ t('workbench.confirmBeforeSending') }}
      </small>
    </div>
    <BaseDialog :show="!!s.chosenSlot" width="wide" :title="t('workbench.files')" @close="s.chosenSlot = undefined">
      <div v-if="s.chosenSlot" class="wb wb-stack">
        <p>{{ t('workbench.slot.' + s.chosenSlot.role) }} · {{ t('workbench.fileHint') }}</p>
        <FileShelf :slot-input="s.chosenSlot" />
      </div>
    </BaseDialog>
  </footer>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Input } from '@/api/workbench'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useClipboard } from '@/composables/useClipboard'
import { lengthOf, maxPrompt } from './creation'
import { optionRate } from './rates'
import { useWorkbench } from './useWorkbench'
import OptionPicker from './OptionPicker.vue'
import FileUpload from './FileUpload.vue'
import FileShelf from './FileShelf.vue'
import RetentionNotice from './RetentionNotice.vue'

defineProps<{ short: boolean }>()
const emit = defineEmits<{ models: [] }>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const s = useWorkbench()
const lib = s.collection
const size = computed(() => lengthOf(s.input.prompt.trim()))
const limit = computed(() => maxPrompt(s.option))
const chatting = computed(() => s.kind === 'text' && !!s.conversations.editor.summary)
const videoRate = computed(() => s.option?.video_specs?.length
  ? [s.input.parameters.resolution, t('workbench.seconds', { n: s.input.parameters.duration }), optionRate(s.option, t, s.input)].join(' · ')
  : '')
const settingsTitle = computed(() => s.option
  ? [t('workbench.settings'), t('workbench.operation.' + s.option.operation), s.option.group_name, s.option.model, videoRate.value].filter(Boolean).join(' · ')
  : t('workbench.chooseModel'))
const compact = ref(window.innerWidth <= 620)
const placeholder = computed(() => {
  if (!s.option) return t('workbench.writeDraft')
  if (chatting.value) return t('workbench.continuePrompt')
  return t('workbench.' + (compact.value ? 'shortHint.' : 'hint.') + s.option.operation)
})
const selected = (slot: Input) => s.input.assets.filter(entry => entry.role === slot.role)
function choose(slot: Input) {
  s.chosenSlot = slot
  void lib.listFiles(1, slot.kind)
}

const needsInput = computed(() => s.option?.inputs.some(slot => slot.required && !selected(slot).length))
const prompt = ref<HTMLTextAreaElement>()
const composer = ref<HTMLElement>()
const panel = ref<'options' | 'files'>()
let trigger: HTMLElement | undefined
let composing = false
function toggle(name: 'options' | 'files', event: MouseEvent) {
  trigger = event.currentTarget as HTMLElement
  panel.value = panel.value === name ? undefined : name
  if (panel.value && !event.detail) void nextTick(() => composer.value?.querySelector<HTMLElement>(
    name === 'options' ? '#studio-controls button' : '#studio-attachments button'
  )?.focus())
}
function closePanel(restore = false) {
  if (restore && panel.value) trigger?.focus()
  panel.value = undefined
}
function outside(event: Event) {
  const target = event.target
  if (panel.value && target instanceof Element && !composer.value?.contains(target) &&
    !target.closest('.select-dropdown-portal, [role="dialog"]')) closePanel()
}
function review() {
  if (s.loading || s.locked || s.issue || s.intent) return
  closePanel()
  void s.quote()
}
function onKey(event: KeyboardEvent) {
  if (event.key !== 'Enter' || event.shiftKey || event.altKey || event.isComposing || composing || event.keyCode === 229) return
  event.preventDefault()
  if (!event.repeat) review()
}
function resize() {
  const el = prompt.value
  if (!el) return
  compact.value = window.innerWidth <= 620 || !!el.clientWidth && el.clientWidth < 570
  el.style.height = 'auto'
  el.style.height = el.scrollHeight + 'px'
}
watch(() => s.kind, () => { closePanel(); composing = false })
watch(() => s.option?.id, () => { if (panel.value === 'files') closePanel() })
watch(() => s.notice, code => { if (code === 'updatedFields') panel.value = 'options' })
watch([() => s.input.prompt, placeholder], resize, { flush: 'post' })
let observer: ResizeObserver | undefined
onMounted(() => {
  resize()
  document.addEventListener('pointerdown', outside)
  document.addEventListener('focusin', outside)
  if (typeof ResizeObserver !== 'undefined' && prompt.value) {
    let width = 0
    observer = new ResizeObserver(entries => {
      const next = entries[0]?.contentRect.width
      if (next && next !== width) { width = next; resize() }
    })
    observer.observe(prompt.value)
  }
})
onUnmounted(() => {
  document.removeEventListener('pointerdown', outside)
  document.removeEventListener('focusin', outside)
  observer?.disconnect()
})
</script>
