<template>
  <div class="galaxy">
    <div v-for="ring in rings" :key="ring.radius" class="track"
      :style="{ width: ring.radius * 2 + '%', '--radius': ring.radius + 'cqw', '--period': ring.period + 's' }">
      <span v-for="(platform, index) in ring.icons" :key="platform" class="planet"
        role="img" tabindex="0" :aria-label="names[platform]" :class="platform"
        :style="{ '--angle': ring.phase + index * 180 + 'deg' }">
        <PlatformIcon :platform="platform" size="lg" />
        <span class="model-name" aria-hidden="true">{{ names[platform] }}</span>
      </span>
    </div>
    <img :src="logo" alt="" class="sun" />
  </div>
</template>

<script setup lang="ts">
import PlatformIcon from '@/components/common/PlatformIcon.vue'

defineProps<{ logo: string }>()
const names = {
  anthropic: 'Claude', openai: 'ChatGPT', gemini: 'Gemini',
  deepseek: 'DeepSeek', kimi: 'Kimi', grok: 'Grok'
}
// Orbital period scales with radius to the power of 3/2.
const rings = [
  { radius: 22.5, period: 22, phase: 28, icons: ['anthropic', 'openai'] },
  { radius: 36, period: 45, phase: 137, icons: ['gemini', 'deepseek'] },
  { radius: 49.5, period: 72, phase: 72, icons: ['kimi', 'grok'] }
] as const
</script>

<style scoped>
.galaxy {
  position: relative;
  width: 100%;
  max-width: 560px;
  justify-self: center;
  aspect-ratio: 1.94;
  container-type: inline-size;
  display: grid;
  place-items: center;
  isolation: isolate;
}
.galaxy::before {
  content: '';
  position: absolute;
  inset: -20%;
  background: radial-gradient(ellipse, #df9a6324, transparent 59%),
    radial-gradient(circle, #cc723980 1px, transparent 1.5px) 0 0 / 47px 61px,
    radial-gradient(circle, #ce936577 .8px, transparent 1px) 17px 3px / 73px 43px;
  mask-image: radial-gradient(ellipse, black 15%, transparent 71%);
}
.track {
  pointer-events: none;
  position: absolute;
  aspect-ratio: 1.94;
  border-radius: 50%;
  box-shadow: inset 0 0 0 1px var(--rule);
}
.planet, .sun {
  display: grid;
  place-items: center;
  background: var(--paper);
  border-radius: 50%;
  box-shadow: 0 0 0 1px var(--rule), 0 3px 10px #4726040a;
}
.sun {
  position: relative;
  width: 11cqw;
  aspect-ratio: 1;
  object-fit: contain;
  box-shadow: 0 0 0 5px var(--paper), 0 0 0 6px var(--rule);
}
.planet {
  position: absolute;
  width: 6.45cqw;
  aspect-ratio: 1;
  left: 50%;
  top: 50%;
  pointer-events: auto;
  cursor: help;
  /* Project circular motion onto the tilted plane and keep each logo upright. */
  transform: translate(-50%, -50%) scaleY(calc(1 / 1.94))
    rotate(var(--angle)) translateX(var(--radius)) rotate(calc(-1 * var(--angle))) scaleY(1.94);
}
.planet :deep(svg) { width: 4.25cqw; height: 4.25cqw; }
.anthropic { color: #d97752; }
.gemini { color: #5785dc; }
.deepseek { color: #4575ee; }
.planet:is(:hover, :focus) { z-index: 3; }
.model-name {
  position: absolute;
  bottom: calc(100% + 6px);
  white-space: nowrap;
  color: var(--paper);
  background: var(--ink);
  font-size: 12px;
  font-weight: 500;
  line-height: 1.4;
  padding: 4px 9px;
  border-radius: 6px;
  opacity: 0;
  pointer-events: none;
  transition: opacity .14s ease .24s;
}
.planet:is(:hover, :focus) .model-name {
  opacity: 1;
  transition-delay: 0s;
}
@media (prefers-reduced-motion: no-preference) {
  .planet { animation: revolve var(--period) linear infinite; }
}
@keyframes revolve {
  to {
    transform: translate(-50%, -50%) scaleY(calc(1 / 1.94))
      rotate(calc(var(--angle) + 360deg)) translateX(var(--radius))
      rotate(calc(-1 * var(--angle) - 360deg)) scaleY(1.94);
  }
}
</style>
