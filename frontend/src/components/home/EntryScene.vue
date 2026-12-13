<template>
  <div class="entry-scene">
    <video ref="film" :poster="poster" muted loop playsinline preload="none" aria-hidden="true"
      @playing="fallback = false" @error="fallback = true" />
    <img v-if="fallback" :src="poster" alt="" class="fallback" />
    <slot />
  </div>
</template>

<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref } from 'vue'
import poster from '@/assets/sky-cover.webp'
import movie from '@/assets/sky-loop.mp4'

const fallback = ref(false)
const film = ref<HTMLVideoElement>()
let observer: IntersectionObserver | undefined
let motion: MediaQueryList | undefined
let visible = false
function sync() {
  const video = film.value
  if (!video) return
  if (motion?.matches || document.hidden || !visible) {
    if (!video.paused) video.pause()
    return
  }
  if (!video.src) video.src = movie
  video.muted = true
  void video.play().catch(() => {
    if (visible && !motion?.matches && !document.hidden && video.paused) fallback.value = true
  })
}

onMounted(() => {
  motion = window.matchMedia('(prefers-reduced-motion: reduce), (prefers-reduced-data: reduce)')
  motion.addEventListener?.('change', sync)
  document.addEventListener('visibilitychange', sync)
  if ('IntersectionObserver' in window && film.value) {
    observer = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting
      sync()
    })
    observer.observe(film.value)
  } else {
    fallback.value = true
  }
})

onBeforeUnmount(() => {
  observer?.disconnect()
  motion?.removeEventListener?.('change', sync)
  document.removeEventListener('visibilitychange', sync)
})
</script>

<style scoped>
.entry-scene {
  position: relative;
  overflow: hidden;
  aspect-ratio: 2.25;
  background: #c5c5b4;
  container-type: inline-size;
  border-radius: 5px;
}
video, .fallback {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  pointer-events: none;
}
@media (prefers-reduced-motion: no-preference) {
  .fallback { animation: drift 9s ease-in-out infinite alternate; }
}
@keyframes drift {
  from { transform: scale(1.12) translate(-4%, 1%); }
  to { transform: scale(1.12) translate(4%, -1%); }
}
@media (max-width: 760px) {
  video, .fallback { object-position: 65% center; }
}
</style>
