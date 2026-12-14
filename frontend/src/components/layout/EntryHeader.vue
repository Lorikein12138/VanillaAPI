<template>
  <header ref="shell" class="entry-header" :class="{ scrolled, floating, condensed }">
    <nav v-if="$slots.left" class="left" :inert="condensed || undefined"><slot name="left" /></nav>
    <router-link to="/" class="brand" :aria-label="name" :inert="condensed || undefined">
      <svg v-if="name === 'VanillaAPI'" viewBox="0 0 193 32" aria-hidden="true" fill-rule="evenodd">
<path class="v-letter" d="M0 2H7.6L15.2 23.7 22.9 2H30.2L19 31H11.2Z"/>
<g class="others">
<path id="lower-a" d="M28 16Q29 8 38.5 8Q48 8 48 17V31H42V28.6Q39.7 31.6 34.7 31.6Q27 31.6 27 24.8Q27 18.4 36.4 17.7L41.7 17.2V16Q41.7 12.8 38 12.8Q34.5 12.8 34.1 16ZM41.7 21.2L37.5 21.7Q33.4 22 33.4 24.4Q33.4 27 36.6 27Q41.7 27 41.7 21.2Z"/>
<use href="#lower-a" x="77"/>
<path d="M51.5 8.6H57.7V11.6Q60 8 64.6 8Q72 8 72 16.7V31H65.7V18Q65.7 13.6 62.1 13.6Q57.9 13.6 57.9 18.9V31H51.5ZM75.5 8.6H82V31H75.5ZM75.5 1H82V6H75.5ZM85.5 1H92V31H85.5ZM95.5 1H102V31H95.5Z"/>
<path d="M160 2H173Q184 2 184 12Q184 22 173 22H167V31H160ZM167 7.7V16.3H173Q177.3 16.3 177.3 12Q177.3 7.7 173 7.7ZM186.5 2H193V31H186.5Z"/>
</g>
<path class="a-letter" d="M127 31L138.3 2H146L157.6 31H150L147.9 25H136L133.9 31ZM138 19.4H146L142 8.7Z"/>
</svg>
      <span v-else class="max-w-full truncate">{{ name }}</span>
    </router-link>
    <div class="right" :inert="condensed || undefined"><slot /></div>
  </header>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'

const props = defineProps<{ name: string; floating?: boolean; travel?: number }>()
const shell = ref<HTMLElement>()
const scrolled = ref(false)
const condensed = ref(false)
let anchor = 0

function reveal(event: KeyboardEvent) {
  if (event.key !== 'Tab') return
  condensed.value = false
  anchor = props.travel ?? 0
}
function updateBrand() {
  const y = window.scrollY
  if (y > 48 || y < 10) scrolled.value = y > 48
}
watch(() => props.travel, (y = 0) => {
  if (!props.floating) return
  // Measure travel from the last direction change, including small trackpad steps.
  if (condensed.value) {
    anchor = Math.max(y, anchor)
    if (y > 12 && anchor - y < 12) return
    condensed.value = false
  } else {
    anchor = Math.min(y, anchor)
    if (y < 48 || y - anchor < 24) return
    if (shell.value?.querySelector(':focus-visible')) return
    condensed.value = true
  }
  anchor = y
}, { immediate: true })
onMounted(() => {
  if (props.floating) window.addEventListener('keydown', reveal)
  else {
    updateBrand()
    window.addEventListener('scroll', updateBrand, { passive: true })
  }
})
onUnmounted(() => {
  window.removeEventListener('keydown', reveal)
  window.removeEventListener('scroll', updateBrand)
})
</script>

<style scoped>
.entry-header {
  position: sticky;
  top: 0;
  z-index: 10;
  display: grid;
  grid-template-columns: 1fr auto 1fr;
  align-items: center;
  height: 84px;
  padding-inline: max(7%, calc((100% - 1280px)/2));
  background: inherit;
}

.left, .right {
  display: flex;
  align-items: center;
  gap: clamp(14px, 2vw, 32px);
  font-weight: 500;
  white-space: nowrap;
}
.right { justify-self: end; }

.brand {
  grid-column: 2;
  font-size: 24px;
  font-weight: 700;
  display: grid;
  place-items: center;
  width: 174px;
  height: 40px;
}

.brand svg {
  display: block;
  width: 100%;
  overflow: visible;
  fill: currentColor;
}

.v-letter, .a-letter, .others {
  transition: transform .54s cubic-bezier(.42, 0, .15, 1);
}

.a-letter {
  transition-delay: .115s;
  transition-duration: .43s;
}

.others {
  transition: opacity .16s .21s, transform .38s .08s cubic-bezier(.42, 0, .18, 1), filter .2s .18s;
}

.scrolled .others {
  opacity: 0;
  filter: blur(2px);
  transform: translateX(17px);
  transition-delay: .06s, 0s, .07s;
}

.scrolled .v-letter {
  transform: translateX(71px);
}

.scrolled .a-letter {
  transform: translateX(-35px);
}

@media (max-width:760px) {
  .entry-header {
    height: 68px;
    padding-inline: 5%;
    font-size: 14px;
  }

  .brand {
    width: min(38vw, 140px);
    font-size: 18px;
  }

}

.floating {
  --glass: 255 255 253;
  --edge: 255 255 255;
  --inset: 10px;
  position: fixed;
  z-index: 40;
  inset: calc(env(safe-area-inset-top, 0px) + 18px) 0 auto;
  margin-inline: auto;
  display: flex;
  justify-content: center;
  overflow: clip;
  width: min(940px, 96vw);
  height: 64px;
  padding: 0;
  border-radius: 999px;
  color: #121211;
  border: 1px solid rgb(var(--edge) / .72);
  background: rgb(var(--glass) / .91);
  box-shadow: inset 0 1px 1px #fff9, inset 0 -2px 4px #fff4,
    inset 0 -1px 1px #31292524, 0 2px 4px #241f170e, 0 9px 28px #241f1714;
  transition: width .75s cubic-bezier(.2,.85,.28,1.025), height .62s cubic-bezier(.18,.9,.3,1.24),
    translate .42s cubic-bezier(.2,.85,.32,1), box-shadow .55s;
}
.floating:where(.dark *) {
  --glass: 24 24 24;
  --edge: 194 194 194;
  color: #faf9f5;
  border-color: #ffffff36;
  box-shadow: inset 0 1px 1px #fff3, inset 0 -2px 4px #fff1, 0 9px 28px #0003;
}
@supports (backdrop-filter: blur(1px)) or (-webkit-backdrop-filter: blur(1px)) {
  .floating {
    background: linear-gradient(168deg, #ffffff24, transparent 45%, #ffffff08),
      rgb(var(--glass) / .4);
    -webkit-backdrop-filter: blur(18px) saturate(145%);
    backdrop-filter: blur(18px) saturate(145%);
  }
  .floating:where(.dark *) { background-color: rgb(var(--glass) / .68); }
}
.floating .left, .floating .right, .floating .brand {
  flex-shrink: 0;
  transition: opacity .22s .32s, transform .38s .24s, filter .2s .32s;
}
.floating .brand { width: clamp(126px, 16vw, 166px); }
.floating .left, .floating .right {
  position: absolute;
  gap: 2px;
}
.floating .left { left: var(--inset); }
.floating .right { right: var(--inset); }

@media (max-width: 620px) {
  .floating {
    --inset: 6px;
    top: calc(env(safe-area-inset-top, 0px) + 10px);
    height: 54px;
  }
  .floating .brand { width: min(34vw, 134px); }
}

.floating.condensed {
  width: 44px;
  height: 44px;
  translate: 0 calc(-100% - 60px - env(safe-area-inset-top, 0px));
  pointer-events: none;
  box-shadow: inset 1px 2px 3px #fffc, inset -2px -3px 5px #382b4e25,
    inset 0 -2px 1px #ffffff8a, 0 6px 14px #241f1726;
  transition: width .65s cubic-bezier(.65,0,.19,1), height .48s .17s cubic-bezier(.5,0,.27,1.4),
    translate .42s .36s cubic-bezier(.55,0,.75,.45), box-shadow .45s;
}
.condensed :is(.left, .right, .brand) {
  opacity: 0;
  transform: scale(.5);
  filter: blur(6px);
  transition: opacity .16s, transform .31s, filter .2s;
}
@media (prefers-reduced-motion: reduce) {
  .brand *, .floating, .floating.condensed, .floating :is(.left, .right, .brand) { transition: none; }
}
</style>
