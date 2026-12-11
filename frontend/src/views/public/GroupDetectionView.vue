<template>
  <AppLayout>
    <section class="mx-auto max-w-5xl space-y-4">
      <h1 class="page-title lg:hidden">{{ t('channelDetection.publicTitle') }}</h1>
      <p v-if="loading" role="status" class="card p-5 text-sm text-gray-600 dark:text-dark-300">{{ t('common.loading') }}</p>
      <div v-else-if="errorKey" class="card space-y-3 p-5">
        <p role="status">{{ t(errorKey) }}</p>
        <button v-if="errorKey === 'channelDetection.loadError'" type="button" class="btn btn-secondary" @click="load()">{{ t('channelDetection.retry') }}</button>
      </div>
      <p v-else-if="!groups.length" class="card p-5 text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.empty') }}</p>
      <div v-else class="grid grid-cols-[repeat(auto-fill,minmax(min(100%,19rem),1fr))] gap-4">
        <article v-for="group in groups" :key="group.group_id ?? group.name" class="card min-w-0 self-start overflow-hidden">
          <div class="grid aspect-square min-w-0 grid-rows-[auto_minmax(0,1fr)] gap-2.5 p-3 sm:p-4">
            <header class="min-w-0">
              <h2 :title="group.name" class="truncate font-serif text-xl font-normal leading-6 text-gray-950 dark:text-dark-50">{{ group.name }}</h2>
              <div class="flex min-w-0 items-baseline justify-between gap-2 text-xs leading-4 text-gray-600 dark:text-dark-300">
                <p :title="group.model" class="min-w-0 truncate">{{ group.model }}</p>
                <time v-if="!group.latest_review && group.sample?.svg" :datetime="group.sample.checked_at" class="shrink-0 text-gray-500 dark:text-dark-400">
                  {{ formatTime(group.sample.checked_at) }}
                </time>
              </div>
              <div v-if="group.latest_review" class="mt-2 flex flex-wrap items-baseline gap-x-2 gap-y-1 text-xs leading-4">
                <span class="font-medium" :class="reviewTone(group.latest_review)" aria-live="polite" aria-atomic="true">
                  <span class="sr-only">{{ group.name }} </span>
                  {{ t('channelDetection.reviewResult.' + (group.latest_review.status === 'complete' ? group.latest_review.final : group.latest_review.status)) }}
                </span>
                <span v-if="group.latest_review.status === 'complete'" class="text-gray-600 dark:text-dark-300">
                  {{ t('channelDetection.reviewSource.' + group.latest_review.source) }}
                </span>
                <time :datetime="group.latest_review.checked_at" class="text-gray-500 dark:text-dark-400">
                  {{ formatTime(group.latest_review.checked_at) }}
                </time>
              </div>
            </header>
            <template v-if="group.sample?.svg">
              <figure class="grid min-h-0 min-w-0 grid-rows-[auto_minmax(0,1fr)] gap-1">
                <figcaption class="flex flex-wrap items-baseline justify-between gap-x-2 text-xs leading-4 text-gray-700 dark:text-dark-200">
                  <span class="inline-flex flex-wrap items-baseline gap-x-2">
                    <span class="font-medium">{{ t('channelDetection.pelican') }}</span>
                    <span
                      v-if="group.latest_review && group.sample.checked_at !== group.latest_review.checked_at"
                      class="text-gray-500 dark:text-dark-400"
                    >{{ t('channelDetection.previousSample') }}</span>
                  </span>
                  <time v-if="group.latest_review" :datetime="group.sample.checked_at" class="text-gray-500 dark:text-dark-400">
                    {{ formatTime(group.sample.checked_at) }}
                  </time>
                </figcaption>
                <div class="detection-preview grid min-h-0 min-w-0 place-items-center">
                  <img
                    :src="imageSource(group.sample.svg)"
                    :alt="t('channelDetection.pelicanAlt')"
                    class="detection-art rounded-lg border border-gray-200 bg-[#fbfaf7] object-contain dark:border-dark-600"
                    loading="lazy"
                    decoding="async"
                  />
                </div>
              </figure>
            </template>
            <p v-else class="text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.noSample') }}</p>
          </div>
          <footer v-if="administrator && group.group_id" class="space-y-2 border-t border-gray-200 bg-gray-50 px-3 py-2.5 dark:border-dark-700 dark:bg-dark-900/40 sm:px-4">
            <p v-if="group.latest_review?.status === 'review_failed' && group.vision_failure" class="text-xs text-gray-600 dark:text-dark-300">
              {{ t('channelDetection.visionFailure.' + group.vision_failure) }}
            </p>
            <p v-else-if="group.latest_review?.status === 'detection_failed' && group.latest?.pelican_status === 'untested'" class="text-xs text-gray-600 dark:text-dark-300">
              {{ t('channelDetection.noSend') }}
            </p>
            <p v-else-if="!group.latest_review && group.latest" class="text-xs text-gray-600 dark:text-dark-300">
              {{ group.latest.checked_at ? t('channelDetection.latestResult', {
                time: formatTime(group.latest.checked_at),
                status: t(latestStatuses[group.latest.pelican_status]),
              }) : t(latestStatuses[group.latest.pelican_status]) }}
            </p>
            <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
              <button
                type="button"
                class="btn btn-secondary btn-sm gap-1.5"
                :disabled="pendingTriggers.has(group.group_id) || group.trigger_state === 'running' || group.trigger_state === 'busy'"
                @click="trigger(group.group_id)"
              >
                <Icon name="play" size="sm" aria-hidden="true" />
                {{ t(pendingTriggers.has(group.group_id) ? 'channelDetection.triggering' : group.trigger_state === 'running' ? 'channelDetection.running' : 'channelDetection.trigger') }}
              </button>
              <div v-if="group.confirmation && group.sample_id && group.latest?.checked_at" class="ml-auto flex items-center gap-2 text-xs text-gray-700 dark:text-dark-200">
                <span>{{ t('channelDetection.degradationQuestion') }}</span>
                <button type="button" class="btn btn-secondary btn-sm" @click="openConfirmation(group)">{{ t('channelDetection.yes') }}</button>
              </div>
            </div>
            <p v-if="group.trigger_state === 'busy'" role="status" class="text-xs text-gray-600 dark:text-dark-300">
              {{ t('channelDetection.busy') }}
            </p>
          </footer>
        </article>
      </div>
    </section>
    <ConfirmDialog
      :show="administrator && !!confirmation"
      :title="t('channelDetection.confirmTitle')"
      :message="confirmation ? t('channelDetection.confirmMessage', {
        account: confirmation.scope.account_name,
        minutes: confirmation.scope.suspend_minutes,
        group: confirmation.name,
        time: formatTime(confirmation.checkedAt),
      }) : ''"
      :confirm-text="t(confirming ? 'channelDetection.confirming' : 'channelDetection.confirmAction')"
      :cancel-text="t('common.cancel')"
      danger
      @confirm="confirm"
      @cancel="closeConfirmation"
    >
      <ul v-if="confirmation" class="list-disc space-y-1 pl-5 text-sm text-gray-700 dark:text-dark-200">
        <li v-for="group in confirmation.scope.groups" :key="group.id" class="[overflow-wrap:anywhere]">{{ group.name }}</li>
      </ul>
    </ConfirmDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { getGroupProvider, KEY_GROUP_PROVIDERS } from '@/utils/keyGroupProviders'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { channelDetectionAPI, type AdminDetectionGroup, type DetectionConfirmationScope, type DetectionReview, type PublicDetectionGroup } from '@/api/channelDetection'
import { useAppStore, useAuthStore } from '@/stores'
import { useChannelDetectionStore } from '@/stores/channelDetection'

const { t, locale } = useI18n()
const detectionStore = useChannelDetectionStore()
const authStore = useAuthStore()
const appStore = useAppStore()
const administrator = computed(() => authStore.isAuthenticated && authStore.isAdmin)
type DetectionCard = PublicDetectionGroup & Partial<AdminDetectionGroup>
const groups = ref<DetectionCard[]>([])
const loading = ref(true)
const errorKey = ref('')
const pendingTriggers = ref(new Set<number>())
const confirming = ref(false)
const confirmation = ref<{
  groupID: number
  name: string
  checkedAt: string
  sampleID: string
  scope: DetectionConfirmationScope
}>()
const latestStatuses = {
  generated: 'channelDetection.latestGenerated',
  error: 'channelDetection.latestError',
  untested: 'channelDetection.noSend',
}
const qualityTone = {
  normal: 'text-emerald-700 dark:text-emerald-300',
  suspected: 'text-amber-700 dark:text-amber-300',
  obvious: 'text-red-700 dark:text-red-300',
}

function reviewTone(review: DetectionReview) {
  return review.status === 'complete' ? qualityTone[review.final] : 'text-gray-700 dark:text-dark-200'
}

let request: AbortController | undefined
let refreshTimer: number | undefined
let runningTimer: number | undefined
let mounted = false

async function load(replace = false) {
  if (!mounted || (request && !replace)) return
  request?.abort()
  const owner = authStore.sessionIdentity
  const controller = new AbortController()
  request = controller
  try {
    const results = administrator.value
      ? await channelDetectionAPI.adminResults(controller.signal)
      : await channelDetectionAPI.results(controller.signal)
    if (controller.signal.aborted || owner !== authStore.sessionIdentity) return
    // The API already orders by base multiplier. Stable sorting preserves ties.
    const rank = (group: DetectionCard) => KEY_GROUP_PROVIDERS.indexOf(
      getGroupProvider({ platform: group.platform ?? '', display_category: group.display_category })
    )
    groups.value = [...results].sort((a, b) => rank(a) - rank(b))
    const target = confirmation.value
    if (target && !confirming.value && !groups.value.some(group =>
      group.group_id === target.groupID && group.sample_id === target.sampleID &&
      group.confirmation?.scope_version === target.scope.scope_version
    )) {
      confirmation.value = undefined
      appStore.showError(t('channelDetection.confirmationChanged'))
    }
    errorKey.value = ''
    detectionStore.setPublicEnabled(true)
  } catch (error) {
    if (controller.signal.aborted || owner !== authStore.sessionIdentity) return
    const { status } = error as { status?: number }
    groups.value = []
    if (!confirming.value) confirmation.value = undefined
    errorKey.value = status === 404 ? 'channelDetection.publicOff' : 'channelDetection.loadError'
    if (status === 404) detectionStore.setPublicEnabled(false)
  } finally {
    if (!controller.signal.aborted) loading.value = false
    if (request === controller) request = undefined
  }
}

async function trigger(groupID: number) {
  if (pendingTriggers.value.has(groupID) || !administrator.value) return
  const owner = authStore.sessionIdentity
  pendingTriggers.value.add(groupID)
  try {
    await channelDetectionAPI.trigger(groupID)
  } catch (error) {
    if (owner !== authStore.sessionIdentity) return
    const reason = (error as { reason?: string }).reason
    appStore.showError(t(reason === 'CHANNEL_DETECTION_BUSY' ? 'channelDetection.busyRetry' : 'channelDetection.triggerError'))
  } finally {
    if (owner === authStore.sessionIdentity) await load(true)
    if (owner === authStore.sessionIdentity) pendingTriggers.value.delete(groupID)
  }
}

function openConfirmation(group: DetectionCard) {
  if (administrator.value && !confirming.value && group.group_id && group.sample_id && group.confirmation && group.latest?.checked_at) {
    confirmation.value = {
      groupID: group.group_id, name: group.name, checkedAt: group.latest.checked_at,
      sampleID: group.sample_id, scope: group.confirmation,
    }
  }
}

function closeConfirmation() {
  if (!confirming.value) confirmation.value = undefined
}

async function confirm() {
  const target = confirmation.value
  if (!target || confirming.value || !administrator.value) return
  const owner = authStore.sessionIdentity
  confirming.value = true
  try {
    const result = await channelDetectionAPI.confirm(target.groupID, target.sampleID, target.scope.scope_version)
    if (owner !== authStore.sessionIdentity) return
    appStore.showSuccess(t(result.sync_pending ? 'channelDetection.confirmationPending' : 'channelDetection.confirmed', {
      until: formatTime(result.until),
    }))
  } catch (error) {
    if (owner !== authStore.sessionIdentity) return
    const { status, reason } = error as { status?: number; reason?: string }
    const key = reason === 'CHANNEL_DETECTION_ALREADY_PROTECTED'
      ? 'channelDetection.alreadyProtected'
      : status === 409 || status === 404 ? 'channelDetection.confirmationChanged' : 'channelDetection.confirmationError'
    appStore.showError(t(key))
  } finally {
    if (owner === authStore.sessionIdentity) {
      confirmation.value = undefined
      await load(true)
      if (owner === authStore.sessionIdentity) confirming.value = false
    }
  }
}

function imageSource(svg: string) {
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
}

function formatTime(date: string) {
  return new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(date))
}

function loadIfVisible() {
  if (!document.hidden) void load()
}

onMounted(() => {
  mounted = true
  void load()
  refreshTimer = window.setInterval(loadIfVisible, 60_000)
  runningTimer = window.setInterval(() => {
    if (administrator.value && groups.value.some(group =>
      group.trigger_state === 'running' || group.trigger_state === 'busy' ||
      group.latest_review?.status === 'running' || group.latest_review?.status === 'pending'
    )) {
      loadIfVisible()
    }
  }, 4_000)
  document.addEventListener('visibilitychange', loadIfVisible)
})

onBeforeUnmount(() => {
  mounted = false
  request?.abort()
  window.clearInterval(refreshTimer)
  window.clearInterval(runningTimer)
  document.removeEventListener('visibilitychange', loadIfVisible)
})

watch([administrator, () => authStore.sessionIdentity], () => {
  pendingTriggers.value.clear()
  confirming.value = false
  groups.value = []
  confirmation.value = undefined
  void load(true)
})
</script>

<style scoped>
.detection-preview {
  container-type: size;
}

.detection-art {
  width: min(100%, 133.333cqh);
  aspect-ratio: 4 / 3;
}
</style>
