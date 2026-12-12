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
          <figure v-if="group.sample?.svg">
            <img
              :src="imageSource(group.sample.svg)"
              :alt="t('channelDetection.pelicanAlt')"
              class="aspect-[4/3] w-full rounded-lg border border-gray-200 bg-[#fbfaf7] object-contain dark:border-dark-600"
              loading="lazy"
              decoding="async"
            />
            <figcaption class="mt-1 flex flex-wrap justify-between gap-x-2 text-xs text-gray-500 dark:text-dark-400" :class="{ 'sr-only': !group.historical }">
              <span class="sr-only">{{ t('channelDetection.pelican') }}</span>
              <template v-if="group.historical">
                <span>{{ t('channelDetection.previousSample') }}</span>
                <time :datetime="group.sample.checked_at" class="tabular-nums">{{ formatTime(group.sample.checked_at) }}</time>
              </template>
            </figcaption>
          </figure>
          <p v-else class="grid aspect-[4/3] w-full self-start place-items-center rounded-lg border border-gray-200 bg-gray-50 p-2 text-center text-sm text-gray-600 dark:border-dark-600 dark:bg-dark-900/40 dark:text-dark-300">
            {{ t('channelDetection.noSample') }}
          </p>
          <footer v-if="group.checkedAt" class="mt-auto flex w-full flex-wrap justify-between gap-x-2 self-end text-xs text-gray-600 dark:text-dark-300">
            <span v-if="group.latest_review?.status === 'complete'">{{ t('channelDetection.reviewSource.' + group.latest_review.source) }}</span>
            <span v-else-if="group.sample?.svg">{{ t('channelDetection.pelican') }}</span>
            <time :datetime="group.checkedAt" class="ml-auto tabular-nums">{{ formatTime(group.checkedAt) }}</time>
          </footer>
        </article>
      </div>
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import { getGroupProvider, KEY_GROUP_PROVIDERS } from '@/utils/keyGroupProviders'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import { channelDetectionAPI, type DetectionReview, type PublicDetectionGroup } from '@/api/channelDetection'
import { bindSessionSignal, staleSessionSignal } from '@/api/sessionSignal'
import { useAuthStore } from '@/stores'
import { useChannelDetectionStore } from '@/stores/channelDetection'

const { t, locale } = useI18n()
const detectionStore = useChannelDetectionStore()
const authStore = useAuthStore()
const results = ref<PublicDetectionGroup[]>([])
const groups = computed(() => results.value.map(group => ({
  ...group,
  checkedAt: group.latest_review?.checked_at || (group.sample?.svg ? group.sample.checked_at : undefined),
  historical: Boolean(group.sample?.svg && group.latest_review?.checked_at &&
    new Date(group.sample.checked_at).getTime() !== new Date(group.latest_review.checked_at).getTime()),
})))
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

async function load() {
  if (request || !pageIsCurrent()) return
  window.clearTimeout(refreshTimer)
  const controller = new AbortController()
  request = controller
  try {
    const data = await channelDetectionAPI.results(controller.signal)
    if (controller.signal.aborted || !pageIsCurrent()) return
    // The API already orders by base multiplier. Stable sorting preserves ties.
    const rank = (group: PublicDetectionGroup) => KEY_GROUP_PROVIDERS.indexOf(
      getGroupProvider({ platform: group.platform ?? '', display_category: group.display_category }),
    )
    results.value = [...data].sort((a, b) => rank(a) - rank(b))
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

function imageSource(svg: string) {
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
@supports (grid-template-rows: subgrid) {
  @media (min-width: 42rem) {
    .detection-card {
      display: grid;
      grid-row: span 3;
      grid-template-rows: subgrid;
    }
  }
}

.detection-card-header {
  grid-template-columns: minmax(0, 1fr) fit-content(55%);
}

@media (max-width: 22rem) {
  .detection-card-header {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
