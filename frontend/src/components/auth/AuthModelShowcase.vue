<template>
  <aside class="showcase">
    <div class="scene">
      <div ref="stack" class="stack">
        <div v-for="(path, i) in symbols" :key="path" class="sheet" aria-hidden="true"
          :class="{ raised: active === i }" :style="{ '--i': i }">
          <svg class="symbol" viewBox="0 0 32 32" fill="none" stroke="currentColor"
            stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <path :d="path" />
          </svg>
          <template v-if="active === i">
            <span class="category">{{ t(models[i].label) }}</span>
            <AuthModelDemo :type="models[i].type" />
          </template>
          <svg v-else-if="i === 3" class="monogram" viewBox="0 0 120 110" fill="currentColor">
            <path d="M5 6H33L61 77L88 6H115L75 105H46Z" />
          </svg>
        </div>
        <!-- Hit areas keep the resting perspective even while a sheet is lifted. -->
        <button
          v-for="(model, i) in models"
          :key="model.title"
          type="button"
          class="target"
          :style="{ '--i': i }"
          :aria-label="t(model.label)"
          :aria-description="t(model.description)"
          :aria-pressed="active === i"
          @pointerenter="preview($event, i)"
          @pointerleave="leave"
          @focus="focusSheet($event, i)"
          @click="activate(i)"
          @blur="active === i && (active = null)"
        />
      </div>
    </div>
    <h2 class="font-serif">{{ t(caption.title) }}</h2>
    <p>{{ t(caption.description) }}</p>
  </aside>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useEventListener } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import AuthModelDemo from './AuthModelDemo.vue'

const { t } = useI18n()
const models = (['text', 'image', 'audio', 'video'] as const).map(type => ({
  type,
  label: `auth.modelPreview.${type}.label`,
  title: `auth.modelPreview.${type}.title`,
  description: `auth.modelPreview.${type}.description`
}))
const active = ref<number | null>(null)
const stack = ref<HTMLElement>()
const caption = computed(() => active.value === null
  ? { title: 'auth.modelsTitle', description: 'auth.modelsDescription' }
  : models[active.value])

function preview(event: PointerEvent, index: number) {
  if (event.pointerType !== 'touch' && !stack.value?.querySelector(':focus-visible')) {
    active.value = index
  }
}
function leave(event: PointerEvent) {
  if (event.pointerType === 'touch' || stack.value?.querySelector(':focus-visible')) return
  if (event.relatedTarget instanceof HTMLButtonElement && event.relatedTarget.parentElement === stack.value) return
  active.value = null
}

// Touch focus can arrive before click. Toggle only after a completed tap.
let touchPress = false
function focusSheet(event: FocusEvent, index: number) {
  if (!touchPress && (event.currentTarget as HTMLElement).matches(':focus-visible')) active.value = index
}
function activate(index: number) {
  active.value = touchPress && active.value === index ? null : index
  touchPress = false
}
useEventListener('pointerdown', (event) => {
  const onSheet = event.target instanceof HTMLButtonElement && event.target.parentElement === stack.value
  touchPress = onSheet && event.pointerType === 'touch'
  if (!onSheet) active.value = null
})
useEventListener('keydown', (event) => {
  touchPress = false
  if (event.key === 'Escape') active.value = null
})
const symbols = [
  'M5 11V6H27V11M16 6V26M11 26H21',
  'M7 5H25Q28 5 28 8V24Q28 27 25 27H7Q4 27 4 24V8Q4 5 7 5ZM4 22L12 14L20 22L24 18L28 22M21 10a2 2 0 1 0 .01 0',
  'M4 14V18M10 8V24M16 3V29M22 11V21M28 14V18',
  'M7 6H18Q21 6 21 9V23Q21 26 18 26H7Q4 26 4 23V9Q4 6 7 6ZM21 13L29 8V24L21 19'
]
</script>

<style scoped>
.showcase { display: none; }
@media (min-width: 960px) {
  .showcase {
    position: sticky;
    top: 0;
    align-self: start;
    display: flex;
    flex-direction: column;
    justify-content: center;
    align-items: center;
    min-height: 100svh;
    padding: 72px 28px;
    text-align: center;
  }
  .scene {
    position: relative;
    width: min(94%, 640px, 84svh);
    aspect-ratio: 1.48;
    container-type: inline-size;
    isolation: isolate;
  }
  .stack {
    position: absolute;
    inset: 0;
    perspective: 125cqw;
  }
  .sheet, .target {
    position: absolute;
    top: calc(10% + 6% * var(--i));
    left: calc(11% + 13% * var(--i));
    width: 39%;
    height: 56%;
    border-radius: 4cqw;
    transform: rotateY(-27deg) skewY(-8deg);
  }
  .target { cursor: pointer; }
  .stack:has(.target:focus-visible) .raised,
  .target[aria-pressed="false"]:focus-visible {
    outline: 3px solid var(--ink);
    outline-offset: 5px;
  }
  .sheet {
    --glass: 242 254 235;
    pointer-events: none;
    background:
      linear-gradient(123deg, #fff9, transparent 40%, #fff3),
      linear-gradient(153deg, rgb(var(--glass) / .84), rgb(var(--glass) / .33));
    backdrop-filter: blur(9px);
    border: 1px solid #fffc;
    box-shadow: inset 1px 1px 3px #fff9, inset -2px -2px 5px #fff7,
      -4px 4px 0 #fffb, -5px 5px 1px #8a674c55, -12px 20px 30px #513c2726;
    overflow: hidden;
    color: #374b3c;
  }
  .sheet:nth-child(2) { --glass: 255 211 159; }
  .sheet:nth-child(3) { --glass: 255 159 110; }
  .sheet:nth-child(4) { --glass: 255 247 230; }
  .sheet:where(.dark *) {
    background: linear-gradient(125deg, #fff7, #ffffff08 35%, #fff2),
      linear-gradient(155deg, rgb(var(--glass) / .67), rgb(var(--glass) / .12));
    border-color: #fffc;
    box-shadow: inset 1px 1px 3px #fff7, inset -2px -2px 5px #fff5,
      -4px 4px 0 #fff6, -6px 6px 1px #0003, -12px 20px 30px #10110e55;
  }
  .symbol { position: absolute; width: 14%; left: 10%; top: 10%; }
  .sheet.raised {
    z-index: 1;
    transform: translateY(clamp(-34px, -5cqw, -24px)) rotateY(-27deg) skewY(-8deg);
    background: linear-gradient(130deg, #fffc, transparent), rgb(var(--glass) / .93);
    color: #283529;
  }
  .category {
    position: absolute;
    inset: 10% 5% auto 28%;
    height: 14%;
    display: flex;
    align-items: center;
    font-size: clamp(11px, 2.8cqw, 18px);
    font-weight: 600;
  }
  .monogram {
    position: absolute;
    width: 44%;
    top: 32%;
    left: 29%;
    color: #b95632;
    filter: drop-shadow(1px 2px 0 #fffa);
  }
  .monogram:where(.dark *) { color: #793317; filter: drop-shadow(1px 2px 0 #fffb); }
  h2 {
    margin-top: 26px;
    font-size: clamp(26px, 2.5vw, 32px);
    line-height: 1.25;
    letter-spacing: -.025em;
  }
  p { max-width: 480px; min-height: 48px; margin-top: 14px; line-height: 24px; opacity: .8; text-wrap: balance; }
}
@media (min-width: 960px) and (prefers-reduced-motion: no-preference) {
  .sheet { transition: transform .22s ease-out; }
  .sheet.raised::after, .sheet.raised .symbol { animation-play-state: paused; }
  .sheet.raised::after { opacity: 0; }
  .symbol,
  .sheet::after {
    animation: glint 5.6s calc(.8s * var(--i) + .35s) ease-in-out infinite backwards;
  }
  .sheet::after {
    content: '';
    position: absolute;
    inset: 0;
    background: linear-gradient(110deg, transparent 25%, #fff4 40%, #fffbd6d9, transparent 68%);
    animation-name: shimmer;
  }
  @keyframes glint {
    0%, 20%, 100% { transform: scale(1); opacity: 1; }
    10% { transform: scale(1.12); opacity: .74; }
  }
  @keyframes shimmer {
    from { transform: translateX(-110%); }
    30%, 100% { transform: translateX(110%); }
  }
}
</style>
