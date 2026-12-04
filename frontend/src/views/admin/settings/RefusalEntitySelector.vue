<template>
  <div class="space-y-2" @keydown.esc.stop="dismissSearch">
    <label :for="inputId" class="input-label">{{ label }}</label>
    <ul v-if="modelValue.length" class="flex flex-wrap gap-2" :aria-label="label">
      <li
        v-for="id in modelValue"
        :key="id"
        class="inline-flex max-w-full items-center gap-1.5 rounded-md bg-gray-100 px-2.5 py-1.5 text-xs text-gray-700 dark:bg-dark-600 dark:text-gray-200"
      >
        <span v-if="labels[id]" class="min-w-0 break-all font-medium">{{ labels[id] }}</span>
        <span class="shrink-0 text-gray-500 dark:text-gray-400">#{{ id }}</span>
        <button
          type="button"
          class="rounded p-0.5 text-gray-500 hover:text-red-600 dark:text-gray-400 dark:hover:text-red-400"
          :aria-label="t('admin.settings.upstreamRefusal.removeSelection', { name: labels[id] || `#${id}` })"
          :disabled="disabled"
          @click="remove(id)"
        >
          <Icon name="x" size="xs" />
        </button>
      </li>
    </ul>
    <SearchInput
      :input-id="inputId"
      :model-value="query"
      :placeholder="placeholder"
      :disabled="disabled"
      @update:model-value="scheduleSearch"
      @keydown.enter.prevent
    />
    <div v-if="query.trim()" class="max-h-52 overflow-y-auto rounded-lg border border-gray-200 dark:border-dark-600">
      <p v-if="loading" role="status" class="px-3 py-2 text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</p>
      <p v-else-if="searchError" role="status" class="px-3 py-2 text-sm text-red-700 dark:text-red-400">
        {{ t('admin.settings.upstreamRefusal.searchFailed') }}
      </p>
      <p v-else-if="!results.length" role="status" class="px-3 py-2 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.upstreamRefusal.searchEmpty') }}
      </p>
      <ul v-else>
        <li v-for="item in results" :key="item.id">
          <button
            type="button"
            class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-sm hover:bg-gray-100 disabled:opacity-60 dark:hover:bg-dark-600"
            :disabled="disabled || modelValue.includes(item.id) || excludedIds?.includes(item.id)"
            @click="select(item)"
          >
            <span class="min-w-0 break-all">{{ item.label }}</span>
            <span class="shrink-0 text-xs text-gray-500 dark:text-gray-400">#{{ item.id }}</span>
          </button>
        </li>
      </ul>
    </div>
    <p v-if="!modelValue.length && emptyHint" class="text-xs text-gray-500 dark:text-gray-400">{{ emptyHint }}</p>
  </div>
</template>

<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import SearchInput from '@/components/common/SearchInput.vue'
import Icon from '@/components/icons/Icon.vue'
import { useKeyedDebouncedSearch } from '@/composables/useKeyedDebouncedSearch'

type Match = { id: number; label: string }

const props = defineProps<{
  inputId: string
  kind: 'account' | 'group' | 'user'
  label: string
  placeholder: string
  emptyHint?: string
  modelValue: number[]
  excludedIds?: number[]
  disabled?: boolean
}>()
const emit = defineEmits<{ 'update:modelValue': [ids: number[]] }>()
const { t } = useI18n()
const query = ref('')
const loading = ref(false)
const searchError = ref(false)
const results = ref<Match[]>([])
const labels = ref<Record<number, string>>({})
const pendingLabels = new Set<number>()

const search = useKeyedDebouncedSearch<Match[]>({
  async search(keyword, { signal }) {
    switch (props.kind) {
      case 'account': {
        const response = await adminAPI.accounts.list(1, 20, { search: keyword, lite: 'true' }, { signal })
        return response.items.map(({ id, name }) => ({ id, label: name }))
      }
      case 'group': {
        const response = await adminAPI.groups.list(1, 20, { search: keyword }, { signal })
        return response.items.map(({ id, name }) => ({ id, label: name }))
      }
      case 'user':
        return (await adminAPI.usage.searchUsers(keyword)).map(({ id, email }) => ({ id, label: email }))
    }
  },
  onSuccess(_key, matches) {
    results.value = matches
    loading.value = false
  },
  onError() {
    searchError.value = true
    loading.value = false
  },
})

function dismissSearch() {
  query.value = ''
  results.value = []
  loading.value = false
  searchError.value = false
  search.clearKey(props.inputId)
}

function scheduleSearch(value: string) {
  if (!value.trim()) {
    dismissSearch()
    return
  }
  query.value = value
  loading.value = true
  searchError.value = false
  search.trigger(props.inputId, value.trim())
}

function select(item: Match) {
  labels.value[item.id] = item.label
  emit('update:modelValue', [...props.modelValue, item.id])
  dismissSearch()
  document.getElementById(props.inputId)?.focus()
}

function remove(id: number) {
  emit('update:modelValue', props.modelValue.filter((selected) => selected !== id))
  void nextTick(() => document.getElementById(props.inputId)?.focus())
}

async function hydrate(id: number) {
  switch (props.kind) {
    case 'account': return (await adminAPI.accounts.getById(id)).name
    case 'group': return (await adminAPI.groups.getById(id)).name
    case 'user': return (await adminAPI.users.getById(id, true)).email
  }
}

watch(() => props.modelValue, (ids) => {
  for (const id of ids) {
    if (labels.value[id] !== undefined || pendingLabels.has(id)) continue
    pendingLabels.add(id)
    void hydrate(id).then((label) => {
      labels.value[id] = label
    }).catch(() => {
      labels.value[id] = ''
    }).finally(() => pendingLabels.delete(id))
  }
}, { immediate: true })
</script>
