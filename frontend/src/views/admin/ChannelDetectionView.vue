<template>
  <AppLayout>
    <h1 class="page-title lg:hidden">{{ t('channelDetection.adminTitle') }}</h1>
    <p v-if="loading" role="status" class="text-sm text-gray-500 dark:text-dark-400">{{ t('common.loading') }}</p>
    <div v-else-if="!config" class="card space-y-3 p-5">
      <p role="alert">{{ t(loadError) }}</p>
      <button v-if="loadError !== 'channelDetection.sessionChanged'" type="button" class="btn btn-secondary" @click="load">{{ t('channelDetection.retry') }}</button>
    </div>
    <form v-else class="max-w-5xl space-y-5" @submit.prevent="save">
      <section class="card space-y-4 p-5" aria-labelledby="detection-schedule">
        <div class="flex items-start justify-between gap-4">
          <div>
            <h2 id="detection-schedule" class="font-serif text-lg text-gray-950 dark:text-dark-50">{{ t('channelDetection.schedule') }}</h2>
            <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('channelDetection.scheduleHint') }}</p>
          </div>
          <Toggle v-model="config.enabled" :disabled="saving" aria-labelledby="detection-schedule" />
        </div>
        <div class="grid max-w-2xl gap-4 sm:grid-cols-2">
          <div>
            <label for="detection-interval" class="input-label">{{ t('channelDetection.interval') }}</label>
            <input id="detection-interval" v-model.number="config.interval_minutes" class="input" type="number" min="15" max="1440" step="1" required :disabled="saving" />
          </div>
          <div>
            <label for="detection-anchor" class="input-label">{{ t('channelDetection.dailyAnchorTime') }}</label>
            <input
              id="detection-anchor"
              v-model="config.daily_anchor_time"
              class="input"
              type="text"
              placeholder="08:00"
              pattern="([01][0-9]|2[0-3]):[0-5][0-9]"
              maxlength="5"
              aria-describedby="detection-anchor-hint"
              :disabled="saving"
            />
            <p id="detection-anchor-hint" class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('channelDetection.dailyAnchorHint') }}</p>
          </div>
        </div>
      </section>

      <section class="card space-y-4 p-5" aria-labelledby="detection-suspension">
        <h2 id="detection-suspension" class="font-serif text-lg text-gray-950 dark:text-dark-50">{{ t('channelDetection.suspension') }}</h2>
        <div class="max-w-xs">
          <label for="detection-suspend-minutes" class="input-label">{{ t('channelDetection.suspendMinutes') }}</label>
          <input id="detection-suspend-minutes" v-model.number="config.suspend_minutes" class="input" type="number" min="1" max="10080" step="1" required :disabled="saving" />
        </div>
        <div class="flex items-start justify-between gap-4">
          <div>
            <p id="detection-auto-suspend" class="text-sm font-medium text-gray-950 dark:text-dark-50">{{ t('channelDetection.autoSuspend') }}</p>
            <p id="detection-auto-suspend-hint" class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('channelDetection.autoSuspendHint') }}</p>
          </div>
          <Toggle v-model="config.auto_confirm_missing_svg" :disabled="saving" aria-labelledby="detection-auto-suspend" aria-describedby="detection-auto-suspend-hint" />
        </div>
      </section>

      <section class="card space-y-4 p-5" aria-labelledby="detection-review">
        <div class="space-y-1">
          <h2 id="detection-review" class="font-serif text-lg text-gray-950 dark:text-dark-50">{{ t('channelDetection.visionReviewer') }}</h2>
          <p id="detection-review-hint" class="text-sm text-gray-500 dark:text-dark-400">{{ t('channelDetection.visionReviewerHint') }}</p>
        </div>
        <p v-if="legacyReviewer && !reviewerCleared" class="text-sm text-gray-600 dark:text-dark-300">
          {{ t('channelDetection.reviewerLegacy', { id: legacyReviewer.account_id, model: legacyReviewer.model }) }}
        </p>
        <p v-if="reviewerCleared && !hasReviewerDraft" role="status" class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.reviewerClearPending') }}</p>
        <div class="grid max-w-2xl gap-4 sm:grid-cols-2">
          <div>
            <label for="detection-review-url" class="input-label">{{ t('channelDetection.reviewerURL') }}</label>
            <input
              id="detection-review-url"
              v-model.trim="reviewer.base_url"
              class="input"
              type="text"
              inputmode="url"
              maxlength="2048"
              placeholder="https://"
              spellcheck="false"
              aria-describedby="detection-review-hint"
              :disabled="saving"
            />
          </div>
          <div>
            <label for="detection-review-protocol" class="input-label">{{ t('channelDetection.reviewerProtocol') }}</label>
            <Select
              id="detection-review-protocol"
              :aria-label="t('channelDetection.reviewerProtocolSelection', { protocol: t('channelDetection.reviewerProtocols.' + reviewer.protocol) })"
              :model-value="reviewer.protocol"
              :options="reviewerProtocols"
              :searchable="false"
              :disabled="saving"
              @update:model-value="setReviewerProtocol"
            />
          </div>
          <div>
            <label for="detection-review-model" class="input-label">{{ t('channelDetection.reviewerModel') }}</label>
            <input
              id="detection-review-model"
              v-model.trim="reviewer.model"
              class="input"
              type="text"
              maxlength="256"
              spellcheck="false"
              :disabled="saving"
            />
          </div>
          <div>
            <label for="detection-review-key" class="input-label">{{ t('channelDetection.reviewerKey') }}</label>
            <input
              id="detection-review-key"
              v-model.trim="reviewerKey"
              class="input"
              type="password"
              maxlength="4096"
              autocomplete="new-password"
              :aria-describedby="reviewerError === 'channelDetection.reviewerKeyRequired'
                ? 'detection-review-key-hint detection-review-error' : 'detection-review-key-hint'"
              :disabled="saving"
            />
            <p id="detection-review-key-hint" class="mt-1 text-sm text-gray-500 dark:text-dark-400">
              {{ t(reviewerKeyHint) }}
            </p>
          </div>
          <div>
            <label for="detection-vision-concurrency" class="input-label">{{ t('channelDetection.visionConcurrency') }}</label>
            <input id="detection-vision-concurrency" v-model.number="config.vision_concurrency" class="input" type="number" min="1" max="4" step="1" required :disabled="saving" aria-describedby="detection-vision-concurrency-hint" />
            <p id="detection-vision-concurrency-hint" class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('channelDetection.visionConcurrencyHint') }}</p>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-3">
          <button
            id="detection-review-test"
            type="button"
            class="btn btn-secondary"
            :disabled="saving || testingReviewer || !hasReviewerDraft"
            @click="testReviewer"
          >{{ t(testingReviewer ? 'channelDetection.reviewerTesting' : 'channelDetection.reviewerTest') }}</button>
          <button
            v-if="hasReviewerDraft || ((savedCustomReviewer || legacyReviewer) && !reviewerCleared)"
            type="button"
            class="btn btn-secondary"
            :disabled="saving"
            @click="clearReviewer"
          >{{ t('channelDetection.clearReviewer') }}</button>
        </div>
        <p v-if="reviewerError" id="detection-review-error" role="alert" tabindex="-1" class="text-sm text-red-600 dark:text-red-400">{{ t(reviewerError) }}</p>
        <p v-if="reviewerTestPassed" role="status" class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.reviewerTestPassed') }}</p>
      </section>

      <section class="card" aria-labelledby="detection-groups">
        <header class="space-y-1 px-4 py-4 sm:px-5">
          <h2 id="detection-groups" class="font-serif text-lg text-gray-950 dark:text-dark-50">{{ t('channelDetection.groups') }}</h2>
          <p class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.groupModelsHint') }}</p>
          <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('channelDetection.groupLimit') }}</p>
        </header>
        <p v-if="directoryLoading" role="status" class="px-4 pb-4 text-sm text-gray-600 dark:text-dark-300 sm:px-5">{{ t('common.loading') }}</p>
        <div v-else-if="directoryError" class="flex flex-wrap items-center gap-2 px-4 pb-4 sm:px-5">
          <p role="alert" class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.directoryError') }}</p>
          <button type="button" class="btn btn-secondary" @click="loadGroups">{{ t('channelDetection.retry') }}</button>
        </div>
        <p v-else-if="!rows.length" class="px-4 pb-4 text-sm text-gray-600 dark:text-dark-300 sm:px-5">{{ t('channelDetection.emptyDirectory') }}</p>
        <div v-if="resultsError" class="flex flex-wrap items-center gap-2 px-4 pb-4 sm:px-5">
          <p role="alert" class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.resultsLoadError') }}</p>
          <button type="button" class="btn btn-secondary" @click="loadResults()">{{ t('channelDetection.retry') }}</button>
        </div>
        <ul v-if="rows.length" class="divide-y divide-gray-200 border-t border-gray-200 dark:divide-dark-700 dark:border-dark-700">
          <li v-for="group in rows" :key="group.id" class="space-y-3 px-4 py-4 sm:px-5">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <h3 :id="'detection-group-' + group.id" class="break-words text-sm font-medium text-gray-950 dark:text-dark-50">{{ group.name }}</h3>
                <p v-if="group.message" :id="'detection-group-status-' + group.id" class="mt-1 text-sm text-gray-500 dark:text-dark-400">
                  {{ t(group.message) }}
                </p>
              </div>
              <Toggle
                :model-value="Boolean(group.selection)"
                :disabled="saving || (!group.selection && (!group.selectable || config.groups.length >= 16))"
                :aria-labelledby="'detection-group-' + group.id"
                :aria-describedby="group.message ? 'detection-group-status-' + group.id : undefined"
                class="disabled:cursor-not-allowed disabled:opacity-50"
                @update:model-value="setGroup(group.id, $event)"
              />
            </div>
            <div v-if="group.selection" class="space-y-2">
              <div class="flex flex-col items-start gap-2 sm:flex-row sm:items-end sm:gap-3">
                <div class="w-full min-w-0 max-w-md">
                  <label :for="'detection-model-' + group.id" class="input-label">{{ t('channelDetection.model') }}</label>
                  <Select
                    :id="'detection-model-' + group.id"
                    :aria-label="t('channelDetection.modelForGroup', { group: group.name })"
                    :model-value="group.selection.model || null"
                    :options="modelOptions(group.selection)"
                    :placeholder="t('channelDetection.selectModel')"
                    :disabled="saving || !group.selectable || modelLoading.has(group.id) || !models[group.id]?.length"
                    searchable
                    @update:model-value="setModel(group.selection, $event)"
                  />
                </div>
                <button
                  :id="'detection-trigger-' + group.id"
                  type="button"
                  class="btn btn-secondary btn-sm min-h-10 shrink-0 gap-1.5 sm:min-h-0"
                  :aria-label="t('channelDetection.triggerForGroup', { action: t('channelDetection.trigger'), group: group.name })"
                  :aria-describedby="'detection-trigger-status-' + group.id"
                  :disabled="Boolean(group.triggerBlock)"
                  @click="trigger(group.id)"
                >
                  <Icon name="play" size="sm" aria-hidden="true" />
                  {{ t('channelDetection.trigger') }}
                </button>
              </div>
              <p v-if="modelLoading.has(group.id)" role="status" class="text-sm text-gray-500 dark:text-dark-400">{{ t('common.loading') }}</p>
              <div v-else-if="modelErrors.has(group.id) && group.selectable" class="flex flex-wrap items-center gap-2">
                <p role="alert" class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.modelLoadError') }}</p>
                <button type="button" class="btn btn-secondary" @click="loadModels(group.id)">{{ t('channelDetection.retry') }}</button>
              </div>
              <p v-else-if="group.selectable && models[group.id]?.length === 0" class="text-sm text-gray-500 dark:text-dark-400">{{ t('channelDetection.noModels') }}</p>
              <div :id="'detection-trigger-status-' + group.id" role="status" class="space-y-1 text-sm text-gray-600 empty:hidden dark:text-dark-300">
                <p v-if="group.triggerBlock">{{ t(group.triggerBlock) }}</p>
                <p v-if="triggerErrors[group.id]" class="text-red-600 dark:text-red-400">{{ t(triggerErrors[group.id]) }}</p>
                <p v-if="group.resultMessage">{{ group.resultMessage }}</p>
              </div>
            </div>
          </li>
        </ul>
      </section>

      <div class="flex flex-wrap items-center gap-3">
        <button type="submit" class="btn btn-primary" :disabled="saving">{{ t(saving ? 'common.loading' : 'common.save') }}</button>
        <p v-if="saveError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t(saveError) }}</p>
        <p v-if="saved" role="status" class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.saved') }}</p>
      </div>
    </form>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import {
  channelDetectionAPI,
  type AdminDetectionGroup,
  type DetectionConfig,
  type DetectionConfigInput,
  type DetectionGroupOption,
  type DetectionSelection,
  type DetectionVisionProtocol,
  type DetectionVisionReviewerInput,
  type DetectionVisionTestFailure,
} from '@/api/channelDetection'
import { bindSessionSignal, staleSessionSignal } from '@/api/sessionSignal'
import { useChannelDetectionStore } from '@/stores/channelDetection'
import { useAuthStore } from '@/stores/auth'

const { t, locale } = useI18n()
const detectionStore = useChannelDetectionStore()
const authStore = useAuthStore()
const config = ref<DetectionConfig>()
const defaultProtocol: DetectionVisionProtocol = 'openai'
const reviewer = reactive<Omit<DetectionVisionReviewerInput, 'api_key'>>({ base_url: '', protocol: defaultProtocol, model: '' })
const reviewerKey = ref('')
const reviewerCleared = ref(false)
const reviewerError = ref('')
const testingReviewer = ref(false)
const reviewerTestPassed = ref(false)
let activeVisionTest: AbortController | undefined

const protocolValues = ['openai', 'gemini', 'anthropic'] as const
const reviewerProtocols = computed(() => protocolValues.map(value => ({
  value,
  label: t('channelDetection.reviewerProtocols.' + value),
})))
const savedReviewer = computed(() => config.value?.vision_reviewer)
const savedCustomReviewer = computed(() => savedReviewer.value?.base_url ? savedReviewer.value : undefined)
const legacyReviewer = computed(() => savedReviewer.value?.account_id ? savedReviewer.value : undefined)
const canSubmitWithoutKey = computed(() => {
  const previous = savedCustomReviewer.value
  return !reviewerCleared.value && Boolean(previous?.has_api_key
    && (previous.protocol ?? defaultProtocol) === reviewer.protocol)
})
const reviewerKeyHint = computed(() => {
  if (!canSubmitWithoutKey.value) return 'channelDetection.reviewerKeyHint'
  return reviewer.base_url === savedCustomReviewer.value?.base_url
    ? 'channelDetection.reviewerKeyStored'
    : 'channelDetection.reviewerKeySameRecipient'
})
const hasReviewerDraft = computed(() => Boolean(
  reviewer.base_url || reviewer.model || reviewerKey.value || reviewer.protocol !== defaultProtocol
))
const groups = ref<DetectionGroupOption[]>([])
const models = reactive<Record<number, string[]>>({})
const modelLoading = reactive(new Set<number>())
const modelErrors = reactive(new Set<number>())
const loading = ref(true)
const loadError = ref('channelDetection.loadError')
const directoryError = ref(false)
const directoryLoading = ref(false)
const saving = ref(false)
const saved = ref(false)
const saveError = ref('')
const savedGroups = ref<DetectionSelection[]>([])
const results = ref(new Map<number, AdminDetectionGroup>())
const resultsLoading = ref(false)
const resultsError = ref(false)
const startingGroups = reactive(new Set<number>())
const awaitingResults = reactive(new Set<number>())
const triggerErrors = reactive<Record<number, string>>({})
const busyGroups = reactive(new Set<number>())
let resultsRequest: AbortController | undefined
let resultsTimer: number | undefined
let pageRequest: AbortController | undefined
const groupRows = computed(() => {
  const selected = new Map(config.value?.groups.map(group => [group.group_id, group]))
  const known = new Set(groups.value.map(group => group.id))
  const result = groups.value.map(group => ({
    id: group.id,
    name: group.name,
    selection: selected.get(group.id),
    selectable: group.active && group.has_models && !group.mode_restricted && !group.claude_code_only,
    message: !group.active ? 'channelDetection.groupDisabled'
      : group.claude_code_only ? 'channelDetection.groupClaudeCodeOnly'
      : group.mode_restricted ? 'channelDetection.groupModeRestricted'
      : !group.has_models ? 'channelDetection.noModels' : '',
  }))
  for (const [id, selection] of selected) {
    if (known.has(id)) continue
    result.push({
      id,
      name: t('channelDetection.unavailableGroup', { id }),
      selection,
      selectable: false,
      message: directoryLoading.value || directoryError.value ? '' : 'channelDetection.groupDeleted',
    })
  }
  return result
})

const rows = computed(() => groupRows.value.map(row => {
  const result = results.value.get(row.id)
  const triggerBlock = triggerBlockReason(row, result)
  const resultMessage = result && result.model === row.selection?.model && !resultsError.value ? describeResult(result) : ''
  return { ...row, triggerBlock, resultMessage }
}))

function triggerBlockReason(
  row: (typeof groupRows.value)[number],
  result: AdminDetectionGroup | undefined,
) {
  if (startingGroups.has(row.id)) return 'channelDetection.triggering'
  if (!row.selectable) return 'channelDetection.triggerUnavailable'
  const savedModel = savedGroups.value.find(group => group.group_id === row.id)?.model
  if (!savedModel || row.selection?.model !== savedModel) return 'channelDetection.triggerRequiresSave'
  if (result?.latest_review?.status === 'pending') return 'channelDetection.reviewResult.pending'
  if (result?.latest_review?.status === 'reviewing') return 'channelDetection.reviewResult.reviewing'
  if (result?.trigger_state === 'running' || result?.latest_review?.status === 'running') return 'channelDetection.running'
  if (result?.trigger_state === 'busy' || busyGroups.has(row.id)) return 'channelDetection.busy'
  if (saving.value || (resultsLoading.value && (!result || awaitingResults.has(row.id)))) return 'common.loading'
  if (resultsError.value || result?.model !== savedModel || (models[row.id] && !models[row.id].includes(savedModel))) {
    return 'channelDetection.triggerUnavailable'
  }
  return ''
}

function describeResult(result: AdminDetectionGroup) {
  const review = result.latest_review
  if (review?.status === 'review_failed') {
    return t(result.vision_failure ? 'channelDetection.visionFailure.' + result.vision_failure : 'channelDetection.reviewResult.review_failed')
  }
  if (result.latest?.pelican_status !== 'untested' && result.trigger_state !== 'no_send') {
    return review?.status === 'detection_failed' ? t('channelDetection.reviewResult.detection_failed') : ''
  }
  const status = t('channelDetection.noSend')
  const checkedAt = result.latest?.checked_at
  if (!checkedAt) return status
  const time = new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(checkedAt))
  return t('channelDetection.latestResult', { status, time })
}

function modelOptions(selection: DetectionSelection) {
  const available = models[selection.group_id] ?? []
  const options = available.map(model => ({ value: model, label: model, disabled: false }))
  if (selection.model && !available.includes(selection.model)) {
    const label = models[selection.group_id] ? t('channelDetection.staleModel', { model: selection.model }) : selection.model
    options.unshift({ value: selection.model, label, disabled: true })
  }
  return options
}

async function loadModels(id: number) {
  const page = activePage()
  if (!page || modelLoading.has(id)) return
  modelLoading.add(id)
  modelErrors.delete(id)
  try {
    const data = await channelDetectionAPI.models(id, page.signal)
    if (isActivePage(page)) models[id] = data
  } catch {
    if (isActivePage(page)) modelErrors.add(id)
  } finally {
    if (isActivePage(page)) modelLoading.delete(id)
  }
}

async function load() {
  const page = activePage()
  if (!page) return
  loading.value = true
  try {
    const data = await channelDetectionAPI.config(page.signal)
    if (!isActivePage(page)) return
    config.value = { ...data, vision_concurrency: data.vision_concurrency ?? 1 }
    savedGroups.value = data.groups.map(group => ({ ...group }))
    populateReviewerDraft()
    // Keep a usable pausing control even if the group directory is unavailable.
    void loadGroups()
  } catch (error) {
    if (!isActivePage(page)) return
    const status = (error as { status?: number } | null)?.status
    loadError.value = status === 404 ? 'channelDetection.featureOff' : 'channelDetection.loadError'
  } finally {
    if (isActivePage(page)) loading.value = false
  }
}

function populateReviewerDraft() {
  const previous = savedCustomReviewer.value
  reviewer.base_url = previous?.base_url ?? ''
  reviewer.protocol = previous?.protocol ?? defaultProtocol
  reviewer.model = previous?.model ?? ''
}

function setReviewerProtocol(protocol: unknown) {
  const selected = protocolValues.find(value => value === protocol)
  if (selected && !saving.value) reviewer.protocol = selected
}

async function clearReviewer() {
  reviewerCleared.value = Boolean(savedCustomReviewer.value || legacyReviewer.value)
  reviewer.base_url = ''
  reviewer.protocol = defaultProtocol
  reviewer.model = ''
  reviewerKey.value = ''
  resetReviewerFeedback()
  await nextTick()
  document.getElementById('detection-review-url')?.focus()
}

async function loadGroups() {
  const page = activePage()
  if (!page || directoryLoading.value) return
  directoryLoading.value = true
  directoryError.value = false
  try {
    const data = await channelDetectionAPI.groups(page.signal)
    if (!isActivePage(page)) return
    groups.value = data
    for (const row of groupRows.value) {
      if (row.selection && row.selectable) void loadModels(row.id)
    }
  } catch {
    if (!isActivePage(page)) return
    groups.value = []
    directoryError.value = true
  } finally {
    if (isActivePage(page)) directoryLoading.value = false
  }
}

function scheduleResults() {
  window.clearTimeout(resultsTimer)
  if (document.hidden || !pageRequest) return
  const active = busyGroups.size > 0 || awaitingResults.size > 0 || [...results.value.values()].some(result =>
    result.trigger_state === 'running' || result.trigger_state === 'busy' ||
    result.latest_review?.status === 'running' || result.latest_review?.status === 'pending' ||
    result.latest_review?.status === 'reviewing',
  )
  resultsTimer = window.setTimeout(() => void loadResults(), active ? 4_000 : 60_000)
}

async function loadResults(replace = false) {
  const page = activePage()
  if (!page || (resultsRequest && !replace)) return
  resultsRequest?.abort()
  window.clearTimeout(resultsTimer)
  const request = new AbortController()
  resultsRequest = request
  resultsLoading.value = true
  try {
    const data = await channelDetectionAPI.adminResults(request.signal)
    if (request.signal.aborted || !isActivePage(page)) return
    results.value = new Map(data.map(result => [result.group_id, result]))
    busyGroups.clear()
    awaitingResults.clear()
    resultsError.value = false
  } catch (error) {
    if (request.signal.aborted || !isActivePage(page)) return
    const status = (error as { status?: number } | null)?.status
    resultsError.value = status !== 404
    if (status === 404) {
      results.value.clear()
      busyGroups.clear()
      awaitingResults.clear()
    }
  } finally {
    if (resultsRequest === request) {
      resultsRequest = undefined
      resultsLoading.value = false
      scheduleResults()
    }
  }
}

async function trigger(id: number) {
  const page = activePage()
  const row = rows.value.find(group => group.id === id)
  if (!page || !row?.selection || row.triggerBlock) return
  startingGroups.add(id)
  delete triggerErrors[id]
  try {
    await channelDetectionAPI.trigger(id, page.signal)
  } catch (error) {
    if (!isActivePage(page)) return
    const reason = (error as { reason?: string } | null)?.reason
    if (reason === 'CHANNEL_DETECTION_BUSY') {
      busyGroups.add(id)
      triggerErrors[id] = 'channelDetection.busyRetry'
    } else {
      triggerErrors[id] = 'channelDetection.triggerError'
    }
  } finally {
    if (isActivePage(page)) {
      awaitingResults.add(id)
      startingGroups.delete(id)
      void loadResults(true)
    }
  }
}

function handleVisibilityChange() {
  if (document.hidden) window.clearTimeout(resultsTimer)
  else void loadResults()
}

function setGroup(id: number, enabled: boolean) {
  if (!config.value || saving.value) return
  if (!enabled) {
    config.value.groups = config.value.groups.filter(group => group.group_id !== id)
    if (config.value.groups.length === 0) config.value.enabled = false
    return
  }
  const row = rows.value.find(group => group.id === id)
  if (!row?.selectable || row.selection || config.value.groups.length >= 16) return
  config.value.groups.push({ group_id: id, model: '' })
  void loadModels(id)
}

function setModel(selection: DetectionSelection | undefined, model: unknown) {
  if (selection && typeof model === 'string' && models[selection.group_id]?.includes(model)) {
    selection.model = model
  }
}

const reviewerErrors = new Map([
  ['CHANNEL_DETECTION_INVALID_VISION_REVIEWER', 'channelDetection.invalidReviewer'],
  ['CHANNEL_DETECTION_VISION_INVALID_URL', 'channelDetection.reviewerInvalidURL'],
  ['CHANNEL_DETECTION_VISION_KEY_REQUIRED', 'channelDetection.reviewerKeyRequired'],
  ['CHANNEL_DETECTION_VISION_NOT_INDEPENDENT', 'channelDetection.reviewerNotIndependent'],
  ['CHANNEL_DETECTION_VISION_ENCRYPTION_UNAVAILABLE', 'channelDetection.reviewerEncryptionUnavailable'],
])
const saveErrors = new Map([
  ['CHANNEL_DETECTION_DISABLED', 'channelDetection.featureOff'],
  ['CHANNEL_DETECTION_INVALID_CONFIG', 'channelDetection.invalidConfig'],
  ['CHANNEL_DETECTION_INVALID_MODEL', 'channelDetection.invalidModel'],
])
const reviewerTestFailures = new Set<DetectionVisionTestFailure>([
  'busy', 'challenge_mismatch', 'account_unavailable', 'raster_failed', 'upstream_failed',
  'invalid_response', 'timeout', 'interrupted',
])

function resetReviewerFeedback() {
  activeVisionTest?.abort()
  activeVisionTest = undefined
  testingReviewer.value = false
  reviewerError.value = ''
  reviewerTestPassed.value = false
}

watch([() => reviewer.base_url, () => reviewer.protocol], () => {
  reviewerKey.value = ''
}, { flush: 'sync' })

watch([reviewer, reviewerKey, () => config.value?.groups], resetReviewerFeedback, { deep: true, flush: 'sync' })

function focusReviewerField(field: string) {
  document.getElementById('detection-review-' + field)?.focus()
}

function reviewerValidationError(message: string, field: string) {
  reviewerError.value = 'channelDetection.' + message
  focusReviewerField(field)
}

function buildReviewerInput(): DetectionVisionReviewerInput | undefined {
  if (!reviewer.base_url.startsWith('https://')) {
    reviewerValidationError('reviewerInvalidURL', 'url')
  } else if (!reviewer.model) {
    reviewerValidationError('invalidReviewer', 'model')
  } else if (!reviewerKey.value && !canSubmitWithoutKey.value) {
    reviewerValidationError('reviewerKeyRequired', 'key')
  } else {
    return { ...reviewer, ...(reviewerKey.value ? { api_key: reviewerKey.value } : {}) }
  }
}

async function testReviewer() {
  const page = activePage()
  if (!page || !config.value || saving.value || testingReviewer.value) return
  resetReviewerFeedback()
  const input = buildReviewerInput()
  if (!input) return
  const groups = config.value.groups.map(({ group_id, model }) => ({ group_id, model }))
  const request = new AbortController()
  activeVisionTest = request
  testingReviewer.value = true
  try {
    const { passed, failure } = await channelDetectionAPI.testVision({ vision_reviewer: input, groups }, request.signal)
    if (request.signal.aborted || !isActivePage(page)) return
    reviewerTestPassed.value = passed
    if (!passed) {
      reviewerError.value = failure && reviewerTestFailures.has(failure)
        ? 'channelDetection.reviewerTestFailures.' + failure
        : 'channelDetection.reviewerTestError'
    }
  } catch (error) {
    if (request.signal.aborted || !isActivePage(page)) return
    const reason = (error as { reason?: string } | null)?.reason
    reviewerError.value = reviewerErrors.get(reason ?? '') ?? 'channelDetection.reviewerTestError'
  } finally {
    if (activeVisionTest === request) {
      activeVisionTest = undefined
      testingReviewer.value = false
    }
  }
}

async function refreshSavedReviewer(settings: DetectionConfig, page: AbortController) {
  try {
    const { vision_reviewer } = await channelDetectionAPI.config(page.signal)
    if (!isActivePage(page)) return
    settings.vision_reviewer = vision_reviewer
    populateReviewerDraft()
  } catch {
    // The PUT already succeeded. Keep the submitted URL and public key status.
  }
}

async function save() {
  const page = activePage()
  if (!page || !config.value || saving.value) return
  const current = config.value
  saved.value = false
  saveError.value = ''
  resetReviewerFeedback()
  if (config.value.groups.some(group => !group.model)) {
    saveError.value = 'channelDetection.invalidModel'
    return
  }
  const { vision_reviewer: previous, ...otherSettings } = config.value
  const settings: DetectionConfigInput = { ...otherSettings, groups: otherSettings.groups.map(group => ({ ...group })) }
  let reviewerInput: DetectionVisionReviewerInput | undefined
  const reviewerChanged = hasReviewerDraft.value
    && (reviewerCleared.value || reviewerKey.value || reviewer.base_url !== previous?.base_url
      || reviewer.protocol !== (previous?.protocol ?? defaultProtocol) || reviewer.model !== previous?.model)
  if (reviewerChanged || (!hasReviewerDraft.value && savedCustomReviewer.value && !reviewerCleared.value)) {
    reviewerInput = buildReviewerInput()
    if (!reviewerInput) return
    settings.vision_reviewer = reviewerInput
  } else if (reviewerCleared.value) {
    settings.vision_reviewer = {}
  }
  saving.value = true
  let reviewerErrorField: string | undefined
  try {
    await channelDetectionAPI.save(settings, page.signal)
    if (!isActivePage(page)) return
    savedGroups.value = settings.groups
    results.value.clear()
    void loadResults(true)
    reviewerKey.value = ''
    if (reviewerInput) {
      current.vision_reviewer = { ...reviewer, has_api_key: true }
    } else if (reviewerCleared.value) {
      current.vision_reviewer = null
    }
    reviewerCleared.value = false
    saved.value = true
    if (!current.enabled) detectionStore.setPublicEnabled(false)
    void detectionStore.refresh(true)
    if (settings.vision_reviewer) await refreshSavedReviewer(current, page)
  } catch (error) {
    if (!isActivePage(page)) return
    const reason = (error as { reason?: string } | null)?.reason
    const reviewerIssue = reviewerErrors.get(reason ?? '')
    if (reviewerIssue) {
      reviewerError.value = reviewerIssue
      reviewerErrorField = reason === 'CHANNEL_DETECTION_VISION_KEY_REQUIRED' ? 'key' : 'error'
    } else {
      saveError.value = saveErrors.get(reason ?? '') ?? 'channelDetection.saveError'
    }
  } finally {
    if (isActivePage(page)) saving.value = false
  }
  if (reviewerErrorField) {
    await nextTick()
    if (isActivePage(page)) focusReviewerField(reviewerErrorField)
  }
}

function stopPage() {
  pageRequest?.abort()
  pageRequest = undefined
  resultsRequest?.abort()
  resultsRequest = undefined
  window.clearTimeout(resultsTimer)
  resetReviewerFeedback()
}

function startPage() {
  pageRequest = new AbortController()
  bindSessionSignal(pageRequest.signal)
  void load()
  void loadResults()
}

function activePage() {
  if (pageRequest && staleSessionSignal(pageRequest.signal)) {
    clearPage()
    loadError.value = 'channelDetection.sessionChanged'
  }
  return pageRequest
}

function isActivePage(page: AbortController) {
  return page === pageRequest && activePage() === page
}

function clearPage() {
  stopPage()
  config.value = undefined
  loading.value = false
  reviewerCleared.value = false
  reviewerKey.value = ''
  populateReviewerDraft()
  saved.value = false
  saveError.value = ''
  saving.value = false
  savedGroups.value = []
  groups.value = []
  directoryLoading.value = false
  directoryError.value = false
  for (const key of Object.keys(models)) delete models[Number(key)]
  modelLoading.clear()
  modelErrors.clear()
  results.value.clear()
  resultsLoading.value = false
  resultsError.value = false
  startingGroups.clear()
  busyGroups.clear()
  awaitingResults.clear()
  for (const key of Object.keys(triggerErrors)) delete triggerErrors[Number(key)]
}

function handleStorageChange() {
  activePage()
}

onMounted(() => {
  startPage()
  document.addEventListener('visibilitychange', handleVisibilityChange)
  window.addEventListener('storage', handleStorageChange)
})

onBeforeUnmount(() => {
  stopPage()
  document.removeEventListener('visibilitychange', handleVisibilityChange)
  window.removeEventListener('storage', handleStorageChange)
})

watch(() => authStore.sessionIdentity, () => {
  clearPage()
  if (authStore.isAuthenticated && authStore.isAdmin) startPage()
  else loadError.value = 'channelDetection.sessionChanged'
})
</script>
