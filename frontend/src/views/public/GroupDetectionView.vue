<template>
  <AppLayout>
    <section :aria-label="t('channelDetection.publicTitle')" class="mx-auto max-w-5xl space-y-4">
      <h1 class="page-title lg:hidden">{{ t('channelDetection.publicTitle') }}</h1>
      <p v-if="loading" role="status" class="card p-5 text-sm text-gray-600 dark:text-dark-300">{{ t('common.loading') }}</p>
      <div v-else-if="errorKey" class="card space-y-3 p-5">
        <p role="status">{{ t(errorKey) }}</p>
        <button v-if="errorKey === 'channelDetection.loadError'" type="button" class="btn btn-secondary" @click="load()">{{ t('channelDetection.retry') }}</button>
      </div>
      <p v-else-if="!groups.length" class="card p-5 text-sm text-gray-600 dark:text-dark-300">{{ t('channelDetection.empty') }}</p>
      <div v-else class="grid grid-cols-[repeat(auto-fill,minmax(min(100%,19rem),1fr))] gap-4">
        <article v-for="group in groups" :key="group.name" class="card detection-card flex min-w-0 flex-col gap-3 p-4">
          <header class="detection-card-header grid min-w-0 items-start gap-2">
            <div class="min-w-0 [overflow-wrap:anywhere]">
              <h2 class="text-base font-semibold leading-6 text-gray-950 dark:text-dark-50">{{ group.name }}</h2>
              <p v-if="group.model" class="text-xs leading-4 text-gray-600 dark:text-dark-300">{{ group.model }}</p>
            </div>
            <span
              class="badge max-w-full justify-self-start [overflow-wrap:anywhere]"
              :class="reviewTone[reviewResult(group.latest_review)]"
              aria-live="polite"
              aria-atomic="true"
            >
              <span class="sr-only">{{ group.name }} </span>
              {{ t('channelDetection.reviewResult.' + reviewResult(group.latest_review)) }}
            </span>
          </header>
          <figure v-if="group.visibleSample?.svg" class="detection-sample w-full overflow-hidden rounded-lg border border-gray-200 bg-[#fbfaf7] dark:border-dark-600">
            <img
              :src="imageSource(group.visibleSample.svg)"
              :alt="t(group.visibleSample.subject === 'crocodile' ? 'channelDetection.crocodileAlt' : 'channelDetection.pelicanAlt')"
              class="block h-auto w-full"
              loading="lazy"
              decoding="async"
            />
          </figure>
          <p v-else class="grid aspect-[16/10] w-full self-start place-items-center rounded-lg border border-gray-200 bg-gray-50 p-2 text-center text-sm text-gray-600 dark:border-dark-600 dark:bg-dark-900/40 dark:text-dark-300">
            {{ t(group.samplePlaceholder) }}
          </p>
          <footer
            v-if="group.checkedAt || (authStore.isAuthenticated && group.group_id !== undefined)"
            class="mt-auto flex flex-wrap items-center justify-between gap-x-2 gap-y-1"
          >
            <div class="flex min-w-0 flex-wrap items-center gap-2">
              <button
                v-if="authStore.isAuthenticated && group.group_id !== undefined"
                type="button"
                class="btn btn-secondary btn-sm gap-1 px-2"
                :aria-label="t('channelDetection.triggerForGroup', { action: t('channelDetection.trigger'), group: group.name })"
                :disabled="startingGroups.has(group.group_id)"
                @click="triggerPublic(group.group_id)"
              >
                <Icon name="play" size="sm" class="detection-trigger-icon" aria-hidden="true" />
                {{ t(startingGroups.has(group.group_id) ? 'channelDetection.triggering' : 'channelDetection.trigger') }}
              </button>
              <button
                v-if="authStore.isAdmin && group.group_id !== undefined && group.sample_id && group.visibleSample?.svg"
                type="button"
                class="btn btn-secondary btn-sm gap-1 px-2"
                :disabled="markingGroups.has(group.group_id)"
                @click="markObvious(group)"
              >
                {{ t(markingGroups.has(group.group_id) ? 'channelDetection.markingDowngrade' : 'channelDetection.markDowngrade') }}
              </button>
            </div>
            <time v-if="group.checkedAt" :datetime="group.checkedAt" class="shrink-0 text-right text-xs tabular-nums text-gray-600 dark:text-dark-300">{{ formatTime(group.checkedAt) }}</time>
          </footer>
        </article>
      </div>
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import { groupProviderRank } from '@/utils/keyGroupProviders'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { usePreferredReducedMotion } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { channelDetectionAPI, type DetectionReview, type PublicDetectionGroup } from '@/api/channelDetection'
import { bindSessionSignal, staleSessionSignal } from '@/api/sessionSignal'
import { useAppStore, useAuthStore } from '@/stores'
import { useChannelDetectionStore } from '@/stores/channelDetection'

const { t, locale } = useI18n()
const motion = usePreferredReducedMotion()
const detectionStore = useChannelDetectionStore()
const authStore = useAuthStore()
const appStore = useAppStore()
const startingGroups = reactive(new Set<number>())
const markingGroups = reactive(new Set<number>())
const results = ref<PublicDetectionGroup[]>([])
const groups = computed(() => results.value.map(group => {
  const current = group.latest_review?.status
  const hasUnsuccessfulGeneration = current === 'running' || current === 'detection_failed'
  return {
    ...group,
    visibleSample: hasUnsuccessfulGeneration ? undefined : group.sample,
    samplePlaceholder: hasUnsuccessfulGeneration
      ? `channelDetection.reviewResult.${current}`
      : 'channelDetection.noSample',
    checkedAt: group.latest_review?.checked_at || (group.sample?.svg ? group.sample.checked_at : undefined),
  }
}))
const loading = ref(true)
const errorKey = ref('')
const reviewTone = {
  normal: 'badge-success',
  suspected: 'badge-warning',
  obvious: 'badge-danger',
  running: 'badge-primary',
  pending: 'badge-primary',
  reviewing: 'badge-primary',
  review_failed: 'badge-warning',
  detection_failed: 'badge-warning',
  unreviewed: 'badge-gray',
}

function reviewResult(review: DetectionReview | undefined) {
  return review?.status === 'complete' ? review.final : review?.status ?? 'unreviewed'
}

let request: AbortController | undefined
let page: AbortController | undefined
let refreshTimer: number | undefined

async function load(replace = false) {
  if (!pageIsCurrent() || (request && !replace)) return
  request?.abort()
  window.clearTimeout(refreshTimer)
  const controller = new AbortController()
  request = controller
  try {
    const data = await channelDetectionAPI.results(controller.signal)
    if (controller.signal.aborted || !pageIsCurrent()) return
    // The API already orders by base multiplier. Stable sorting preserves ties.
    results.value = [...data].sort((a, b) => groupProviderRank(a) - groupProviderRank(b))
    errorKey.value = ''
    detectionStore.setPublicEnabled(true)
  } catch (error) {
    if (controller.signal.aborted || !pageIsCurrent()) return
    const status = (error as { status?: number } | null)?.status
    results.value = []
    errorKey.value = status === 404 ? 'channelDetection.publicOff' : 'channelDetection.loadError'
    if (status === 404) detectionStore.setPublicEnabled(false)
  } finally {
    if (request === controller) {
      request = undefined
      loading.value = false
      const active = results.value.some(({ latest_review: review }) =>
        review?.status === 'running' || review?.status === 'pending' || review?.status === 'reviewing',
      )
      refreshTimer = window.setTimeout(loadIfVisible, active ? 4_000 : 60_000)
    }
  }
}

async function triggerPublic(groupID: number) {
  const owner = page
  if (!owner || !pageIsCurrent() || !authStore.isAuthenticated || startingGroups.has(groupID)) return
  startingGroups.add(groupID)
  try {
    await channelDetectionAPI.triggerPublic(groupID, owner.signal)
    if (owner === page && pageIsCurrent()) void load(true)
  } catch (error) {
    if (owner !== page || !pageIsCurrent()) return
    const { status, reason } = (error as { status?: number; reason?: string } | null) ?? {}
    if (status === 404) {
      void load(true)
    } else if (status === 429 && reason === 'CHANNEL_DETECTION_PUBLIC_COOLDOWN') {
      appStore.showError(t('channelDetection.publicCooldown'))
    } else {
      appStore.showError(t(reason === 'CHANNEL_DETECTION_BUSY' ? 'channelDetection.busyRetry' : 'channelDetection.triggerError'))
    }
  } finally {
    if (owner === page) startingGroups.delete(groupID)
  }
}

async function markObvious(group: PublicDetectionGroup & { visibleSample?: { svg?: string } }) {
  const groupID = group.group_id
  if (!authStore.isAdmin || groupID === undefined || !group.sample_id || !group.model || markingGroups.has(groupID)) return
  if (!window.confirm(t('channelDetection.markDowngradeConfirm', { group: group.name }))) return
  const owner = page
  if (!owner || !pageIsCurrent()) return
  markingGroups.add(groupID)
  try {
    await channelDetectionAPI.markObvious(groupID, group.sample_id, group.model, owner.signal)
    if (owner === page && pageIsCurrent()) await load(true)
  } catch (error) {
    if (owner !== page || !pageIsCurrent()) return
    const { status } = (error as { status?: number } | null) ?? {}
    appStore.showError(t(status === 409 ? 'channelDetection.markDowngradeStale' : 'channelDetection.markDowngradeError'))
    if (status === 409) void load(true)
  } finally {
    if (owner === page) markingGroups.delete(groupID)
  }
}

function imageSource(svg: string) {
  if (motion.value === 'reduce') {
    // Keep the sanitized drawing isolated as an image, with both SMIL and CSS motion disabled.
    const doc = new DOMParser().parseFromString(svg, 'image/svg+xml')
    doc.querySelectorAll('animate, animateTransform, animateMotion, set').forEach(node => node.remove())
    const style = doc.createElementNS('http://www.w3.org/2000/svg', 'style')
    style.textContent = '* { animation: none !important; }'
    doc.documentElement.append(style)
    svg = new XMLSerializer().serializeToString(doc.documentElement)
  }
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
}

function formatTime(date: string) {
  return new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(date))
}

function loadIfVisible() {
  if (!document.hidden) void load()
}

function stopPage() {
  page?.abort()
  page = undefined
  startingGroups.clear()
  markingGroups.clear()
  request?.abort()
  request = undefined
  window.clearTimeout(refreshTimer)
}

function pageIsCurrent() {
  if (page && staleSessionSignal(page.signal)) {
    stopPage()
    results.value = []
    errorKey.value = 'channelDetection.sessionChanged'
    loading.value = false
  }
  return Boolean(page)
}

function startPage() {
  page = new AbortController()
  bindSessionSignal(page.signal)
  void load()
}

function handleStorageChange() {
  pageIsCurrent()
}

onMounted(() => {
  startPage()
  document.addEventListener('visibilitychange', loadIfVisible)
  window.addEventListener('storage', handleStorageChange)
})

onBeforeUnmount(() => {
  stopPage()
  document.removeEventListener('visibilitychange', loadIfVisible)
  window.removeEventListener('storage', handleStorageChange)
})

watch(() => authStore.sessionIdentity, () => {
  stopPage()
  results.value = []
  errorKey.value = ''
  loading.value = true
  startPage()
})
</script>

<style scoped>
.detection-card-header {
  grid-template-columns: minmax(0, 1fr) fit-content(55%);
}

@media (max-width: 22rem) {
  .detection-card-header {
    grid-template-columns: minmax(0, 1fr);
  }

  .detection-trigger-icon {
    display: none;
  }
}
</style>
