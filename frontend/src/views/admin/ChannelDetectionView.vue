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
          <h2 id="detection-review" tabindex="-1" class="font-serif text-lg text-gray-950 dark:text-dark-50">{{ t('channelDetection.visionReviewer') }}</h2>
          <p id="detection-review-hint" class="text-sm text-gray-500 dark:text-dark-400">{{ t('channelDetection.visionReviewerHint') }}</p>
        </div>
        <div class="grid max-w-2xl gap-4 sm:grid-cols-2">
          <div>
            <label for="detection-review-account" class="input-label">{{ t('channelDetection.reviewerAccount') }}</label>
            <Select
              id="detection-review-account"
              :aria-label="t('channelDetection.reviewerAccount')"
              aria-describedby="detection-review-hint"
              :model-value="reviewer.account_id || null"
              :options="reviewerOptions"
              :placeholder="t('channelDetection.selectReviewer')"
              :disabled="saving || reviewerAccountsLoading || reviewerAccountsError"
              searchable
              @update:model-value="setReviewerAccount"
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
              :disabled="saving || !reviewer.account_id"
              :required="Boolean(reviewer.account_id)"
            />
          </div>
        </div>
        <p v-if="reviewerAccountsLoading" role="status" class="text-sm text-gray-500 dark:text-dark-400">{{ t('common.loading') }}</p>
        <div v-else-if="reviewerAccountsError" class="flex flex-wrap items-center gap-2">
          <p role="alert" class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.reviewerAccountLoadError') }}</p>
          <button type="button" class="btn btn-secondary" @click="loadReviewerAccounts">{{ t('channelDetection.retry') }}</button>
        </div>
        <button
          v-if="reviewer.account_id"
          type="button"
          class="btn btn-secondary"
          :disabled="saving"
          @click="clearReviewer"
        >{{ t('channelDetection.clearReviewer') }}</button>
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
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { list as listAccounts } from '@/api/admin/accounts'
import { channelDetectionAPI, type DetectionConfig, type DetectionGroupOption, type DetectionSelection, type DetectionVisionReviewer } from '@/api/channelDetection'
import { useChannelDetectionStore } from '@/stores/channelDetection'
import type { AccountListItem } from '@/types'

const { t } = useI18n()
const detectionStore = useChannelDetectionStore()
const config = ref<DetectionConfig>()
const reviewer = reactive<DetectionVisionReviewer>({ account_id: 0, model: '' })
const reviewerAccounts = ref<Pick<AccountListItem, 'id' | 'name' | 'group_ids'>[]>([])
const reviewerAccountsLoading = ref(false)
const reviewerAccountsError = ref(false)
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
const reviewerOptions = computed(() => {
  const groupIDs = new Set(config.value?.groups.map(group => group.group_id))
  const options: { value: number; label: string; disabled?: boolean }[] = reviewerAccounts.value
    .filter(account => !account.group_ids?.some(id => groupIDs.has(id)))
    .map(account => ({ value: account.id, label: account.name }))
  if (reviewer.account_id && !options.some(option => option.value === reviewer.account_id)) {
    const account = reviewerAccounts.value.find(account => account.id === reviewer.account_id)
    const label = account?.name ?? t('channelDetection.reviewerAccountID', { id: reviewer.account_id })
    const directoryAvailable = !reviewerAccountsLoading.value && !reviewerAccountsError.value
    options.unshift({
      value: reviewer.account_id,
      label: directoryAvailable ? t('channelDetection.reviewerAccountUnavailable', { account: label }) : label,
      disabled: true,
    })
  }
  return options
})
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
    reviewer.account_id = config.value.vision_reviewer?.account_id ?? 0
    reviewer.model = config.value.vision_reviewer?.model ?? ''
    // Keep a usable pausing control even if the group directory is unavailable.
    void loadGroups()
    void loadReviewerAccounts()
  } catch (error) {
    const { status } = error as { status?: number }
    loadError.value = status === 404 ? 'channelDetection.featureOff' : 'channelDetection.loadError'
  } finally {
    loading.value = false
  }
}

async function loadReviewerAccounts() {
  if (reviewerAccountsLoading.value) return
  reviewerAccountsLoading.value = true
  reviewerAccountsError.value = false
  try {
    const options: typeof reviewerAccounts.value = []
    const filters = { platform: 'openai', type: 'apikey', status: 'active', lite: '1' }
    for (let page = 1; ; page++) {
      const result = await listAccounts(page, 100, filters)
      for (const account of result.items) {
        const hasQuota = [account.quota_limit, account.quota_daily_limit, account.quota_weekly_limit]
          .some(limit => (limit ?? 0) > 0)
        if (account.schedulable && !hasQuota) {
          options.push({ id: account.id, name: account.name, group_ids: account.group_ids })
        }
      }
      if (page >= result.pages) break
    }
    reviewerAccounts.value = options
  } catch {
    reviewerAccountsError.value = true
  } finally {
    reviewerAccountsLoading.value = false
  }
}

function setReviewerAccount(accountID: unknown) {
  if (typeof accountID === 'number' && reviewerOptions.value.some(option => option.value === accountID && !option.disabled)) {
    reviewer.account_id = accountID
  }
}

async function clearReviewer() {
  reviewer.account_id = 0
  reviewer.model = ''
  await nextTick()
  const control = document.getElementById('detection-review-account')
  if (control instanceof HTMLButtonElement && !control.disabled) {
    control.focus()
  } else {
    document.getElementById('detection-review')?.focus()
  }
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

const saveErrors: Record<string, string> = {
  CHANNEL_DETECTION_DISABLED: 'channelDetection.featureOff',
  CHANNEL_DETECTION_INVALID_CONFIG: 'channelDetection.invalidConfig',
  CHANNEL_DETECTION_INVALID_MODEL: 'channelDetection.invalidModel',
  CHANNEL_DETECTION_INVALID_VISION_REVIEWER: 'channelDetection.invalidReviewer',
}

async function save() {
  if (!config.value || saving.value) return
  saved.value = false
  saveError.value = ''
  if (config.value.groups.some(group => !group.model)) {
    saveError.value = 'channelDetection.invalidModel'
    return
  }
  const visionReviewer = { account_id: reviewer.account_id, model: reviewer.model.trim() }
  if (visionReviewer.account_id && !visionReviewer.model) {
    saveError.value = 'channelDetection.invalidReviewer'
    return
  }
  const previousReviewer = config.value.vision_reviewer
  const reviewerChanged = visionReviewer.account_id !== (previousReviewer?.account_id ?? 0)
    || visionReviewer.model !== (previousReviewer?.model ?? '')
  const settings = { ...config.value }
  if (reviewerChanged) {
    settings.vision_reviewer = visionReviewer
  } else {
    // Let the server retain the saved reviewer when only other settings change.
    delete settings.vision_reviewer
  }
  saving.value = true
  try {
    await channelDetectionAPI.save(settings)
    if (reviewerChanged) config.value = settings
    saved.value = true
    if (!config.value.enabled) detectionStore.setPublicEnabled(false)
    void detectionStore.refresh(true)
  } catch (error) {
    const { reason } = error as { reason?: string }
    saveError.value = (reason && saveErrors[reason]) || 'channelDetection.saveError'
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>
