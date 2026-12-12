<template>
  <AppLayout>
    <div v-if="!enabled" class="card space-y-3 p-5">
      <p v-if="checkingSettings" role="status">{{ t('common.loading') }}</p>
      <template v-else>
        <p role="status">{{ label(adminSettings.gatewayAdaptiveSchedulingEnabled === false ? 'disabled' : 'settingsLoadFailed') }}</p>
        <button ref="settingsRefresh" type="button" class="btn btn-secondary" @click="checkSettings">{{ t('common.refresh') }}</button>
      </template>
    </div>
    <div v-else class="min-w-0 space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="w-full sm:max-w-xs">
          <label ref="groupSearchLabel" for="account-scores-group-search" class="sr-only">{{ t('admin.groups.searchGroups') }}</label>
          <SearchInput
            v-model="groupSearch"
            :placeholder="t('admin.groups.searchGroups')"
            :disabled="groupsLoading && !missingGroup"
            input-id="account-scores-group-search"
          />
        </div>
        <span v-if="!groupsLoading && !groupsError" class="text-sm tabular-nums text-gray-500 dark:text-gray-400">
          {{ t('admin.accountScores.matches', { count: filteredGroups.length }) }}
        </span>
      </div>
      <div class="card overflow-hidden">
        <div v-if="missingGroup || groupsError" class="space-y-2 px-4 py-3 text-sm text-red-600 dark:text-red-400">
          <p v-if="missingGroup" role="status">{{ label('missingGroup') }}</p>
          <p v-if="groupsError" role="status">{{ label('groupLoadFailed') }}</p>
          <button v-if="groupsError" type="button" class="btn btn-secondary" :disabled="groupsLoading" @click="loadGroups">
            {{ t('common.refresh') }}
          </button>
        </div>
        <p v-if="groupsLoading" class="p-4 text-sm text-gray-500 dark:text-gray-400" role="status">
          {{ t('common.loading') }}
        </p>
        <template v-if="filteredGroups.length">
          <div class="score-group-row hidden bg-gray-50 text-sm text-gray-600 dark:bg-dark-900 dark:text-gray-300 md:grid" aria-hidden="true">
            <span>{{ t('admin.groups.columns.name') }}</span>
            <span>{{ t('admin.groups.columns.platform') }}</span>
            <span class="text-right">{{ t('admin.groups.columns.rateMultiplier') }}</span>
          </div>
          <ul class="divide-y divide-gray-200 border-gray-200 dark:divide-dark-700 dark:border-dark-700 md:border-t">
            <li v-for="(group, index) in filteredGroups" :key="group.id">
              <h2
                v-if="index === 0 || groupProvider(group) !== groupProvider(filteredGroups[index - 1])"
                class="border-b border-gray-200 bg-gray-50 px-4 py-2 text-xs font-medium text-gray-600 dark:border-dark-700 dark:bg-dark-900 dark:text-gray-300"
              >
                {{ t(`keys.providers.${groupProvider(group)}`) }}
                <span class="ml-2 tabular-nums text-gray-500 dark:text-gray-400">{{ providerCounts.get(groupProvider(group)) }}</span>
              </h2>
              <div class="score-group-row grid">
                <div class="col-span-2 min-w-0 sm:col-span-3 md:col-span-1">
                  <p class="font-medium text-gray-950 [overflow-wrap:anywhere] dark:text-white">{{ group.name }}</p>
                  <p v-if="group.description" class="mt-1 text-sm text-gray-500 [overflow-wrap:anywhere] dark:text-gray-400">{{ group.description }}</p>
                </div>
                <div class="min-w-0 space-y-1 text-sm">
                  <p class="text-xs text-gray-500 dark:text-gray-400 md:sr-only">{{ t('admin.groups.columns.platform') }}</p>
                  <GroupBadge
                    v-if="group.platform"
                    :name="t('admin.groups.platforms.' + group.platform, platformLabel(group.platform))"
                    :platform="group.platform as GroupPlatform"
                    :show-rate="false"
                    :truncate="false"
                  />
                  <span v-else>—</span>
                </div>
                <div class="min-w-0 space-y-1 text-sm text-gray-700 dark:text-gray-300 md:text-right">
                  <p class="text-xs text-gray-500 dark:text-gray-400 md:sr-only">{{ t('admin.groups.columns.rateMultiplier') }}</p>
                  <p class="tabular-nums [overflow-wrap:anywhere]">{{ group.rate_multiplier == null ? '—' : group.rate_multiplier + '×' }}</p>
                </div>
                <button
                  type="button"
                  class="btn btn-secondary col-span-2 min-h-11 whitespace-normal sm:col-span-1 md:justify-self-end"
                  aria-haspopup="dialog"
                  :aria-label="t('admin.accountScores.viewGroupNamed', { name: group.name })"
                  @click="openGroup(group, $event)"
                >
                  {{ label('viewGroup') }}
                </button>
              </div>
            </li>
          </ul>
        </template>
        <EmptyState
          v-else-if="!groupsLoading && !groupsError"
          :title="label(groupOptions.length ? 'noMatchingGroups' : 'noGroups')"
          :action-text="groupOptions.length ? t('common.clear') : t('common.refresh')"
          :action-icon="false"
          @action="groupOptions.length ? groupSearch = '' : loadGroups()"
        />
      </div>
    </div>

    <BaseDialog :show="enabled && selectedGroup !== null" :title="selectedGroup?.name ?? ''" width="extra-wide" @close="closeGroup">
      <div class="account-scores-detail min-w-0 space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-200 pb-3 dark:border-dark-700">
          <div class="min-w-0 space-y-1 text-sm text-gray-500 dark:text-gray-400">
            <p v-if="snapshot">
              {{ t('admin.accountScores.latestSnapshot', { time: dateFormatter.format(new Date(snapshot.observed_at)) }) }}
            </p>
            <p v-if="snapshot?.overall_scope || snapshot?.overall_partial" class="text-xs">
              {{ snapshot.overall_scope ? label(snapshot.overall_scope) : '' }} {{ snapshot.overall_partial ? label('partial') : '' }}
            </p>
            <p v-if="scoresLoading" role="status">{{ t('common.loading') }}</p>
            <p v-if="scoresError" class="text-red-600 dark:text-red-400" role="status">{{ label('refreshFailed') }}</p>
          </div>
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-secondary min-h-11" :disabled="scoresLoading" @click="loadScores">
              <Icon name="refresh" size="md" class="mr-2" />{{ t('common.refresh') }}
            </button>
            <button type="button" class="btn btn-secondary min-h-11" @click="autoRefresh.setEnabled(!autoEnabled)">
              {{ label(autoEnabled ? 'pause' : 'resume') }}
            </button>
          </div>
        </div>
        <p class="text-sm text-gray-600 dark:text-gray-300">{{ label('summary') }}</p>
        <p v-if="snapshot && !snapshot.items.length" class="p-6 text-center text-sm text-gray-500 dark:text-gray-400">{{ label('noMembers') }}</p>
        <div v-if="snapshot?.items.length" class="divide-y divide-gray-200 dark:divide-dark-700">
          <div class="member-grid bg-gray-50 text-xs text-gray-600 dark:bg-dark-900 dark:text-gray-300">
            <span class="hidden md:block">{{ label('member') }}</span>
            <span class="col-span-2 flex items-center gap-1 md:col-span-1">
              {{ label('overallScore') }}
              <HelpTooltip :content="label('overallHint')" trigger="click" width-class="w-64" />
            </span>
            <span class="hidden md:block">{{ label('schedulability') }}</span>
          </div>
          <div v-for="row in snapshot.items" :key="row.id" :data-test="'row-' + row.id">
            <div class="member-grid text-sm">
              <button
                type="button"
                data-test="name"
                class="col-span-2 flex min-h-11 min-w-0 items-center gap-2 rounded-lg text-left hover:text-primary-600 focus-visible:text-primary-600 focus-visible:underline focus-visible:underline-offset-4 focus-visible:outline-none dark:focus-visible:text-primary-400 md:col-span-1"
                :aria-label="t('admin.accountScores.expand', { name: row.name })"
                :aria-expanded="expandedId === row.id"
                :aria-controls="expandedId === row.id ? 'evidence-' + row.id : undefined"
                @click="expandedId = expandedId === row.id ? null : row.id"
              >
                <Icon name="chevronDown" size="sm" class="shrink-0 transition-transform" :class="{ '-rotate-90': expandedId !== row.id }" />
                <span class="min-w-0 [overflow-wrap:anywhere]">
                  <span class="block font-medium">{{ row.name }}</span>
                  <span class="text-xs text-gray-500 dark:text-gray-400">#{{ row.id }} · {{ row.platform }} · {{ row.type }}</span>
                </span>
              </button>
              <div data-test="overall" class="flex min-w-0 items-center gap-3 tabular-nums">
                <span v-if="snapshot.overall_scope === 'unavailable'" class="text-xs text-gray-500 dark:text-gray-400">{{ label('unavailable') }}</span>
                <template v-else>
                  <strong class="w-10 shrink-0 text-center text-xl">{{ row.overall_score ?? '—' }}</strong>
                  <div class="text-xs leading-5 text-gray-500 dark:text-gray-400">
                    <span v-if="row.overall_since && row.overall_failures != null" class="block">
                      {{ t('admin.accountScores.outcomes', { success: row.overall_sample_count - row.overall_failures, failed: row.overall_failures, since: dateFormatter.format(new Date(row.overall_since)) }) }}
                    </span>
                    {{ t(row.overall_score === null && row.overall_sample_count > 0
                      ? 'admin.accountScores.overallInsufficient'
                      : 'admin.accountScores.overallSamples', { count: row.overall_sample_count }) }}
                  </div>
                </template>
              </div>
              <span data-test="status" :class="['badge justify-self-end text-xs md:justify-self-start', row.schedulable_now ? 'badge-success' : 'badge-warning']">
                {{ schedulingStatus(row) }}
              </span>
            </div>
            <AccountScoreEvidence
              v-if="expandedId === row.id"
              :id="'evidence-' + row.id"
              :member="row"
              :ready="snapshot.v2_ready"
              :formatter="dateFormatter"
            />
          </div>
        </div>
        <p v-if="snapshot && snapshot.total > memberTotal" class="mb-2 text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.accountScores.memberPageLimit', { accessible: memberTotal, total: snapshot.total }) }}
        </p>
        <Pagination
          v-if="memberTotal > 0"
          :page="memberPage"
          :page-size="memberPageSize"
          :total="memberTotal"
          :show-page-size-selector="false"
          @update:page="changeMemberPage"
        />
      </div>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api'
import type { AdaptiveAccountScoresPage, AdaptiveScoreMember, AdaptiveScoreOption } from '@/api/admin/groups'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import AccountScoreEvidence from './AccountScoreEvidence.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useAutoRefresh } from '@/composables/useAutoRefresh'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import type { GroupPlatform } from '@/types'
import { getGroupProvider, KEY_GROUP_PROVIDERS } from '@/utils/keyGroupProviders'
import { platformLabel } from '@/utils/platformColors'

const { t, locale } = useI18n()
const label = (key: string) => t(`admin.accountScores.${key}`)
const adminSettings = useAdminSettingsStore()
const settingsChecked = ref(false)
const checkingSettings = ref(true)
const enabled = computed(() => settingsChecked.value && adminSettings.gatewayAdaptiveSchedulingEnabled === true)
const groupOptions = shallowRef<AdaptiveScoreOption[]>([])
const selectedGroup = shallowRef<AdaptiveScoreOption | null>(null)
const settingsRefresh = ref<HTMLButtonElement | null>(null)
const groupSearchLabel = ref<HTMLLabelElement | null>(null)
let dialogSession = 0
const groupSearch = ref('')
const filteredGroups = computed(() => {
  const query = groupSearch.value.trim().toLowerCase()
  return query
    ? groupOptions.value.filter(({ name, description }) =>
        name.toLowerCase().includes(query) || description.toLowerCase().includes(query))
    : groupOptions.value
})
const providerCounts = computed(() => {
  const counts = new Map<string, number>()
  for (const group of filteredGroups.value) {
    const key = groupProvider(group)
    counts.set(key, (counts.get(key) ?? 0) + 1)
  }
  return counts
})
const groupsLoading = ref(false)
const groupsError = ref(false)
const missingGroup = ref(false)
let groupsRequest: AbortController | null = null

const snapshot = shallowRef<AdaptiveAccountScoresPage | null>(null)
const memberPage = ref(1)
const memberPageSize = 20
const memberTotal = ref(0)
const scoresLoading = ref(false)
const scoresError = ref(false)
let scoresRequest: AbortController | null = null

const expandedId = ref<number | null>(null)

const autoRefresh = useAutoRefresh({
  storageKey: 'admin-account-scores-refresh',
  intervals: [15],
  defaultInterval: 15,
  defaultEnabled: true,
  onRefresh: () => { void loadScores() },
  shouldPause: () => document.hidden || !enabled.value || selectedGroup.value === null || scoresLoading.value,
})
const autoEnabled = autoRefresh.enabled

function restartCountdown(seconds: number) {
  autoRefresh.intervalSeconds.value = seconds
  autoRefresh.resetCountdown()
}

function disableIfUnavailable(error: unknown) {
  if ((error as { reason?: string } | null)?.reason !== 'ADAPTIVE_ACCOUNT_SCORES_DISABLED') return false
  adminSettings.setGatewayAdaptiveSchedulingEnabled(false)
  return true
}

function groupProvider(group: AdaptiveScoreOption) {
  return getGroupProvider({ platform: group.platform ?? '', display_category: group.display_category })
}

async function loadGroups() {
  if (!enabled.value) return
  groupsRequest?.abort()
  const request = new AbortController()
  groupsRequest = request
  groupsLoading.value = true
  groupsError.value = false
  const isCurrent = () => groupsRequest === request && enabled.value
  try {
    const options: AdaptiveScoreOption[] = []
    let afterId = 0
    while (true) {
      const result = await adminAPI.groups.listAdaptiveScoreOptions(afterId, request.signal)
      if (!isCurrent()) return
      if (!Array.isArray(result?.items)) throw new Error('Invalid adaptive score options')
      let lastId = afterId
      for (const { id, name, description, platform, display_category, rate_multiplier } of result.items) {
        if (!Number.isSafeInteger(id) || id <= lastId || typeof name !== 'string' || typeof description !== 'string') {
          throw new Error('Invalid adaptive score option')
        }
        options.push({
          id, name, description,
          platform: typeof platform === 'string' ? platform : undefined,
          display_category: typeof display_category === 'string' ? display_category : undefined,
          rate_multiplier: Number.isFinite(rate_multiplier) ? rate_multiplier : undefined,
        })
        lastId = id
      }
      if (result.next_after_id === null) break
      if (lastId === afterId || result.next_after_id !== lastId) {
        throw new Error('Invalid adaptive score options cursor')
      }
      afterId = lastId
    }
    const providerRank = (group: AdaptiveScoreOption) => KEY_GROUP_PROVIDERS.indexOf(groupProvider(group))
    const rate = (group: AdaptiveScoreOption) => group.rate_multiplier ?? Number.POSITIVE_INFINITY
    groupOptions.value = options.sort((a, b) => providerRank(a) - providerRank(b) || rate(a) - rate(b) || a.id - b.id)
  } catch (error) {
    if (isCurrent() && !disableIfUnavailable(error)) groupsError.value = true
  } finally {
    if (groupsRequest === request) {
      groupsRequest = null
      groupsLoading.value = false
    }
  }
}

function openGroup(group: AdaptiveScoreOption, event: MouseEvent) {
  if (!enabled.value || selectedGroup.value?.id === group.id) return
  dialogSession++
  // Keep the opener available to BaseDialog on browsers that don't focus buttons on click.
  if (event.currentTarget instanceof HTMLButtonElement) event.currentTarget.focus()
  missingGroup.value = false
  clearScores()
  selectedGroup.value = group
  memberPage.value = 1
  memberTotal.value = 0
  if (autoEnabled.value) autoRefresh.start()
  void loadScores()
}

function closeGroup() {
  autoRefresh.stop()
  clearScores()
  selectedGroup.value = null
  memberPage.value = 1
  memberTotal.value = 0
}

async function restoreFocusAfterClose() {
  const session = dialogSession
  const closingFocus = document.activeElement
  const closingDialog = closingFocus?.closest('[role="dialog"]')
  if (closingFocus !== document.body && !closingDialog?.querySelector('.account-scores-detail')) return

  // Let BaseDialog restore its opener and finish patching the page before using the fallback.
  await nextTick()
  if (session !== dialogSession || selectedGroup.value) return
  if (document.activeElement !== document.body && document.activeElement !== closingFocus) return

  if (!enabled.value) settingsRefresh.value?.focus()
  else if (missingGroup.value) groupSearchLabel.value?.control?.focus()
}

function clearScores() {
  expandedId.value = null
  scoresRequest?.abort()
  scoresRequest = null
  scoresLoading.value = false
  scoresError.value = false
  snapshot.value = null
  restartCountdown(15)
}

function changeMemberPage(page: number) {
  if (page === memberPage.value || page < 1 || page > Math.ceil(memberTotal.value / memberPageSize)) return
  clearScores()
  memberPage.value = page
  void loadScores()
}

async function loadScores() {
  const groupId = selectedGroup.value?.id
  if (!enabled.value || typeof groupId !== 'number' || scoresRequest) return
  const request = new AbortController()
  scoresRequest = request
  scoresLoading.value = true
  let page = memberPage.value
  const isCurrent = () => scoresRequest === request && enabled.value && selectedGroup.value?.id === groupId
    && memberPage.value === page
  try {
    while (true) {
      const result = await adminAPI.groups.getAdaptiveAccountScores(groupId, page, memberPageSize, request.signal)
      if (!isCurrent()) return
      memberTotal.value = result.max_queryable_total
      const last = Math.max(1, Math.ceil(memberTotal.value / memberPageSize))
      if (page > last) {
        page = last
        memberPage.value = last
        snapshot.value = null
        expandedId.value = null
        if (memberTotal.value > 0) continue
      }
      if (!result.items.some(member => member.id === expandedId.value)) expandedId.value = null
      snapshot.value = result
      break
    }
    scoresError.value = false
    restartCountdown(15)
  } catch (error) {
    if (!isCurrent()) return
    if (disableIfUnavailable(error)) return
    const failure = error as { status?: number } | null
    if (failure?.status === 404) {
      closeGroup()
      missingGroup.value = true
      groupOptions.value = groupOptions.value.filter((option) => option.id !== groupId)
      void loadGroups()
      void restoreFocusAfterClose()
      return
    }
    scoresError.value = true
    restartCountdown(Math.min(60, autoRefresh.intervalSeconds.value * 2))
  } finally {
    if (scoresRequest === request) {
      scoresRequest = null
      scoresLoading.value = false
    }
  }
}

watch(enabled, (on) => {
  if (on) {
    void loadGroups()
    return
  }
  const hadOpenGroup = selectedGroup.value !== null
  closeGroup()
  groupsRequest?.abort()
  groupsRequest = null
  groupsLoading.value = false
  groupOptions.value = []
  groupsError.value = false
  missingGroup.value = false
  groupSearch.value = ''
  if (hadOpenGroup) void restoreFocusAfterClose()
}, { immediate: true, flush: 'sync' })

async function checkSettings() {
  checkingSettings.value = true
  try {
    await adminSettings.refreshGatewayAdaptiveScheduling()
  } finally {
    settingsChecked.value = true
    checkingSettings.value = false
  }
}

onMounted(checkSettings)
onBeforeUnmount(() => {
  scoresRequest?.abort()
  scoresRequest = null
  groupsRequest?.abort()
  groupsRequest = null
})

const dateFormatter = computed(() => new Intl.DateTimeFormat(locale.value, { dateStyle: 'short', timeStyle: 'medium' }))

function schedulingStatus(row: AdaptiveScoreMember) {
  const at = snapshot.value ? Date.parse(snapshot.value.observed_at) : Date.now()
  const activeUntil = (value: string | null) => value !== null && Date.parse(value) > at
  if (row.schedulable_now) return label('schedulable')
  if (row.status !== 'active') return row.status === 'error' ? t('admin.accounts.status.error') : t('admin.accounts.status.inactive')
  if (activeUntil(row.rate_limit_reset_at)) return t('admin.accounts.status.rateLimited')
  if (activeUntil(row.overload_until)) return t('admin.accounts.status.overloaded')
  if (activeUntil(row.temp_unschedulable_until)) return t('admin.accounts.status.tempUnschedulable')
  if (row.auto_pause_on_expired && row.expires_at && Date.parse(row.expires_at) <= at) return label('expired')
  return label('unschedulable')
}
</script>

<style scoped>
.member-grid {
  @apply grid items-center gap-x-3 gap-y-1 px-2 py-3 md:px-4;
  grid-template-columns: minmax(0, 1fr) auto;
}

@media (min-width: 768px) {
  .member-grid {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1.25fr) minmax(8rem, auto);
  }
}

.score-group-row {
  @apply grid-cols-2 items-center gap-x-4 gap-y-2 px-4 py-3 sm:grid-cols-3;
}

@media (min-width: 768px) {
  .score-group-row {
    grid-template-columns: minmax(0, 1fr) minmax(0, 9rem) minmax(0, 7rem) minmax(8rem, auto);
  }
}

:global(.modal-content:has(.account-scores-detail) .modal-title) {
  overflow-wrap: anywhere;
}
</style>
