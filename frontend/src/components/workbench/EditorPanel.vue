<template>
  <section class="wb-stack wb-editor">
    <RetentionNotice place="editor" />
    <div v-if="s.origin" class="wb-banner">
      <Icon name="link" />{{ t('workbench.linked') }}
      <button class="wb-btn wb-link" @click="s.navigate(s.origin)">{{ t('workbench.' + s.origin) }}<Icon name="arrowRight" /></button>
    </div>
    <div class="wb-kinds">
      <button v-for="kind in kinds" :key="kind" :data-kind="kind" class="wb-kind" :disabled="s.locked"
        :aria-pressed="s.kind === kind" @click="s.switchKind(kind)">
        <span>{{ t('workbench.kind.' + kind) }}</span>
        <small>{{ t('workbench.optionCount', { n: s.options.filter(opt => opt.kind === kind).length }) }}</small>
        <KindArt :kind="kind" />
      </button>
    </div>
    <ConversationPanel v-if="!s.choices.length && s.kind === 'text'" />
    <div v-if="s.choices.length === 0" class="wb-card wb-empty">
      <KindArt :kind="s.kind" />
      <h3>{{ t('workbench.noModels') }}</h3>
      <p>{{ t('workbench.noModelsHint') }}</p>
      <template v-if="s.input.prompt">
        <label for="unavailable-prompt">{{ t('workbench.copyUnsent') }}</label>
        <textarea class="wb-input w-full" id="unavailable-prompt" rows="4" readonly :value="s.input.prompt" />
      </template>
      <button class="wb-btn wb-choice" data-action="reload-catalog" :disabled="s.loading" @click="s.refreshCatalog">
        <Icon name="refresh" />{{ t('workbench.reload') }}
      </button>
    </div>
    <div v-else class="wb-layout">
      <aside class="wb-card wb-settings">
        <button v-if="s.option" class="wb-compact" aria-controls="studio-controls" :aria-expanded="expanded"
          @click="expanded = !expanded">
          <span class="wb-ellipsis">
            <small :title="s.option.group_name">{{ t('workbench.settings') }} · {{ s.option.group_name }}</small>
            <b :title="s.option.model">{{ s.option.model }}</b>
            <small v-if="s.option.video_specs?.length" class="wb-compact-price">
              {{ s.input.parameters.resolution }} · {{ t('workbench.seconds', { n: s.input.parameters.duration }) }} · {{ optionRate(s.option, t, s.input) }}
            </small>
          </span>
          <Icon :name="expanded ? 'chevronUp' : 'chevronDown'" size="sm" />
        </button>
        <OptionPicker id="studio-controls" :class="{ 'wb-collapsed': s.option && !expanded }" />
      </aside>
      <div class="wb-stack wb-stage">
        <ConversationPanel v-if="s.kind === 'text'" />
        <JobCard v-if="s.currentJob && !inThread(s.currentJob)" :job="s.currentJob" featured />
        <div class="wb-composer wb-card">
          <div class="wb-between">
            <h2>{{ chatting ? t('workbench.continue') : s.option ? t('workbench.operation.' + s.option.operation) : t('workbench.model') }}</h2>
            <div class="wb-row">
              <button v-if="lib.drafts[s.kind]" class="wb-btn" @click="s.restore(s.kind, lib.drafts[s.kind]!.data)">
                <Icon name="clock" size="sm" />{{ t('workbench.restore') }}
              </button>
              <button v-if="s.kind !== 'text'" class="wb-btn" :disabled="s.locked" @click="s.clear"><Icon name="plus" size="sm" />{{ t('workbench.new') }}</button>
            </div>
          </div>
          <SceneSamples v-if="!s.input.prompt && s.option && ['image','video','audio'].includes(s.option.operation)" :operation="s.option.operation" />
          <div v-else-if="!s.input.prompt && !chatting && s.option" class="wb-row wb-inspire">
            <button v-for="i in 2" :key="i" class="wb-btn wb-choice"
              @click="s.input.prompt = t('workbench.sample.' + s.option.operation + i)">
              <Icon name="lightbulb" size="sm" />{{ t('workbench.example.' + s.option.operation + i) }}
            </button>
          </div>
          <textarea id="studio-prompt" v-model="s.input.prompt" :aria-label="t('workbench.prompt')"
            :placeholder="s.option ? t('workbench.hint.' + s.option.operation) : t('workbench.error.unavailable')"
            rows="6" :readonly="s.locked" @keydown.ctrl.enter.prevent="s.quote" @keydown.meta.enter.prevent="s.quote" />
          <div class="wb-between">
            <small :class="{ 'wb-danger': size > maxPrompt(s.option) }">{{ size }} / {{ maxPrompt(s.option) }}</small>
            <button class="wb-btn wb-muted" data-action="save-draft" :disabled="!lib.loadedDrafts || lib.saving || s.locked"
              @click="s.save(s.kind, s.input)"><Icon name="cloud" />{{ t('workbench.save') }}</button>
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
          <small v-if="chatting">{{ t('workbench.chatContext') }}</small>
          <div v-if="s.kind === 'text' && s.detached" class="wb-banner wb-warn" role="status">
            {{ t('workbench.detached') }}
            <button class="wb-btn wb-choice" data-action="keep-chat-input" :disabled="s.locked" @click="s.keepChatInput">
              {{ t('workbench.keepChatInput') }}
            </button>
          </div>
          <p v-if="s.issue && s.issue !== 'empty' && !['conversationBusy', 'loadConversation'].includes(s.issue)"
            class="wb-danger" role="alert">{{ t('workbench.error.' + s.issue) }}</p>
          <div class="wb-between wb-footer">
            <small><Icon name="lock" size="sm" />{{ t('workbench.reviewHint') }}</small>
            <button class="wb-btn wb-primary" data-action="quote" :disabled="!!s.issue || s.locked || s.loading" @click="s.quote">
              {{ t(s.quoting ? 'common.loading' : 'workbench.quote') }}<Icon name="arrowRight" />
            </button>
          </div>
        </div>
        <div v-if="recent.length" class="wb-stack">
          <div class="wb-between">
            <h3>{{ t('workbench.recent') }}</h3>
            <button class="wb-btn wb-link" @click="s.navigate('history')">{{ t('workbench.history') }}<Icon name="chevronRight" size="sm" /></button>
          </div>
          <JobCard v-for="job in recent" :key="job.id" :job="job" />
        </div>
      </div>
    </div>
    <BaseDialog :show="!!s.chosenSlot" width="wide" :title="t('workbench.files')" @close="s.chosenSlot = undefined">
      <div v-if="s.chosenSlot" class="wb wb-stack">
        <p>{{ t('workbench.slot.' + s.chosenSlot.role) }} · {{ t('workbench.fileHint') }}</p>
        <FileShelf :slot-input="s.chosenSlot" />
      </div>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { kinds, type Input, type Job } from '@/api/workbench'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { lengthOf, maxPrompt } from './creation'
import { optionRate } from './rates'
import { useWorkbench } from './useWorkbench'
import KindArt from './KindArt.vue'
import OptionPicker from './OptionPicker.vue'
import FileUpload from './FileUpload.vue'
import FileShelf from './FileShelf.vue'
import JobCard from './JobCard.vue'
import ConversationPanel from './ConversationPanel.vue'
import RetentionNotice from './RetentionNotice.vue'
import SceneSamples from './SceneSamples.vue'

const { t } = useI18n()
const s = useWorkbench()
const expanded = ref(false)
watch(() => s.kind, () => { expanded.value = false })
watch(() => s.notice, code => { if (code === 'updatedFields') expanded.value = true })
const lib = s.collection
const size = computed(() => lengthOf(s.input.prompt.trim()))
const chatting = computed(() => s.kind === 'text' && !!s.conversations.editor.summary)
const inThread = (job: Job) => job.conversation_id && job.status === 'succeeded' &&
  job.conversation_id === s.conversations.editor.summary?.id && !s.conversations.editor.failed
const recent = computed(() => lib.jobs.filter(job => job.id !== s.currentJob?.id && job.kind === s.kind && !inThread(job)).slice(0, 3))
const selected = (slot: Input) => s.input.assets.filter(entry => entry.role === slot.role)
function choose(slot: Input) {
  s.chosenSlot = slot
  void lib.listFiles(1, slot.kind)
}
</script>
