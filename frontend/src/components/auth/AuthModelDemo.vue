<template>
  <svg class="demo" :data-demo="type" viewBox="0 0 200 136" aria-hidden="true">
    <g v-if="type === 'text'">
      <rect width="200" height="136" fill="#fffef6" />
      <path d="M16 48H184M16 88H184" stroke="#e0e7d8" />
      <g v-for="(key, i) in ['group', 'quote', 'criteria']" :key="key"
        :transform="`translate(24 ${28 + 40 * i})`" :style="{ '--row': i }">
        <circle r="10" fill="#d9e8d4" />
        <path class="check" d="M-5 0L-1 4L6-4" fill="none" stroke="#34654f" stroke-width="2.5" stroke-linecap="round" />
        <text class="typing" x="20" y="6" font-size="16" font-weight="500" fill="#263d32">{{ t('auth.modelPreview.text.' + key) }}</text>
      </g>
    </g>

    <g v-else-if="type === 'image'">
      <!-- The mug stays in the same position as the backdrop changes. -->
      <rect width="200" height="136" fill="#db9471" />
      <path d="M-12 8L80-24V16L-12 50ZM90-14L168-39V-15L90 13ZM0 56L80 26V81L0 110ZM90 22L175-8V45L90 78Z" fill="#ffdca4" />
      <path d="M0 91H200V136H0Z" fill="#eeb586" />
      <g class="garden">
        <rect width="200" height="136" fill="#cedbb3" />
        <circle cx="153" cy="25" r="21" fill="#fff2be" />
        <path d="M0 45Q64 12 116 64Q160 34 200 49V110H0Z" fill="#90ac86" />
        <path d="M0 0Q52-2 61 32Q24 39 0 0M0 40Q40 40 45 74Q11 66 0 40M200 31Q149 45 159 80Q196 71 200 31M200 4Q163 4 161 34Q181 31 200 4" fill="#446c53" />
        <path d="M0 98Q75 80 200 98V136H0Z" fill="#c5ca8b" />
      </g>
      <ellipse cx="108" cy="109" rx="54" ry="8" fill="#5e372c" opacity=".26" />
      <path d="M123 58C162 48 154 96 121 89" stroke="#fff5dd" stroke-width="9" fill="none" />
      <path d="M62 46H129L123 97Q121 111 96 111T68 97Z" fill="#fff9e9" />
      <path d="M113 47H129L123 97Q120 111 96 111Q110 102 110 93Z" fill="#e7ceb1" />
      <ellipse cx="95.5" cy="46" rx="33.5" ry="8" fill="#ffe6c9" />
      <ellipse cx="95.5" cy="47" rx="28" ry="5" fill="#6c3824" />
      <path d="M83 68H90L96 84L102 68H109L100 91H92Z" fill="#b35432" />
    </g>

    <g v-else-if="type === 'audio'">
      <rect width="200" height="136" fill="#fff7eb" />
      <path d="M16 23H184M16 95H184" stroke="#d6b79b" stroke-dasharray="2 5" />
      <rect v-for="(height, i) in waveform" :key="i" class="bar"
        :x="16 + i * 5" :y="59 - height / 2" width="3.5" :height="height" rx="1.75"
        fill="#a2492b" :style="{ animationDelay: `-${(i * 0.23) % 1}s` }" />
      <path d="M16 108V124L29 116Z" fill="#a2492b" />
      <path d="M40 116H184" stroke="#ddae90" stroke-width="3" stroke-linecap="round" />
      <g class="playhead" fill="#1c4b43">
        <path d="M0 16V102" stroke="#1c4b43" stroke-width="2" />
        <circle cy="16" r="4" />
        <circle cy="116" r="5" />
      </g>
    </g>

    <g v-else>
      <g class="camera">
        <rect width="200" height="136" fill="#243c42" />
        <path d="M0 21L32 34V105H0ZM173 27L200 15V105H173Z" fill="#152d34" />
        <path d="M36 0H168V101H36Z" fill="#5e4941" />
        <path d="M36 98H168L200 136H0Z" fill="#426061" />
        <path d="M58 98H142L162 136H40Z" fill="#f6b76a" opacity=".24" />
        <path d="M61 34H139V92H61Z" fill="#ffcb77" stroke="#322e2d" stroke-width="6" />
        <circle cx="118" cy="62" r="11" fill="#fff2b7" />
        <path d="M100 34V95M62 78H138M118 34V54" stroke="#513628" stroke-width="3" />
        <path d="M54 22H146L156 40H44Z" fill="#c35638" />
        <path d="M65 22H77L73 40H58ZM94 22H106V40H94ZM123 22H135L142 40H127Z" fill="#f7d3a4" />
        <path d="M55 107H84M110 104H142M84 116H129" stroke="#ffcf84" stroke-width="2" />
      </g>
      <path class="rain" d="M30-50L-16 136M67-50L21 136M99-50L53 136M137-50L91 136M166-50L120 136M211-50L165 136"
        stroke="#f6ffff" stroke-opacity=".52" stroke-dasharray="9 27" />
      <path d="M12 29V12H29M171 12H188V29M12 101V118H29M171 118H188V101" stroke="white" stroke-width="2" fill="none" />
      <circle cx="174" cy="25" r="5" fill="#ff714f" />
    </g>
  </svg>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ type: 'text' | 'image' | 'audio' | 'video' }>()
const { t } = useI18n()
const waveform = [9, 16, 32, 22, 51, 58, 33, 27, 15, 23, 39, 48, 65, 52, 34, 25, 14,
  8, 22, 32, 54, 48, 36, 20, 16, 25, 44, 38, 51, 30, 23, 16, 10, 6]
</script>

<style scoped>
.demo {
  position: absolute;
  width: 84%;
  top: 31%;
  left: 8%;
  border-radius: 2cqw;
  overflow: hidden;
  box-shadow: 0 1px 5px #553b241c;
}
.playhead { transform: translateX(91px); }
.typing, .check, .bar { transform-box: fill-box; transform-origin: center; }
.camera { transform-origin: 100px 60px; }
@media (min-width: 960px) and (prefers-reduced-motion: no-preference) {
  /* Leave time for every row to clear before the first one starts again. */
  .typing { animation: type-in 4.8s steps(12) calc(.96s * var(--row) - 1.92s) infinite; }
  .check { animation: tick 4.8s ease calc(.96s * var(--row) - 1.92s) infinite; }
  .garden { animation: wipe 5s ease-in-out infinite; }
  .bar { animation: pulse .95s ease-in-out infinite alternate; }
  .playhead { animation: play 3.6s linear infinite; }
  .camera { animation: push 5s ease-in-out infinite; }
  .rain { animation: rain 1.2s linear infinite; }
  @keyframes type-in {
    0%, 40%, 100% { clip-path: inset(0 100% 0 0) fill-box; }
    57%, 98% { clip-path: inset(0) fill-box; }
  }
  @keyframes tick {
    0%, 56%, 100% { transform: scale(0); }
    60%, 98% { transform: scale(1); }
  }
  @keyframes wipe {
    0%, 18%, 100% { clip-path: inset(0 100% 0 0); }
    48%, 70% { clip-path: inset(0); }
  }
  @keyframes pulse { to { transform: scaleY(.36); } }
  @keyframes play {
    0% { transform: translateX(40px); }
    100% { transform: translateX(184px); }
  }
  @keyframes push {
    0%, 100% { transform: scale(1); }
    70%, 78% { transform: scale(1.85); }
  }
  @keyframes rain { to { transform: translate(-8.65px, 35px); } }
}
</style>
