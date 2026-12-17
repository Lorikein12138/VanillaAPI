<template>
  <div>
    <label :for="id" class="input-label">{{ t('admin.groups.form.displayCategory') }}</label>
    <div class="flex flex-wrap items-start gap-2">
      <div class="min-w-0 flex-1 basis-40">
        <Select
          :id="id"
          :data-testid="id"
          :model-value="selected"
          :disabled="disabled"
          :aria-label="t('admin.groups.form.displayCategory')"
          :aria-describedby="legacy ? id + '-hint ' + id + '-legacy' : id + '-hint'"
          :options="options"
          @update:model-value="selectPlatform"
        >
          <template #selected="{ option }">
            <span class="flex items-center gap-2">
              <PlatformIcon v-if="selected" :platform="selected" :custom-icon="iconFor(selected)" size="xs" />
              <span class="truncate">{{ option?.label }}</span>
            </span>
          </template>
          <template #option="{ option, selected: active }">
            <PlatformIcon
              v-if="option.value"
              :platform="String(option.value)"
              :custom-icon="iconFor(String(option.value))"
              size="xs"
            />
            <span class="min-w-0 flex-1 truncate">{{ option.label }}</span>
            <Icon v-if="active" name="check" size="sm" class="text-primary-500" :stroke-width="2" />
          </template>
        </Select>
      </div>
      <button
        ref="addButton"
        type="button"
        :disabled="disabled"
        class="btn btn-secondary whitespace-nowrap"
        :data-testid="id + '-add'"
        :aria-expanded="adding"
        @click="toggleAdd"
      >
        {{ adding ? t('common.cancel') : t('admin.groups.form.displayCategoryAdd') }}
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
      <p v-else class="input-hint basis-full">{{ t('admin.groups.form.displayIconAfterConfirm') }}</p>
    </div>
    <div v-else-if="custom" class="mt-3 space-y-2" role="group" :aria-labelledby="id + '-icon'">
      <div class="flex flex-wrap items-center gap-2">
        <span :id="id + '-icon'" class="text-sm font-medium text-gray-700 dark:text-dark-200">
          {{ t('admin.groups.form.displayIcon') }}
        </span>
        <span class="inline-flex items-center gap-1.5 text-xs text-gray-500 dark:text-gray-400">
          <PlatformIcon :platform="selected" :custom-icon="iconFor(selected)" size="xs" />
          {{ t('admin.groups.form.displayIconPreview') }}
        </span>
      </div>
      <ImageUpload
        :key="custom.key"
        :model-value="iconFor(selected)"
        :disabled="disabled"
        size="sm"
        accept="image/png,image/jpeg,image/webp"
        :max-size="64 * 1024"
        :validate-image="validateIcon"
        :upload-label="iconFor(selected) ? t('admin.groups.form.displayIconReplace') : t('common.upload')"
        :hint="t('admin.groups.form.displayIconHint')"
        @pending="pending = $event"
        @update:model-value="iconDraft = $event"
      />
      <p class="input-hint">{{ t('admin.groups.form.displayIconShared') }}</p>
    </div>
    <p :id="id + '-hint'" class="input-hint">{{ t('admin.groups.form.displayCategoryHint') }}</p>
    <p v-if="legacy" :id="id + '-legacy'" class="input-hint">
      {{ t('admin.groups.form.displayCategoryLegacy') }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import ImageUpload from '@/components/common/ImageUpload.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { GroupDisplayCategory } from '@/types'
import { customDisplayPlatform, normalizeDisplayPlatformName } from '@/utils/groupDisplayPlatforms'

const props = defineProps<{
  id: string
  modelValue?: GroupDisplayCategory
  savedValues: GroupDisplayCategory[]
  icons?: Record<string, string>
  disabled?: boolean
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
const custom = computed(() => customDisplayPlatform(selected.value))
const iconDraft = ref<string>()
const pending = ref(false)
watch(() => custom.value?.key, () => { iconDraft.value = undefined })

function iconFor(value: string) {
  const key = customDisplayPlatform(value)?.key
  if (!key) return ''
  if (key === custom.value?.key && iconDraft.value !== undefined) return iconDraft.value
  return props.icons?.[key] ?? ''
}

const iconChanges = computed(() => {
  if (!custom.value || iconDraft.value === undefined) return {}
  return { display_category: selected.value, display_platform_icon: iconDraft.value }
})
defineExpose({ iconChanges, busy: computed(() => pending.value || adding.value) })

async function validateIcon(dataUrl: string) {
  // Browsers may decode images whose bytes do not match the declared MIME type.
  const [type, payload] = dataUrl.split(',')
  const header = atob(payload.slice(0, 16))
  const validType =
    (type === 'data:image/png;base64' && header.startsWith('\x89PNG\r\n\x1a\n')) ||
    (type === 'data:image/jpeg;base64' && header.startsWith('\xff\xd8\xff')) ||
    (type === 'data:image/webp;base64' && header.startsWith('RIFF') && header.slice(8) === 'WEBP')
  if (!validType) return t('admin.groups.form.displayIconInvalid')
  const image = new Image()
  image.src = dataUrl
  await image.decode()
  if (image.naturalWidth !== image.naturalHeight || image.naturalWidth < 32 || image.naturalWidth > 256) {
    return t('admin.groups.form.displayIconInvalid')
  }
}

function selectPlatform(value: unknown) {
  const option = options.value.find(option => option.value === value)
  if (!option) return
  adding.value = false
  emit('update:modelValue', option.value)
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
