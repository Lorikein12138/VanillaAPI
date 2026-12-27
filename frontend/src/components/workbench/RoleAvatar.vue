<template>
  <img v-if="url" :src="url" alt="" class="wb-avatar" />
  <span v-else class="wb-avatar">{{ Array.from(name)[0] ?? '+' }}</span>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { fileTypes } from './creation'
import { useWorkbench } from './useWorkbench'

const props = defineProps<{ name: string; avatar?: string }>()
const s = useWorkbench()
const url = ref('')
watch(() => props.avatar && !s.collection.retiredFiles.has(props.avatar) ? props.avatar : undefined, async (id, _, cleanup) => {
  url.value = ''
  if (!id || !/^[a-zA-Z0-9_-]{1,128}$/.test(id)) return
  let current = true
  cleanup(() => {
    current = false
    if (url.value) URL.revokeObjectURL(url.value)
  })
  try {
    const data = await s.api.content(id)
    if (current && data.size <= 2 * 1024 * 1024 && fileTypes.image.includes(data.type)) {
      url.value = URL.createObjectURL(data)
    }
  } catch {
    // Expired private files fall back to the initial.
  }
}, { immediate: true })
</script>
