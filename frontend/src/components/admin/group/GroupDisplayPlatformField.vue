<template>
  <div>
    <label :for="id" class="input-label">{{ t('admin.groups.form.displayCategory') }}</label>
    <div class="flex flex-wrap items-start gap-2">
      <div class="min-w-0 flex-1">
        <Select
          :id="id"
          :data-testid="id"
          :model-value="selected"
          :aria-label="t('admin.groups.form.displayCategory')"
          :aria-describedby="legacy ? id + '-hint ' + id + '-legacy' : id + '-hint'"
          :options="options"
          @update:model-value="selectPlatform"
        />
      </div>
      <button
        ref="addButton"
        type="button"
        class="btn btn-secondary whitespace-nowrap"
        :data-testid="id + '-add'"
        :aria-expanded="adding"
        @click="toggleAdd"
      >
        {{ t('admin.groups.form.displayCategoryAdd') }}
      </button>
    </div>
    <div v-if="adding" class="mt-2 flex flex-wrap items-start gap-2">
      <input
        ref="nameInput"
        v-model="draft"
        type="text"
        class="input min-w-[8rem] flex-1"
        :data-testid="id + '-name'"
        :placeholder="t('admin.groups.form.displayCategoryName')"
        :aria-label="t('admin.groups.form.displayCategoryName')"
        :aria-invalid="invalid"
        :aria-describedby="invalid ? id + '-error' : undefined"
        @input="invalid = false"
        @keydown.enter="handleEnter"
        @keydown.esc.stop="handleEscape"
      />
      <button
        type="button"
        class="btn btn-primary"
        :data-testid="id + '-confirm'"
        @click="confirm"
      >
        {{ t('common.confirm') }}
      </button>
      <p v-if="invalid" :id="id + '-error'" class="basis-full text-sm text-red-600 dark:text-red-400" role="alert">
        {{ t('admin.groups.form.displayCategoryInvalid') }}
      </p>
    </div>
    <p :id="id + '-hint'" class="input-hint">{{ t('admin.groups.form.displayCategoryHint') }}</p>
    <p v-if="legacy" :id="id + '-legacy'" class="input-hint">
      {{ t('admin.groups.form.displayCategoryLegacy') }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { GroupDisplayCategory } from '@/types'
import { customDisplayPlatform, normalizeDisplayPlatformName } from '@/utils/groupDisplayPlatforms'

const props = defineProps<{
  id: string
  modelValue?: GroupDisplayCategory
  savedValues: GroupDisplayCategory[]
}>()
const emit = defineEmits<{ 'update:modelValue': [value: GroupDisplayCategory] }>()

const { t } = useI18n()
const adding = ref(false)
const draft = ref('')
const invalid = ref(false)
const addButton = ref<HTMLButtonElement | null>(null)
const nameInput = ref<HTMLInputElement | null>(null)

const customOptions = computed(() => {
  const byName = new Map<string, { value: GroupDisplayCategory; label: string }>()
  // Prefer the current group's spelling when editing that group.
  for (const value of [props.modelValue, ...props.savedValues]) {
    if (!value) continue
    const custom = customDisplayPlatform(value)
    if (custom && !byName.has(custom.key)) byName.set(custom.key, { value, label: custom.label })
  }
  return byName
})

const options = computed(() => [
  { value: '' as const, label: t('admin.groups.form.displayCategoryAuto') },
  ...GROUP_PLATFORM_OPTIONS,
  ...[...customOptions.value.values()].sort((a, b) => a.label.localeCompare(b.label))
])
const legacy = computed(() => props.modelValue === 'domestic' || props.modelValue === 'other')
const selected = computed(() => options.value.find(option => option.value === props.modelValue)?.value ?? '')

function selectPlatform(value: unknown) {
  const option = options.value.find(option => option.value === value)
  if (option) emit('update:modelValue', option.value)
}

async function toggleAdd() {
  adding.value = !adding.value
  draft.value = ''
  invalid.value = false
  await nextTick()
  if (adding.value) nameInput.value?.focus()
  else addButton.value?.focus()
}

function handleEnter(event: KeyboardEvent) {
  if (event.isComposing) return
  event.preventDefault()
  confirm()
}

function handleEscape(event: KeyboardEvent) {
  if (!event.isComposing) void toggleAdd()
}

function confirm() {
  const value = normalizeDisplayPlatformName(draft.value)
  if (value === null) {
    invalid.value = true
    return
  }
  emit('update:modelValue', customOptions.value.get(value.toLowerCase())?.value ?? value)
  void toggleAdd()
}
</script>
