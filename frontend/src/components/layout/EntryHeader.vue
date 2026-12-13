<template>
  <header class="entry-header" :class="{ scrolled, floating }">
    <nav v-if="$slots.left" class="left"><slot name="left" /></nav>
    <router-link to="/" class="brand" :aria-label="name">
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
    <div class="right"><slot /></div>
  </header>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'

defineProps<{ name: string; floating?: boolean }>()
const scrolled = ref(false)
function update() {
  if (window.scrollY > 48 || window.scrollY < 10) scrolled.value = window.scrollY > 48
}
onMounted(() => {
  update()
  window.addEventListener('scroll', update, { passive: true })
})
onUnmounted(() => window.removeEventListener('scroll', update))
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
  position: fixed;
  inset: calc(env(safe-area-inset-top, 0px) + 18px) 0 auto;
  margin-inline: auto;
  width: min(940px, 94%);
  height: 64px;
  padding-inline: 10px;
  border-radius: 999px;
  border: 1px solid #ffffff85;
  background: color-mix(in srgb, var(--paper) 90%, transparent);
  box-shadow: inset 0 1px 1px #ffffff8a, inset 0 -1px 3px #ffffff33,
    0 8px 28px #241f171a, 0 1px 3px #241f1714;
  transition: width .48s cubic-bezier(.22,.74,.22,1), top .38s, height .38s;
}
.floating.scrolled {
  width: min(720px, 94%);
  top: calc(env(safe-area-inset-top, 0px) + 10px);
  height: 56px;
}
.floating .left, .floating .right { gap: 2px; }
.floating .brand { width: clamp(126px, 16vw, 166px); }
.floating:where(.dark *) {
  border-color: #ffffff30;
  box-shadow: inset 0 1px 1px #ffffff29, 0 7px 28px #0003;
}
@supports (backdrop-filter: blur(1px)) or (-webkit-backdrop-filter: blur(1px)) {
  .floating {
    background: linear-gradient(165deg, #ffffff24, transparent 45%, #ffffff0a),
      color-mix(in srgb, var(--paper) 65%, transparent);
    -webkit-backdrop-filter: blur(22px) saturate(155%);
    backdrop-filter: blur(22px) saturate(155%);
  }
}
@media (max-width: 620px) {
  .floating, .floating.scrolled {
    width: min(440px, calc(100% - 16px));
    top: calc(env(safe-area-inset-top, 0px) + 10px);
    height: 54px;
    padding-inline: 6px;
  }
  .floating .brand { width: min(34vw, 134px); }
}

@media (prefers-reduced-motion:reduce) {
  .brand *, .floating {
    transition: none;
  }

}
</style>
