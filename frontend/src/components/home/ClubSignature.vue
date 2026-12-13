<template>
  <svg viewBox="0 0 556 120" role="img" aria-label="VanillaClub">
    <defs>
      <mask :id="maskId">
        <path class="brush" pathLength="1" stroke="white" stroke-width="28" fill="none"
          d="M0 32L88 0 0 58 117 13 0 85 126 39 7 109 122 67 25 128 121 94" />
      </mask>
    </defs>
    <circle class="ring" cx="57" cy="60" r="53" fill="none" stroke="currentColor" stroke-width="1.6" pathLength="1" />
    <image :href="logo" x="3" y="6" width="108" height="108" :mask="'url(#' + maskId + ')'" />
    <g fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round">
      <g v-for="([line, shade], i) in letters" :key="i" :style="{ '--step': i }">
        <path :d="line" pathLength="1" stroke-width="3.3" />
        <path :d="shade" pathLength="1" stroke-width="7" class="shade" />
      </g>
    </g>
  </svg>
</template>

<script setup lang="ts">
import { useId } from 'vue'

defineProps<{ logo: string }>()
const maskId = useId()
// Each pair follows the pen stroke and its heavier downstroke.
const letters = [
  ['M137 56C115 46 170 5 170 39L165 93C185 69 193 30 216 18Q233 10 223 28', 'M168 31Q172 39 165 90'],
  ['M231 61C226 40 197 73 202 87S226 72 233 55C217 96 228 101 250 68', 'M216 58Q201 72 205 89M233 56Q220 86 228 90'],
  ['M248 71L257 54 245 90Q280 33 277 62C275 75 257 116 294 68', 'M257 55L246 89M276 58C278 66 263 87 273 90'],
  ['M294 68L301 54C278 104 300 96 318 67M308 36L310 32', 'M301 55Q282 99 300 89M308 36L310 32'],
  ['M316 70C364 14 344 -6 325 41S304 114 343 68', 'M335 23Q306 82 320 90'],
  ['M342 70C390 14 370 -6 351 41S330 114 369 68', 'M361 23Q332 82 346 90'],
  ['M393 61C388 40 359 73 364 87S388 72 395 55C379 96 390 101 412 68', 'M378 58Q363 72 367 89M395 56Q382 86 390 90'],
  ['M451 46C485 4 432 18 415 61C395 114 444 99 466 62', 'M445 24C419 35 395 98 427 95'],
  ['M461 69C503 9 484 0 467 42S444 113 483 68', 'M477 24Q446 86 462 90'],
  ['M482 69L490 54C463 116 496 87 511 54C496 94 505 101 525 68', 'M490 55Q470 98 488 89M511 55Q497 90 509 90'],
  ['M522 72C565 12 545 0 529 42S509 104 532 85C551 68 546 43 532 60C520 78 543 84 554 69', 'M539 24Q510 86 523 89']
]
</script>

<style scoped>
svg { display: block; width: 100%; overflow: visible; }
@media (prefers-reduced-motion: no-preference) {
  path, .ring {
    stroke-dasharray: 1 2;
    animation: draw .38s calc(2.2s + var(--step, 0) * .16s) ease-out backwards;
  }
  .ring { animation: draw .65s 1.3s backwards, vanish .3s 2.1s forwards; }
  .brush { animation: draw .8s 1.55s ease-in-out backwards; }
  .shade { animation-delay: calc(2.34s + var(--step) * .16s); }
}
@media (prefers-reduced-motion: reduce) {
  .ring { display: none; }
}
@keyframes draw {
  from { stroke-dashoffset: 1; opacity: 0; }
  3% { opacity: 1; }
  to { stroke-dashoffset: 0; }
}
@keyframes vanish { to { opacity: 0; } }
</style>
