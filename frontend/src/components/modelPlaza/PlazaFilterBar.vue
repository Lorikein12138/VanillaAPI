<template>
  <div class="grid min-w-0 gap-5 lg:grid-cols-[14rem_minmax(0,1fr)] xl:grid-cols-[16rem_minmax(0,1fr)]">
    <aside class="sticky top-20 z-20 flex min-w-0 flex-col gap-2 self-start bg-gray-50 dark:bg-dark-950 lg:max-h-[calc(100dvh-6rem)]">
      <slot name="model-types" />
      <button
        ref="catalogTrigger"
        type="button"
        class="flex w-full items-center justify-between gap-2 rounded-xl border border-gray-200 bg-white px-4 py-3 text-left text-sm font-semibold dark:border-dark-700 dark:bg-dark-800 lg:hidden"
        :aria-expanded="sidebarOpen"
        @click="sidebarOpen = !sidebarOpen"
      >
        <span class="min-w-0 break-words">{{ t('modelPlaza.filters.catalog') }} · {{ selectionLabel }}</span>
        <Icon name="chevronDown" size="sm" class="shrink-0" :class="{ 'rotate-180': sidebarOpen }" />
      </button>
      <nav
        :aria-label="t('modelPlaza.filters.catalog')"
        class="catalog-scroll min-h-0 max-h-[40dvh] space-y-1 overflow-y-auto overscroll-contain rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-700 dark:bg-dark-800/60 lg:max-h-none"
        :class="sidebarOpen ? 'block' : 'hidden lg:block'"
      >
        <button
          type="button"
          class="catalog-option"
          :aria-pressed="platform === 'all' && groupId === 'all'"
          @click="selectPlatform('all')"
        >
          {{ t('modelPlaza.filters.allGroups') }}
        </button>

        <div v-for="{ value, label, items } in platforms" :key="value" role="group" :aria-label="label">
          <div class="flex rounded-md" :class="{ 'catalog-platform-active': platform === value }">
            <button
              type="button"
              class="catalog-option"
              :aria-pressed="platform === value && groupId === 'all'"
              @click="selectPlatform(value)"
            >
              <PlatformIcon :platform="value" :custom-label="label" :custom-icon="icons?.[value]" size="xs" />
              <span class="min-w-0 flex-1 break-words">{{ label }}</span>
            </button>
            <button
              type="button"
              class="catalog-option catalog-platform-toggle"
              :aria-label="t('modelPlaza.filters.platformGroups', { platform: label })"
              :aria-expanded="expandedPlatforms.has(value)"
              :aria-controls="platformGroupsId(value)"
              @click="togglePlatform(value)"
            >
              <Icon
                name="chevronDown"
                size="xs"
                aria-hidden="true"
                class="shrink-0 transition-transform motion-reduce:transition-none"
                :class="{ 'rotate-180': expandedPlatforms.has(value) }"
              />
            </button>
          </div>
          <div
            :id="platformGroupsId(value)"
            v-show="expandedPlatforms.has(value)"
            class="my-1 ml-3 border-l border-gray-200 pl-2 dark:border-dark-700"
          >
            <button
              v-for="g in items"
              :key="g.id"
              type="button"
              class="catalog-option"
              :aria-pressed="groupId === g.id"
              @click="selectGroup(g.id)"
            >
              <span class="min-w-0 flex-1 break-words">{{ g.name }}</span>
              <span class="shrink-0 font-mono text-xs opacity-75">{{ g.rate }}×</span>
            </button>
          </div>
        </div>
      </nav>
    </aside>

    <div class="min-w-0 space-y-4">
      <div class="flex min-w-0 flex-col gap-3 rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-700 dark:bg-dark-800/60">
        <div class="relative w-full">
          <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
          <input
            :value="search"
            :aria-label="t('modelPlaza.filters.modelLabel')"
            type="text"
            :placeholder="t('modelPlaza.filters.searchPlaceholder')"
            class="input rounded-lg py-1.5 pl-9 pr-9"
            @input="$emit('update:search', ($event.target as HTMLInputElement).value)"
          />
          <button
            v-if="search"
            type="button"
            class="absolute right-2.5 top-1/2 -translate-y-1/2 text-gray-500 hover:text-primary-600 dark:text-dark-300"
            :aria-label="t('common.clear')"
            @click="$emit('update:search', '')"
          >
            <Icon name="x" size="xs" />
          </button>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <span class="mr-1 text-xs font-semibold text-gray-500 dark:text-dark-400">{{ t('modelPlaza.filters.rateLabel') }}</span>
          <button
            v-for="option in rateOptions"
            :key="option"
            type="button"
            class="rate-option"
            :aria-pressed="rate === option"
            @click="$emit('update:rate', option)"
          >
            {{ option === 'all' ? t('modelPlaza.filters.all') : `${option}×` }}
          </button>
        </div>
      </div>
      <slot />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'

type GroupOption = { id: number; name: string; platform: string; platformLabel?: string; rate: number }
const expandedPlatformsStorageKey = 'model-plaza-expanded-platforms'

const props = defineProps<{
  groups: GroupOption[]
  icons?: Record<string, string>
  rates: number[]
  platform: string
  groupId: number | 'all'
  rate: number | 'all'
  search: string
}>()
const emit = defineEmits<{
  'update:platform': [value: string]
  'update:groupId': [value: number | 'all']
  'update:rate': [value: number | 'all']
  'update:search': [value: string]
}>()

const { t } = useI18n()
const sidebarOpen = ref(false)
const expandedPlatforms = ref(readExpandedPlatforms())
const catalogId = useId()
const catalogTrigger = ref<HTMLButtonElement | null>(null)
const selectionLabel = computed(() => {
  const selected = props.groups.find(group => group.id === props.groupId)
  if (selected) return selected.name
  const platform = platforms.value.find(option => option.value === props.platform)
  return platform?.label ?? t('modelPlaza.filters.allGroups')
})
const rateOptions = computed(() => ['all' as const, ...props.rates])
const platforms = computed(() => {
  const byPlatform = new Map<string, GroupOption[]>()
  const customOptions = new Map<string, { value: string; label: string }>()
  for (const group of props.groups) {
    if (group.platformLabel && !customOptions.has(group.platform)) {
      customOptions.set(group.platform, { value: group.platform, label: group.platformLabel })
    }
    const list = byPlatform.get(group.platform)
    if (list) list.push(group)
    else byPlatform.set(group.platform, [group])
  }
  const custom = [...customOptions.values()].sort((a, b) => a.label.localeCompare(b.label))
  return [...GROUP_PLATFORM_OPTIONS, ...custom].flatMap(option => {
    const items = byPlatform.get(option.value)
    if (!items) return []
    return [{ ...option, items: items.sort((a, b) => a.rate - b.rate || a.name.localeCompare(b.name)) }]
  })
})

function platformGroupsId(platform: string) {
  return `${catalogId}-${encodeURIComponent(platform)}`
}

function readExpandedPlatforms(): Set<string> {
  try {
    const stored: unknown = JSON.parse(window.localStorage.getItem(expandedPlatformsStorageKey) ?? '[]')
    if (Array.isArray(stored)) {
      return new Set(stored.filter((key): key is string => typeof key === 'string'))
    }
  } catch {
    // Use the default when browser storage is unavailable or unreadable.
  }
  return new Set()
}

function togglePlatform(platform: string) {
  const expanded = expandedPlatforms.value
  if (expanded.has(platform)) {
    expanded.delete(platform)
  } else {
    expanded.add(platform)
  }
  try {
    window.localStorage.setItem(expandedPlatformsStorageKey, JSON.stringify([...expanded]))
  } catch {
    // Expand and collapse still work for this visit when storage is blocked.
  }
}

function selectPlatform(platform: string) {
  emit('update:platform', platform)
  closeCatalog()
}

function selectGroup(groupId: number) {
  emit('update:groupId', groupId)
  closeCatalog()
}

function closeCatalog() {
  if (!sidebarOpen.value) return
  sidebarOpen.value = false
  const trigger = catalogTrigger.value
  if (trigger?.getClientRects().length) {
    void nextTick(() => trigger.focus())
  }
}
</script>

<style scoped>
.catalog-scroll {
  scrollbar-width: thin;
  scrollbar-color: theme('colors.gray.500') transparent;
}
.dark .catalog-scroll {
  scrollbar-color: theme('colors.dark.400') transparent;
}

.catalog-option {
  @apply flex w-full min-w-0 items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm text-gray-700 hover:bg-gray-100 focus-visible:outline-primary-500 dark:text-dark-200 dark:hover:bg-dark-700;
}
.catalog-platform-toggle {
  @apply w-8 shrink-0 justify-center px-0;
}

.catalog-option[aria-pressed="true"],
.catalog-platform-active {
  @apply bg-primary-50 font-semibold text-primary-800 dark:bg-primary-900/35 dark:text-primary-300;
}
.rate-option {
  @apply rounded-md border border-gray-200 px-2.5 py-1 font-mono text-xs text-gray-700 hover:bg-gray-100 focus-visible:outline-primary-500 dark:border-dark-600 dark:text-dark-200 dark:hover:bg-dark-700;
}
.rate-option[aria-pressed="true"] {
  @apply border-primary-200 bg-primary-50 font-semibold text-primary-800 dark:border-primary-700 dark:bg-primary-900/35 dark:text-primary-300;
}
</style>
