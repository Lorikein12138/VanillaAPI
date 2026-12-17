<template>
  <div class="flex items-start gap-4">
    <!-- Preview Box -->
    <div class="flex-shrink-0">
      <div
        class="flex items-center justify-center overflow-hidden rounded-xl border-2 border-dashed border-gray-300 bg-gray-50 dark:border-dark-600 dark:bg-dark-800"
        :class="[previewSizeClass, { 'border-solid': !!modelValue }]"
      >
        <!-- SVG mode: render inline -->
        <span
          v-if="mode === 'svg' && modelValue"
          class="text-gray-600 dark:text-gray-300 [&>svg]:h-full [&>svg]:w-full"
          :class="innerSizeClass"
          v-html="sanitizedValue"
        ></span>
        <!-- Image mode: show as img -->
        <img
          v-else-if="mode === 'image' && modelValue"
          :src="modelValue"
          alt=""
          class="h-full w-full object-contain"
        />
        <!-- Empty placeholder -->
        <svg
          v-else
          class="text-gray-400 dark:text-dark-500"
          :class="placeholderSizeClass"
          fill="none"
          viewBox="0 0 24 24"
          stroke="currentColor"
        >
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="1.5"
            d="M4 16l4.586-4.586a2 2 0 012.828 0L16 16m-2-2l1.586-1.586a2 2 0 012.828 0L20 14m-6-6h.01M6 20h12a2 2 0 002-2V6a2 2 0 00-2-2H6a2 2 0 00-2 2v12a2 2 0 002 2z"
          />
        </svg>
      </div>
    </div>

    <!-- Controls -->
    <div class="min-w-0 flex-1 space-y-2">
      <div class="flex flex-wrap items-center gap-2">
        <label class="btn btn-secondary btn-sm cursor-pointer focus-within:ring-2 focus-within:ring-primary-500" :class="{ 'opacity-50': disabled }">
          <input
            ref="fileInput"
            type="file"
            :accept="acceptTypes"
            :disabled="disabled"
            class="sr-only"
            @change="handleUpload"
          />
          <Icon name="upload" size="sm" class="mr-1.5" :stroke-width="2" />
          {{ resolvedUploadLabel }}
        </label>
        <button
          v-if="modelValue"
          type="button"
          :disabled="disabled"
          class="btn btn-secondary btn-sm text-red-600 hover:text-red-700 dark:text-red-400"
          @click="removeImage"
        >
          <Icon name="trash" size="sm" class="mr-1.5" :stroke-width="2" />
          {{ resolvedRemoveLabel }}
        </button>
      </div>
      <p v-if="hint" class="text-xs text-gray-500 dark:text-gray-400">{{ hint }}</p>
      <p v-if="error" role="alert" class="text-xs text-red-600 dark:text-red-400">{{ error }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeSvg } from '@/utils/sanitize'

const { t } = useI18n()

const props = withDefaults(defineProps<{
  modelValue: string
  mode?: 'image' | 'svg'
  size?: 'sm' | 'md'
  uploadLabel?: string
  removeLabel?: string
  hint?: string
  maxSize?: number // bytes
  accept?: string
  disabled?: boolean
  validateImage?: (dataUrl: string) => Promise<string | undefined>
}>(), {
  mode: 'image',
  size: 'md',
  uploadLabel: '',
  removeLabel: '',
  hint: '',
  maxSize: 300 * 1024,
})

const emit = defineEmits<{
  'update:modelValue': [value: string]
  pending: [value: boolean]
}>()

const error = ref('')
const fileInput = ref<HTMLInputElement | null>(null)
let reader: FileReader | null = null

function cancelRead() {
  reader?.abort()
  reader = null
  emit('pending', false)
}

onBeforeUnmount(cancelRead)

function removeImage(event: MouseEvent) {
  cancelRead()
  error.value = ''
  if (document.activeElement === event.currentTarget) fileInput.value?.focus()
  emit('update:modelValue', '')
}

const resolvedUploadLabel = computed(() => props.uploadLabel || t('common.upload'))
const resolvedRemoveLabel = computed(() => props.removeLabel || t('common.remove'))

const acceptTypes = computed(() => props.mode === 'svg' ? '.svg' : (props.accept || 'image/*'))

const sanitizedValue = computed(() =>
  props.mode === 'svg' ? sanitizeSvg(props.modelValue ?? '') : ''
)

const previewSizeClass = computed(() => props.size === 'sm' ? 'h-14 w-14' : 'h-20 w-20')
const innerSizeClass = computed(() => props.size === 'sm' ? 'h-7 w-7' : 'h-12 w-12')
const placeholderSizeClass = computed(() => props.size === 'sm' ? 'h-5 w-5' : 'h-8 w-8')

function handleUpload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  error.value = ''

  if (!file || props.disabled) return
  input.value = ''
  cancelRead()

  if (props.maxSize && file.size > props.maxSize) {
    error.value = t('common.fileTooLargeKb', {
      size: (file.size / 1024).toFixed(1),
      max: (props.maxSize / 1024).toFixed(0)
    })
    return
  }

  if (props.mode === 'image' && !file.type.startsWith('image/')) {
    error.value = t('common.selectImageFile')
    return
  }

  const current = new FileReader()
  reader = current
  emit('pending', true)
  current.onerror = () => {
    if (reader !== current) return
    error.value = t('common.fileReadFailed')
    emit('pending', false)
  }
  current.onload = async (e) => {
    if (reader !== current) return
    const result = e.target?.result as string
    try {
      if (props.mode === 'image' && props.validateImage) {
        const message = await props.validateImage(result)
        // FileReader.abort() cannot cancel image decoding already in progress.
        if (reader !== current) return
        if (message) {
          error.value = message
          return
        }
      }
      if (result) emit('update:modelValue', props.mode === 'svg' ? result.trim() : result)
    } catch {
      if (reader === current) error.value = t('common.fileReadFailed')
    } finally {
      if (reader === current) emit('pending', false)
    }
  }
  if (props.mode === 'svg') current.readAsText(file)
  else current.readAsDataURL(file)
}
</script>
