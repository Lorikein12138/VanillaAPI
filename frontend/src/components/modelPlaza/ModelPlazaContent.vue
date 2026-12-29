<template>
  <div class="space-y-5">
    <header
      v-if="!embedded || descriptionHtml || !isAuthenticated"
      class="grid min-w-0 items-start gap-5"
      :class="!embedded && descriptionHtml ? 'lg:grid-cols-[14rem_minmax(0,1fr)] xl:grid-cols-[16rem_minmax(0,1fr)]' : ''"
    >
      <div v-if="!embedded || !isAuthenticated" class="min-w-0 space-y-3">
        <!-- 后台内嵌形态 AppHeader 已有页面标题 -->
        <div v-if="!embedded">
          <h1 class="text-2xl font-serif font-normal tracking-tight text-gray-950 dark:text-white sm:text-3xl">{{ t('modelPlaza.title') }}</h1>
          <p class="mt-1.5 text-sm text-gray-500 dark:text-dark-400">{{ t('modelPlaza.description') }}</p>
        </div>
        <p v-if="!isAuthenticated" class="flex items-start gap-1.5 text-xs text-gray-400 dark:text-dark-500">
          <Icon name="infoCircle" size="xs" class="mt-0.5 h-3.5 w-3.5 shrink-0" />
          {{ t('modelPlaza.anonymousHint') }}
        </p>
      </div>
      <!-- 管理员配置的 Markdown 公告 -->
      <div
        v-if="descriptionHtml"
        class="plaza-description min-w-0 rounded-xl border border-gray-200 bg-white px-5 py-4 text-sm dark:border-dark-700 dark:bg-dark-800/60"
        v-html="descriptionHtml"
      ></div>
    </header>

    <!-- 加载/错误/空 -->
    <div v-if="loading" class="flex min-h-[240px] items-center justify-center">
      <div class="h-8 w-8 animate-spin rounded-full border-2 border-primary-600/25 border-t-primary-600 dark:border-primary-400/25 dark:border-t-primary-400"></div>
    </div>
    <div
      v-else-if="error"
      class="rounded-2xl border border-red-200 bg-red-50 px-5 py-8 text-center text-sm text-red-600 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
    >
      {{ t('modelPlaza.loadFailed') }}
    </div>
    <template v-else>
      <PlazaFilterBar
        :groups="groupOptions"
        :icons="response?.display_platform_icons"
        :rates="rates"
        :platform="selectedPlatform"
        :group-id="selectedGroupId"
        :rate="selectedRate"
        :search="searchQuery"
        @update:platform="selectPlatform"
        @update:group-id="selectGroup"
        @update:rate="selectedRate = $event"
        @update:search="updateSearch"
      >
      <template #model-types>
      <div role="group" :aria-label="t('modelPlaza.filters.modelType')" class="grid shrink-0 grid-cols-4 gap-1 rounded-xl border border-gray-200 bg-white p-1.5 dark:border-dark-700 dark:bg-dark-800 lg:grid-cols-2">
        <button
          v-for="type in GROUP_MODEL_TYPES"
          :key="type"
          type="button"
          :data-model-type="type"
          :aria-pressed="selectedType === type"
          class="min-w-0 rounded-lg px-1.5 py-2 text-sm font-semibold transition focus-visible:outline-primary-500"
          :class="selectedType === type ? 'bg-primary-600 text-white' : 'text-gray-600 hover:bg-gray-100 dark:text-dark-200 dark:hover:bg-dark-700'"
          @click="selectType(type)"
        >
          {{ t(`modelPlaza.types.${type}`) }}
        </button>
      </div>
      </template>

      <!-- 分组分节的模型清单(默认按生效倍率升序) -->
      <div v-if="filteredGroups.length > 0" class="space-y-5">
        <PlazaGroupSection
          v-for="g in filteredGroups"
          :key="g.id"
          :group="g"
        />
      </div>
      <div
        v-else
        class="rounded-2xl border border-dashed border-gray-300 px-5 py-12 text-center text-sm text-gray-500 dark:border-dark-600 dark:text-dark-400"
      >
        {{ searchActive ? t('modelPlaza.noSearchResult') : t('modelPlaza.empty') }}
      </div>
      </PlazaFilterBar>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import Icon from '@/components/icons/Icon.vue'
import PlazaFilterBar from './PlazaFilterBar.vue'
import PlazaGroupSection from './PlazaGroupSection.vue'
import type { ModelPlazaGroup, ModelPlazaResponse } from '@/api/modelPlaza'
import { GROUP_MODEL_TYPES, type GroupModelType } from '@/types'
import { comparePlazaGroups, plazaPlatformKey } from './plazaPlatform'
import { customDisplayPlatform } from '@/utils/groupDisplayPlatforms'
import { useAuthStore } from '@/stores/auth'

const props = defineProps<{
  initialSearch?: string
  response: ModelPlazaResponse | null
  loading: boolean
  error?: boolean
  /** 后台内嵌形态(AppLayout 内):隐藏页头。 */
  embedded?: boolean
}>()

const { t } = useI18n()
const authStore = useAuthStore()
const isAuthenticated = computed(() => authStore.isAuthenticated)

const selectedPlatform = ref<string>('all')
const selectedType = ref<GroupModelType>('text')
const selectedGroupId = ref<number | 'all'>('all')
const selectedRate = ref<number | 'all'>('all')
const searchQuery = ref(props.initialSearch ?? '')
const exactMatch = ref(Boolean(props.initialSearch))
watch(() => props.initialSearch, value => {
  searchQuery.value = value ?? ''
  exactMatch.value = Boolean(value)
})

watch([() => props.response, () => props.initialSearch], ([data, initialSearch]) => {
  if (!exactMatch.value || !initialSearch || !data) return
  const type = GROUP_MODEL_TYPES.find(type =>
    data.groups.some(group => (group.model_type ?? 'text') === type &&
      group.models.some(model => model.name.trim() === initialSearch))
  )
  if (type) {
    selectType(type)
    selectPlatform('all')
    selectedRate.value = 'all'
  }
}, { immediate: true })

function selectType(type: GroupModelType) {
  if (selectedType.value === type) return
  selectedType.value = type
  selectPlatform('all')
  selectedRate.value = 'all'
}

function selectPlatform(platform: string) {
  selectedPlatform.value = platform
  selectedGroupId.value = 'all'
}

function selectGroup(id: number | 'all') {
  const group = groupOptions.value.find(group => group.id === id)
  if (!group) return
  selectedPlatform.value = group.platform
  selectedGroupId.value = id
}

function updateSearch(value: string) {
  searchQuery.value = value
  exactMatch.value = false
}

const searchActive = computed(() => searchQuery.value.trim() !== '')

const descriptionHtml = computed(() => {
  const md = props.response?.description?.trim()
  if (!md) return ''
  return DOMPurify.sanitize(marked.parse(md) as string)
})

/** 生效倍率 = 用户专属倍率 ?? 分组默认倍率。 */
function effectiveRate(g: ModelPlazaGroup): number {
  return g.user_rate_multiplier ?? g.rate_multiplier
}

const typeGroups = computed(() =>
  (props.response?.groups ?? []).filter(group => (group.model_type ?? 'text') === selectedType.value)
)

const groupOptions = computed(() =>
  typeGroups.value.map((g) => ({
    id: g.id,
    name: g.name,
    platform: plazaPlatformKey(g),
    platformLabel: customDisplayPlatform(g.display_category)?.label,
    rate: effectiveRate(g)
  }))
)

watch(groupOptions, groups => {
  if (selectedPlatform.value !== 'all' && !groups.some(group => group.platform === selectedPlatform.value)) {
    selectPlatform('all')
  } else if (selectedGroupId.value !== 'all' && !groups.some(group =>
    group.id === selectedGroupId.value && group.platform === selectedPlatform.value
  )) {
    selectedGroupId.value = 'all'
  }
})

const catalogGroups = computed(() => typeGroups.value.filter(group =>
  (selectedPlatform.value === 'all' || plazaPlatformKey(group) === selectedPlatform.value) &&
  (selectedGroupId.value === 'all' || group.id === selectedGroupId.value)
))

const rates = computed(() => [...new Set(catalogGroups.value.map(effectiveRate))].sort((a, b) => a - b))

/** 数据刷新后选中的倍率可能不复存在,重置为全部。 */
watch(rates, (list) => {
  if (selectedRate.value !== 'all' && !list.includes(selectedRate.value)) {
    selectedRate.value = 'all'
  }
})

const filteredGroups = computed(() => {
  let groups = catalogGroups.value
  if (selectedRate.value !== 'all') {
    groups = groups.filter((g) => effectiveRate(g) === selectedRate.value)
  }
  // 模型名搜索:分组内只留命中的模型,整组无命中则隐藏该分组。
  const q = searchQuery.value.trim().toLowerCase()
  if (q) {
    groups = groups
      .map((g) => ({
        ...g,
        models: g.models.filter((m) => exactMatch.value
          ? m.name.trim() === searchQuery.value
          : m.name.toLowerCase().includes(q))
      }))
      .filter((g) => g.models.length > 0)
  }
  // 专属倍率会改变生效值,不能只依赖后端按默认倍率的排序。
  return [...groups].sort((a, b) => comparePlazaGroups(
    { rate: effectiveRate(a), name: a.name },
    { rate: effectiveRate(b), name: b.name }
  ))
})
</script>

<style scoped>
.plaza-description {
  line-height: 1.7;
  overflow-wrap: anywhere;
}

.plaza-description :deep(h1),
.plaza-description :deep(h2),
.plaza-description :deep(h3) {
  @apply mb-2 mt-3 font-semibold text-gray-900 first:mt-0 dark:text-white;
}

.plaza-description :deep(p) {
  @apply mb-2 text-gray-700 last:mb-0 dark:text-dark-200;
}

.plaza-description :deep(a) {
  @apply text-primary-600 underline underline-offset-4 hover:text-primary-700 dark:text-primary-300;
}

.plaza-description :deep(ul) {
  @apply mb-2 list-disc pl-5;
}

.plaza-description :deep(ol) {
  @apply mb-2 list-decimal pl-5;
}

.plaza-description :deep(li) {
  @apply mb-0.5 text-gray-700 dark:text-dark-200;
}

.plaza-description :deep(code) {
  @apply rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs dark:bg-dark-800;
}

.plaza-description :deep(blockquote) {
  @apply my-2 border-l-4 border-gray-300 pl-3 text-gray-600 dark:border-dark-600 dark:text-dark-300;
}
</style>
