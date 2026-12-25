<template>
  <img
    v-if="cover"
    :src="cover"
    :alt="alt"
    class="absolute inset-0 h-full w-full object-contain"
    decoding="async"
  />
  <span v-else-if="unavailable" class="absolute inset-0 grid place-items-center p-2 text-center text-sm text-gray-600 dark:text-dark-300">
    {{ t('channelDetection.coverUnavailable') }}
  </span>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ svg: string; alt: string }>()
const { t } = useI18n()
const cover = ref('')
const unavailable = ref(false)

watch(() => props.svg, async (svg, _previous, onCleanup) => {
  cover.value = ''
  unavailable.value = false
  let cancelled = false
  const image = new Image()
  const source = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  onCleanup(() => {
    cancelled = true
    image.removeAttribute('src')
  })
  try {
    // Decode in a detached image and snapshot immediately; never display the live SVG on a card.
    image.src = source
    await image.decode()
    if (cancelled) return
    const canvas = document.createElement('canvas')
    // Bound the pixel cost even if a model supplies very large intrinsic dimensions.
    const maxSide = 960
    const scale = Math.min(maxSide / Math.max(image.naturalWidth, image.naturalHeight), 1)
    canvas.width = Math.max(1, Math.round(image.naturalWidth * scale))
    canvas.height = Math.max(1, Math.round(image.naturalHeight * scale))
    const context = canvas.getContext('2d')
    if (context && image.naturalWidth && image.naturalHeight) {
      context.drawImage(image, 0, 0, canvas.width, canvas.height)
      cover.value = canvas.toDataURL('image/png')
    }
    unavailable.value = !cover.value
  } catch {
    if (!cancelled) unavailable.value = true
  } finally {
    image.removeAttribute('src')
  }
}, { immediate: true })
</script>
