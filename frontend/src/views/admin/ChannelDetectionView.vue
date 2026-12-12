<template>
  <AppLayout>
    <h1 class="page-title lg:hidden">{{ t('channelDetection.adminTitle') }}</h1>
    <p v-if="loading" role="status" class="text-sm text-gray-500 dark:text-dark-400">{{ t('common.loading') }}</p>
    <div v-else-if="!config" class="card space-y-3 p-5">
      <p role="alert">{{ t(loadError) }}</p>
      <button type="button" class="btn btn-secondary" @click="load">{{ t('channelDetection.retry') }}</button>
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
            <div v-if="group.selection" class="max-w-md">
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
              <p v-if="modelLoading.has(group.id)" role="status" class="mt-2 text-sm text-gray-500 dark:text-dark-400">{{ t('common.loading') }}</p>
              <div v-else-if="modelErrors.has(group.id) && group.selectable" class="mt-2 flex flex-wrap items-center gap-2">
                <p role="alert" class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.modelLoadError') }}</p>
                <button type="button" class="btn btn-secondary" @click="loadModels(group.id)">{{ t('channelDetection.retry') }}</button>
              </div>
              <p v-else-if="group.selectable && models[group.id]?.length === 0" class="mt-2 text-sm text-gray-500 dark:text-dark-400">{{ t('channelDetection.noModels') }}</p>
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
import {
  channelDetectionAPI,
  type DetectionConfig,
  type DetectionConfigInput,
  type DetectionGroupOption,
  type DetectionSelection,
  type DetectionVisionProtocol,
  type DetectionVisionReviewerInput,
  type DetectionVisionTestFailure,
} from '@/api/channelDetection'
import { useChannelDetectionStore } from '@/stores/channelDetection'

const { t } = useI18n()
const detectionStore = useChannelDetectionStore()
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
const rows = computed(() => {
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
  if (modelLoading.has(id)) return
  modelLoading.add(id)
  modelErrors.delete(id)
  try {
    models[id] = await channelDetectionAPI.models(id)
  } catch {
    modelErrors.add(id)
  } finally {
    modelLoading.delete(id)
  }
}

async function load() {
  loading.value = true
  try {
    config.value = await channelDetectionAPI.config()
    populateReviewerDraft()
    // Keep a usable pausing control even if the group directory is unavailable.
    void loadGroups()
  } catch (error) {
    const { status } = error as { status?: number }
    loadError.value = status === 404 ? 'channelDetection.featureOff' : 'channelDetection.loadError'
  } finally {
    loading.value = false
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
  directoryLoading.value = true
  directoryError.value = false
  try {
    groups.value = await channelDetectionAPI.groups()
    for (const row of rows.value) {
      if (row.selection && row.selectable) void loadModels(row.id)
    }
  } catch {
    groups.value = []
    directoryError.value = true
  } finally {
    directoryLoading.value = false
  }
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
  if (!config.value || saving.value || testingReviewer.value) return
  resetReviewerFeedback()
  const input = buildReviewerInput()
  if (!input) return
  const groups = config.value.groups.map(({ group_id, model }) => ({ group_id, model }))
  const request = new AbortController()
  activeVisionTest = request
  testingReviewer.value = true
  try {
    const { passed, failure } = await channelDetectionAPI.testVision({ vision_reviewer: input, groups }, request.signal)
    if (request.signal.aborted) return
    reviewerTestPassed.value = passed
    if (!passed) {
      reviewerError.value = failure && reviewerTestFailures.has(failure)
        ? 'channelDetection.reviewerTestFailures.' + failure
        : 'channelDetection.reviewerTestError'
    }
  } catch (error) {
    if (request.signal.aborted) return
    const reason = (error as { reason?: string } | null)?.reason
    reviewerError.value = reviewerErrors.get(reason ?? '') ?? 'channelDetection.reviewerTestError'
  } finally {
    if (activeVisionTest === request) {
      activeVisionTest = undefined
      testingReviewer.value = false
    }
  }
}

async function refreshSavedReviewer(settings: DetectionConfig) {
  try {
    const { vision_reviewer } = await channelDetectionAPI.config()
    settings.vision_reviewer = vision_reviewer
    populateReviewerDraft()
  } catch {
    // The PUT already succeeded. Keep the submitted URL and public key status.
  }
}

async function save() {
  if (!config.value || saving.value) return
  const current = config.value
  saved.value = false
  saveError.value = ''
  resetReviewerFeedback()
  if (config.value.groups.some(group => !group.model)) {
    saveError.value = 'channelDetection.invalidModel'
    return
  }
  const { vision_reviewer: previous, ...otherSettings } = config.value
  const settings: DetectionConfigInput = otherSettings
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
    await channelDetectionAPI.save(settings)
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
    if (settings.vision_reviewer) await refreshSavedReviewer(current)
  } catch (error) {
    const reason = (error as { reason?: string } | null)?.reason
    const reviewerIssue = reviewerErrors.get(reason ?? '')
    if (reviewerIssue) {
      reviewerError.value = reviewerIssue
      reviewerErrorField = reason === 'CHANNEL_DETECTION_VISION_KEY_REQUIRED' ? 'key' : 'error'
    } else {
      saveError.value = saveErrors.get(reason ?? '') ?? 'channelDetection.saveError'
    }
  } finally {
    saving.value = false
  }
  if (reviewerErrorField) {
    await nextTick()
    focusReviewerField(reviewerErrorField)
  }
}

onMounted(load)
onBeforeUnmount(resetReviewerFeedback)
</script>
