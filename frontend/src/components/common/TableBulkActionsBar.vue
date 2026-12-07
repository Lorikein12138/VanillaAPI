<template>
  <div
    class="flex shrink-0 flex-wrap items-center justify-between gap-3 p-3"
    :class="embedded
      ? 'border-b border-gray-200 bg-white max-md:mb-3 max-md:bg-transparent dark:border-dark-700 dark:bg-dark-800 dark:max-md:bg-transparent'
      : 'mb-4 rounded-lg border border-gray-200 bg-gray-50 dark:border-dark-700 dark:bg-dark-900'"
  >
    <div class="flex flex-wrap items-center gap-2">
      <span class="text-sm font-medium text-gray-950 dark:text-dark-50">{{ selectionLabel }}</span>
      <slot name="selection" />
      <template v-if="clearText">
        <span aria-hidden="true" class="text-gray-300 dark:text-dark-600">•</span>
        <button
          type="button"
          :disabled="disabled"
          class="text-xs font-medium text-primary-600 hover:text-primary-700 disabled:cursor-not-allowed disabled:opacity-60 dark:text-primary-400 dark:hover:text-primary-300"
          @click="$emit('clear')"
        >
          {{ clearText }}
        </button>
      </template>
    </div>
    <div class="flex flex-wrap gap-2">
      <button
        v-if="deleteText"
        type="button"
        :disabled="disabled"
        class="btn btn-danger btn-sm"
        @click="$emit('delete')"
      >
        {{ deleteText }}
      </button>
      <slot />
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  selectionLabel: string
  clearText?: string
  deleteText?: string
  disabled?: boolean
  embedded?: boolean
}>()

defineEmits<{
  clear: []
  delete: []
}>()
</script>
