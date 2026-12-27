<template>
  <section v-if="s.option" class="wb-welcome" data-welcome :aria-label="t('workbench.welcome.ideas')">
    <div class="wb-poster">
      <img v-if="scene === 'sky'" :src="sky" alt="" />
      <SceneSamples v-else :key="scene" :scene="scene" />
      <div class="wb-caption">
        <span>{{ t('workbench.welcome.ideas') }} · {{ index + 1 }} / {{ scenes.length }}</span>
        <strong>{{ t('workbench.welcome.art.' + scene) }}</strong>
      </div>
      <div class="wb-flip">
        <button type="button" data-idea="previous" :aria-label="t('workbench.welcome.previous')" @click="cycle(-1)">
          <Icon name="chevronLeft" size="sm" />
        </button>
        <button type="button" data-idea="next" :aria-label="t('workbench.welcome.next')" @click="cycle(1)">
          <Icon name="chevronRight" size="sm" />
        </button>
      </div>
    </div>
    <div class="wb-ideas">
      <h2>{{ t('workbench.welcome.heading.' + operation) }}</h2>
      <div class="wb-suggestions" role="group" :aria-label="t('workbench.samples')">
        <button v-for="(art, i) in scenes" :key="operation + art" type="button" :disabled="s.locked"
          :data-scene="art" :aria-current="index === i ? 'true' : undefined"
          :aria-label="t('workbench.welcome.insert', { name: title(i) })"
          :title="sample(i)" @mouseenter="index = i" @focus="index = i" @click="insert(i)">
          <span>
            <b>{{ title(i) }}</b>
            <span>{{ t('workbench.welcome.caption.' + operation + (i + 1)) }}</span>
          </span>
          <Icon name="arrowRight" size="sm" />
        </button>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Option } from '@/api/workbench'
import sky from '@/assets/sky-cover.webp'
import Icon from '@/components/icons/Icon.vue'
import SceneSamples from './SceneSamples.vue'
import { useWorkbench } from './useWorkbench'

const { t } = useI18n()
const s = useWorkbench()
const artwork = {
  text: ['sky', 'cup', 'harbor'],
  image: ['cup', 'mountain', 'harbor'],
  edit: ['cup', 'sky'],
  tts: ['sky', 'harbor'],
  audio: ['station', 'cup', 'harbor'],
  video: ['cup', 'bike', 'harbor']
} as const satisfies Record<Option['operation'], readonly string[]>
const operation = computed(() => s.option?.operation ?? 'text')
const scenes = computed(() => artwork[operation.value])
const index = ref(0)
const scene = computed(() => scenes.value[index.value])
const title = (i: number) => t('workbench.example.' + operation.value + (i + 1))
const sample = (i: number) => t('workbench.sample.' + operation.value + (i + 1))

watch(operation, () => { index.value = 0 })

function cycle(direction: number) {
  const count = scenes.value.length
  index.value = (index.value + count + direction) % count
}

async function insert(i: number) {
  if (s.locked || !s.option) return
  const before = s.input.prompt
  s.input.prompt = before + (before && !before.endsWith('\n') ? '\n' : '') + sample(i)
  await nextTick()
  const prompt = document.getElementById('studio-prompt')
  if (prompt instanceof HTMLTextAreaElement) {
    prompt.focus({ preventScroll: true })
    prompt.setSelectionRange(prompt.value.length, prompt.value.length)
    prompt.scrollTop = prompt.scrollHeight
  }
}
</script>

<style scoped>
.wb-welcome {
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr);
  align-items: stretch;
  width: min(100%, 982px);
  margin: auto;
  gap: clamp(26px, 4cqi, 58px);
  padding: 12px 0;
}
.wb-poster {
  position: relative;
  isolation: isolate;
  min-block-size: clamp(250px, 40dvh, 390px);
  overflow: hidden;
  border-radius: 22px;
  background: var(--wash);
}
.wb-poster > img, .wb-poster > svg {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: 15% center;
}
.wb-poster::after {
  position: absolute;
  inset: 0;
  content: '';
  background: linear-gradient(0deg, #11221fc9, transparent 50%);
  box-shadow: inset 0 0 0 1px #2b1a1710;
  border-radius: inherit;
}
.wb-caption {
  position: absolute;
  z-index: 1;
  bottom: 23px;
  left: 26px;
  right: 125px;
  display: grid;
  gap: 4px;
  font-size: 12px;
  color: #fffcf2;
  text-shadow: 0 1px 6px #17231f73;
}
.wb-caption strong {
  font: 500 21px/1.4 Georgia, 'Noto Serif SC', 'Songti SC', serif;
  text-wrap: balance;
}
.wb-flip {
  display: flex;
  gap: 6px;
  position: absolute;
  z-index: 1;
  bottom: 19px;
  right: 19px;
}
.wb-flip button {
  display: grid;
  place-items: center;
  width: 42px;
  height: 42px;
  color: white;
  background: #111f206b;
  border: 1px solid #ffffff52;
  border-radius: 50%;
  backdrop-filter: blur(8px);
}
.wb-flip button:is(:focus-visible, :hover) { background: #101918d9; }
.wb-ideas {
  align-self: center;
  min-width: 0;
  padding: 10px 0;
}
.wb-ideas h2 {
  margin: 0 0 22px;
  font-size: clamp(26px, 2.9cqi, 37px);
  line-height: 1.24;
  text-wrap: balance;
}
.wb-suggestions {
  display: grid;
  gap: 5px;
}
.wb-suggestions button {
  display: flex;
  justify-content: space-between;
  align-items: center;
  min-width: 0;
  gap: 12px;
  padding: 13px 16px;
  margin-inline: -15px 0;
  border-radius: 14px;
  text-align: left;
  line-height: 1.45;
}
.wb-suggestions b {
  font-size: 16px;
  font-weight: 600;
}
.wb-suggestions button > span > span {
  display: block;
  margin-top: 3px;
  font-size: 14px;
  color: var(--muted);
}
.wb-suggestions button svg { color: var(--muted); transform: rotate(-40deg); }
.wb-suggestions [aria-current] { background: var(--wash); }
.wb-suggestions [aria-current] svg, .wb-suggestions [aria-current] b { color: var(--accent); }
@media (prefers-reduced-motion: no-preference) {
  .wb-poster > svg, .wb-poster > img { animation: wb-reveal .22s ease-out; }
  @keyframes wb-reveal { from { opacity: .7; } }
}
@media (max-height: 650px) {
  .wb-welcome { padding-block: 4px; }
  .wb-ideas { padding: 0; }
  .wb-ideas h2 { margin-bottom: 12px; font-size: 25px; }
  .wb-suggestions button { padding-block: 8px; }
  .wb-poster { min-block-size: 175px; }
}
@container (max-width: 780px) and (min-width: 721px) {
  .wb-caption { left: 18px; bottom: 18px; }
  .wb-caption strong { font-size: 18px; }
  .wb-flip { bottom: 15px; right: 13px; }
}
@container (max-width: 720px) {
  .wb-welcome { grid-template-columns: minmax(0,1fr); gap: 20px; max-width: 490px; }
  .wb-poster { min-block-size: 0; height: clamp(118px, 21dvh, 200px); border-radius: 17px; }
  .wb-poster > img { object-position: center 42%; }
  .wb-caption { inset: auto 114px 18px 18px; }
  .wb-flip { inset: auto 12px 10px auto; }
  .wb-caption strong { font-size: 17px; }
  .wb-caption span { display: none; }
  .wb-ideas { padding-block: 0; }
  .wb-ideas h2 { font-size: 24px; margin-bottom: 12px; }
  .wb-suggestions button { margin-inline: 0; padding: 10px 12px; min-height: 44px; }
  .wb-suggestions b { font-size: 15px; }
  .wb-suggestions button > span > span { font-size: 13px; }
}
@media (max-height: 670px) {
  @container (max-width: 720px) {
    .wb-welcome { gap: 14px; }
    .wb-poster { height: clamp(100px, 21dvh, 138px); }
    .wb-caption { bottom: 13px; }
    .wb-caption strong { font-size: 16px; }
    .wb-suggestions button > span > span { display: none; }
    .wb-ideas h2 { font-size: 21px; }
  }
}
@media (max-height: 535px) {
  @container (max-width: 720px) {
    .wb-poster { display: none; }
  }
}
</style>
