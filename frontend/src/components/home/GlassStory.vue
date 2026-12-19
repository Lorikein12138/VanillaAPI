<template>
  <section class="story" :class="{ finale: position === 9 }">
    <div ref="stage" class="stage">
      <div v-for="s in visible" :key="s" class="props" aria-hidden="true">
        <div v-for="(slot,i) in layout" :key="i" class="object"
          :style="placement(slot,s,i)">
          <StoryPiece :scene="s" :index="i" :models="models" :photo="s === 5 ? photos[i] : undefined" />
        </div>
      </div>
      <div class="captions">
        <div v-for="(key,i) in scenes" :key="key" class="caption"
          :class="{current: i === current}" :style="titleStyle(i)">
          <component :is="i ? 'h2' : 'h1'">
            <span v-for="(line,j) in t('home.entry.story.'+key, {site:name}).split('\n')" :key="j">{{ line }}</span>
          </component>
          <div v-if="i === 8" class="end-links" :inert="current !== 8 || position === 9"><slot /></div>
        </div>
      </div>
      <div class="sculpture" :style="{opacity: visibility}" aria-hidden="true">
        <svg v-if="fallback" viewBox="0 0 240 240" fill="none" stroke-linecap="round" stroke-linejoin="round">
          <defs><linearGradient id="va-glass" x2=".3" y2="1"><stop stop-color="#fff" /><stop offset=".4" stop-color="#a5bbc0"/><stop offset=".58" stop-color="#fff"/><stop offset="1" stop-color="#b09eaa"/></linearGradient></defs>
          <path d="M37 69 87 171 145 69 201 171M108 137H182" stroke="url(#va-glass)" stroke-width="19" opacity=".72"/>
        </svg>
        <canvas ref="surface" aria-hidden="true" />
      </div>
      <slot name="finale" />
      <div v-if="opening" class="curtain" aria-hidden="true" @animationend.self="opening=false"/>
      <div v-if="opening" class="signature" aria-hidden="true">{{ name }}</div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import StoryPiece from './StoryPiece.vue'
import { glass } from './glass'

const props = defineProps<{name:string; models:string[]; position:number}>()
const { t, locale } = useI18n()
const scenes = ['brand','models','code','chat','agents','images','routing','usage','start']
const photos = Object.values(import.meta.glob<string>('../../assets/story/*.webp', {eager:true, query:'?url',import:'default'}))
const stage = ref<HTMLElement>()
const surface = ref<HTMLCanvasElement>()
const opening = ref(!window.matchMedia('(prefers-reduced-motion: reduce)').matches)
const fallback = ref(true)
const reduced = ref(false)
const progress = ref(0)
const mobile = ref(false)
const current = computed(() => Math.round(progress.value))
const visible = computed(() => [current.value-1,current.value,current.value+1]
  .filter(s => s > 0 && s < 8 && Math.abs(progress.value-s)<.8))
const clamp = (n:number) => Math.max(0, Math.min(n,1))
const travel = computed(() => clamp(Math.min(progress.value,8-progress.value)*2.5))
const visibility = computed(() => reduced.value ? Number(current.value===0 || current.value===8) : clamp((1-travel.value)*3))
const moving = ref(0)
function titleStyle(index: number) {
  if (index !== current.value || reduced.value || opening.value) return
  const offset = index - progress.value
  const distance = Math.abs(offset)
  const t = clamp((distance - .38) / .12)
  const fade = t * t * (3 - 2 * t) * .9 * moving.value
  if (!fade) return
  return {
    opacity: 1 - fade,
    filter: 'blur(' + fade * 10 + 'px)',
    transform: 'translateY(' + Math.sign(offset) * fade * 2 + 'svh)'
  }
}
// x, y, width as a percentage of the stage, and tilt. Keep the reading area clear.
const layout = computed(() => mobile.value ? [
  [24,21,37,-5],[77,76,38,4],[78,25,31,6],[23,82,35,-4],
  [1,33,21,5],[95,65,23,-4],[46,69,25,3],[48,13,20,-6],[6,95,26,3],[86,94,24,-6]
] : [
  [15,28,19,-5],[83,68,20,4],[74,20,15,5],[22,78,17,-3],
  [6,54,13,4],[95,39,14,-5],[47,83,16,3],[38,17,14,-4],[9,95,11,6],[73,93,13,-5]
])
function placement([x,y,width,tilt]:number[], scene:number, i:number) {
  const delta = reduced.value ? 0 : scene-progress.value
  const distance = Math.abs(delta)
  const amount = Math.sign(delta) * Math.pow(distance,1.6)
  // Keep near-side cards in their own half on narrow screens. Otherwise
  // every card can pass through the title mask at the same time.
  const crossesTitle = (y - 50) * delta < 0
  const stride = mobile.value && crossesTitle ? (Math.abs(y - 50) - 14) * 1.5 : 108 + (i % 4) * 13
  const flip = scene%2===0
  const depth = i < 2 ? 2 : i < 4 || i === 6 ? 1 : 0
  const speed = mobile.value && crossesTitle ? 1 : [.84, .96, 1.05][depth]
  return {
    left:(flip ? 100-x : x)+'%',
    top:y+'%',
    width:'min('+width+'%, '+(mobile.value? 23 : width*1.85)+'svh)',
    zIndex:depth,
    opacity: (reduced.value ? Number(current.value===scene) : clamp((.75-distance)*3.8)) * [.68,.92,1][depth],
    transform:'translate3d(-50%,calc(-50% + '+amount*stride*speed+'svh),0) rotate('+(flip?-1:1)*(tilt+amount*12)+'deg)',
    animationDelay:-i*1.35+'s'
  }
}

let cleanup: (()=>void) | undefined
onMounted(()=>{
  if (!window.ResizeObserver) return
  const frame = stage.value!, canvas = surface.value!
  const motion = window.matchMedia('(prefers-reduced-motion: reduce)')
  const touch = window.matchMedia('(pointer: coarse)')
  let lens = window.WebGL2RenderingContext ? glass(canvas) : null
  fallback.value = !lens
  let target = 0, raf = 0, lastFrame = 0
  let inView = true
  let dirty = true
  const render = (now:number) => {
    raf = 0
    if (!inView || document.hidden) return
    // Smooth sub-frame differences without accumulating momentum or
    // restarting a timed transition on each native scroll event.
    const dt = Math.max(0, now - lastFrame)
    lastFrame = now
    const remaining = target - progress.value
    const settling = !touch.matches && !reduced.value && props.position !== 9 && Math.abs(remaining) > .0005
    progress.value = settling ? target - remaining * Math.exp(-dt / 45) : target
    // Clear a paused title without realigning the viewport underneath it.
    const nearSwitch = Math.abs(progress.value - current.value) > .38
    moving.value = reduced.value || !nearSwitch ? 0 : Math.abs(remaining) > .001 ? 1 : Math.max(0, moving.value - dt / 135)
    if (visibility.value && lens) {
      if (dirty) {
        lens.imprint(frame.querySelector<HTMLElement>('.caption.current h1, .caption.current h2')!, props.position === 9 || document.documentElement.classList.contains('dark'),opening.value || props.position === 9)
        dirty=false
      }
      lens.draw(reduced.value ? 0 : now/1000,reduced.value ? 0 : travel.value)
    }
    if (settling || moving.value || (visibility.value && lens && !reduced.value)) wake()
  }
  function wake() {
    if (!raf) raf=requestAnimationFrame(render)
  }
  const stopNavigation = watch(() => props.position, value => {
    if (!raf) lastFrame = performance.now() - 8
    target = Math.min(value, 8)
    if (value === 0 && progress.value > 1.5) progress.value = 0
    if (target > .01) opening.value=false
    wake()
  }, { immediate: true })
  function resize(){
    mobile.value = frame.clientWidth < 760
    reduced.value=motion.matches
    if (reduced.value) opening.value=false
    dirty=true
    wake()
  }
  const onLoss = (event:Event) => {
    event.preventDefault()
    lens?.dispose()
    lens=null
    fallback.value=true
  }
  const restore = () => {
    lens=glass(canvas)
    fallback.value=!lens
    resize()
  }
  const resizeObserver=new ResizeObserver(resize)
  resizeObserver.observe(frame)
  const view=new IntersectionObserver(([entry])=>{ inView=entry.isIntersecting; wake() })
  view.observe(frame)
  const theme=new MutationObserver(resize)
  theme.observe(document.documentElement,{attributes:true,attributeFilter:['class']})
  const stop = watch([() => locale?.value,() => props.name,() => props.position === 9,current,opening],resize,{flush:'post'})
  motion.addEventListener?.('change',resize)
  document.addEventListener('visibilitychange',wake)
  canvas.addEventListener('webglcontextlost',onLoss)
  canvas.addEventListener('webglcontextrestored',restore)
  resize()
  progress.value = target
  cleanup=()=>{
    stop()
    view.disconnect()
    theme.disconnect()
    resizeObserver.disconnect()
    motion.removeEventListener?.('change',resize)
    stopNavigation()
    document.removeEventListener('visibilitychange',wake)
    canvas.removeEventListener('webglcontextlost',onLoss)
    canvas.removeEventListener('webglcontextrestored',restore)
    cancelAnimationFrame(raf)
    lens?.dispose()
  }
})
onBeforeUnmount(()=>cleanup?.())
</script>

<style scoped>
.story {position:sticky;top:0;height:100%;background:var(--paper);color:var(--ink);transition:background-color .6s}
.story.finale {background:#141413}
.story.finale .captions {opacity:0;visibility:hidden}
@media(prefers-reduced-motion:no-preference) {
  .captions {transition:opacity .34s .2s}
  .story.finale .captions {transition:opacity .24s,visibility 0s .24s}
}
.sculpture {transition:transform .72s cubic-bezier(.2,.75,.18,1)}
.finale .sculpture {transform:translate(-23.32%,1%) scale(.77)}
@media(max-width:850px) {
  .finale .sculpture {transform:translate(0,-30%) scale(.41)}
}
@media(prefers-reduced-motion:reduce){.story,.sculpture{transition:none}}
.stage {position:relative;height:100%;overflow:hidden;isolation:isolate}
.caption,.signature,.sculpture {position:absolute;inset:0;display:grid;place-content:center;text-align:center}
.caption {opacity:0;pointer-events:none;align-content:center;padding-inline:3vw}
.current {opacity:1;z-index:2}
.props {
  position:absolute;
  inset:0;
  mask-image:radial-gradient(ellipse 38% 30% at center,transparent 50%,#0003 67%,black);
}
.caption h1 span:first-child {font-weight:600;letter-spacing:-.066em}
.stage:not(:has(.curtain)) h1 {animation:clear .46s ease-out}
@media(prefers-reduced-motion:reduce){.stage:not(:has(.curtain)) h1{animation:none}}
@keyframes clear {from {opacity:0;filter:blur(6px)}}
h1,h2,.signature {
  font-family:Arial,'Microsoft YaHei UI','PingFang SC',sans-serif;
  font-weight:500;letter-spacing:-.055em;line-height:1.16;
  text-wrap:balance;
}
h1,h2 {font-size:min(4.28vw,7svh)}
h1 {font-size:min(5.1vw,8.6svh)}
h1 span,h2 span {display:block}
:lang(zh) :is(h1,h2) {line-height:1.23;letter-spacing:-.045em}
.sculpture {pointer-events:none}
.caption :is(h1,h2) {color:color-mix(in srgb,var(--ink) 92%,transparent)}
.sculpture>* {position:absolute;top:50%;left:50%;width:min(74vw,103svh);height:auto;aspect-ratio:1;transform:translate(-50%,-50%);filter:drop-shadow(0 4px 5px #36342a22)}
.end-links {display:flex;justify-content:center;align-items:center;gap:1.5em;margin-top:clamp(22px,6svh,70px);font-size:clamp(13px,1.2vw,18px);z-index:1}
.current .end-links {pointer-events:auto}
.object {position:absolute;animation:drift 9s ease-in-out infinite;pointer-events:none}
.object:nth-child(-n+2) :deep(.piece > *) {box-shadow:0 1cqw 1.5cqw #28221712,0 8cqw 11cqw -5cqw #28221743}
.object:nth-child(n+5):not(:nth-child(7)){filter:blur(.6px)}
@keyframes drift {50%{translate:0 -1.35svh}}
.curtain {position:absolute;inset:0;background:#050505;animation:lift 1.7s cubic-bezier(.71,0,.24,1) forwards;pointer-events:none}
.signature {color:white;mix-blend-mode:difference;font-size:min(9vw,12svh);animation:sign 1.7s both;pointer-events:none}
.stage:has(.curtain) .sculpture {z-index:1;opacity:.66!important}
.stage:has(.curtain) .caption {opacity:0}
@keyframes lift {0%,24%{transform:translateY(0)} 100%{transform:translateY(-100%)}}
@keyframes sign {0%{opacity:0;translate:0 12px} 22%,64%{opacity:1;translate:0} 100%{opacity:0}}
@media(max-width:759px){
  .props {mask-image:linear-gradient(black 32%,transparent 41%,transparent 59%,black 68%)}
  h1,h2 {font-size:min(7.5vw,6.4svh)}
  .sculpture>* {width:min(108vw,92svh)}
  .end-links{gap:14px}
}
@media(prefers-reduced-motion:reduce){.object{animation:none}}
</style>
