<template>
  <figure ref="panel" class="panel" :class="{ reveal }" :aria-label="t('home.entry.' + kind)">
    <figcaption>
      <strong>{{ t('home.entry.' + kind) }}</strong>
      <small>{{ t('home.entry.demo') }}</small>
    </figcaption>
    <template v-if="kind === 'routing'">
      <div class="diagram">
        <svg aria-hidden="true" viewBox="0 0 300 200" preserveAspectRatio="none">
          <path d="M0 100 H72" />
          <path v-for="(rate,i) in weights" :key="rate" :d="'M72 100 C165 100 190 '+(25+i*50)+' 300 '+(25+i*50)" />
          <path v-for="(rate,i) in weights" :key="'dot'+rate" class="pulse" pathLength="100"
            :style="{'--delay': i*.18+'s'}" :d="'M0 100 H72 C165 100 190 '+(25+i*50)+' 300 '+(25+i*50)" />
        </svg>
        <img class="hub" :src="logo" alt="" />
        <div class="targets">
          <div v-for="(rate,i) in weights" :key="rate">
            <span>{{ t('home.entry.route') }} {{ 'ABCD'[i] }}</span><b>{{ rate }}%</b>
          </div>
        </div>
      </div>
      <div class="foot">{{ t('home.entry.share') }} <b>100%</b></div>
    </template>
    <div v-else-if="kind === 'failover'" class="inside">
      <div v-for="(row,i) in timeline" :key="i" class="timeline">
        {{ i === 3 ? name : t('home.entry.route') + ' ' + 'ABC'[i] }}
        <div class="ticks" aria-hidden="true">
          <i v-for="(cell,j) in row" :key="j" :class="'s'+cell" :style="{'--delay':j*.105+'s'}" />
        </div>
      </div>
      <div class="legend">
        <span v-for="(label,i) in ['available','busy','active']" :key="label">
          <i :class="'s'+i" />{{ t('home.entry.'+label) }}
        </span>
      </div>
    </div>
    <template v-else-if="kind === 'usage'">
      <div class="inside">
        <div class="stats">
          <span>{{ t('home.entry.requests') }}<b>12,480</b></span>
          <span>Tokens<b>8.4 M</b></span>
          <span>{{ t('home.entry.spend') }}<b>¥ 68.40</b></span>
        </div>
        <div class="bars" aria-hidden="true">
          <div v-for="(height,i) in heights" :key="i" :style="{height:height+'%', '--delay': i*.065+'s'}">
            <i v-for="j in 3" :key="j" :style="{flex:1+(i*j)%4}" />
          </div>
        </div>
        <div class="legend">
          <span v-for="family in ['Claude','GPT','Gemini']" :key="family"><i />{{ family }}</span>
        </div>
      </div>
      <div class="foot">{{ t('home.entry.quota') }} <b>¥ 68.40 / ¥ 100</b></div>
      <div class="progress"><i /></div>
    </template>
    <div v-else class="inside policies">
      <div v-for="(rule,i) in ['limit','expiry','allow']" :key="rule">
        <span>{{ t('home.entry.'+rule) }}</span>
        <b>{{ enabled[i] ? ['¥ 100', t('home.entry.days'), '192.0.2.0/24'][i] : '—' }}</b>
        <button type="button" role="switch" :aria-label="t('home.entry.'+rule)" :aria-checked="enabled[i]"
          @click="enabled[i] = !enabled[i]"><i /></button>
      </div>
      <div>{{ t('home.entry.status') }}<b>{{ t('home.entry.local') }}</b></div>
    </div>
  </figure>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

defineProps<{kind: 'routing'|'failover'|'usage'|'policy', name: string, logo: string}>()
const { t } = useI18n()
const weights = [45,30,15,10]
const heights = [47,55,51,64,57,39,43,72,78,81,76,94,67,61]
const enabled = ref([true,true,false])
// 0 standby, 1 unavailable, 2 serving
const timeline = [
  '2222222111111110000000000000',
  '0000000222222222222111110000',
  '0000000000000000000222222222',
  '2222222222222222222222222222'
]
const panel = ref<HTMLElement>()
const reveal = ref(false)
let observer: IntersectionObserver | undefined
onMounted(() => {
  if (!panel.value || typeof IntersectionObserver === 'undefined') return
  observer = new IntersectionObserver(([entry]) => {
    if (entry.isIntersecting) {
      reveal.value = true
      observer?.disconnect()
    }
  }, { threshold: 0.28 })
  observer.observe(panel.value)
})
onUnmounted(() => observer?.disconnect())
</script>

<style scoped>
.panel {
  border: 1px solid var(--rule);
  border-radius: 16px;
  background: var(--sheet);
  font-size: 14px;
  --pad: clamp(15px, 2vw, 30px);
  font-variant-numeric: tabular-nums;
}

figcaption, .foot, .stats, .targets div, .policies>div, .legend, .legend span {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

figcaption, .foot {
  padding: 16px var(--pad);
}

figcaption {
  border-bottom: 1px solid var(--rule);
}

small, .legend, .stats span {
  color: var(--muted);
}

.foot {
  border-top: 1px solid var(--rule);
}

.inside {
  padding: var(--pad);
}

.diagram {
  display: grid;
  grid-template-columns: 54% 46%;
  position: relative;
  padding: 20px var(--pad);
}

svg {
  height: 200px;
  width: 100%;
  stroke: var(--rule);
  stroke-width: 1.6;
  fill: none;
}

.pulse {
  stroke: var(--accent);
  stroke-linecap: round;
  stroke-dasharray: .3 99.7;
  stroke-dashoffset: -98;
  stroke-width: 7;
}

.hub {
  position: absolute;
  top: 50%;
  left: 16%;
  transform: translate(-50%, -50%);
  background: var(--paper);
  border: 1px solid var(--rule);
  border-radius: 50%;
  width: clamp(32px, 4vw, 48px);
  aspect-ratio: 1;
  object-fit: contain;
}

.targets div {
  height: 50px;
}

.targets span {
  border: 1px solid var(--rule);
  border-radius: 24px;
  padding: 5px 12px;
}

.ticks, .bars {
  display: flex;
  gap: 3px;
}

.ticks {
  margin-top: 6px;
}

.timeline+.timeline {
  margin-top: 14px;
}

.timeline:nth-child(4) {
  border-top: 1px solid var(--rule);
  padding-top: 14px;
  font-weight: 600;
}

.ticks i {
  flex: 1;
  aspect-ratio: 1;
  max-height: 17px;
  border-radius: 3px;
}

.s0 {
  background: #acd7c2;
}

.s1 {
  background: #c96247;
}

.s2 {
  background: #238565;
}

.legend {
  margin-top: 18px;
  justify-content: flex-start;
  gap: 16px;
  flex-wrap: wrap;
  font-size: 12px;
}

.legend i {
  width: 9px;
  height: 9px;
  border-radius: 100%;
}

.bars {
  align-items: flex-end;
  height: 104px;
  margin-top: 12px;
  gap: 5px;
}

.bars div {
  display: flex;
  flex: 1;
  flex-direction: column;
  overflow: hidden;
  border-radius: 5px;
  transform-origin: bottom;
}

.bars i:first-child, .bars+.legend span:first-child i {
  background: var(--clay);
}

.bars i:nth-child(2), .bars+.legend span:nth-child(2) i {
  background: #788c5d;
}

.bars i:last-child, .bars+.legend span:last-child i {
  background: #6a9bcc;
}

.stats b {
  display: block;
  font-size: clamp(17px, 1.7vw, 26px);
  color: var(--ink);
}

.progress {
  height: 9px;
  background: var(--rule);
  border-radius: 10px;
  margin: 0 var(--pad) var(--pad);
}

.progress i {
  display: block;
  background: var(--accent);
  height: 100%;
  width: 68.4%;
  border-radius: 10px;
  transform-origin: left;
}

.policies>div {
  min-height: 60px;
}

.policies>div+div {
  border-top: 1px solid var(--rule);
}

.policies b {
  margin-left: auto;
  font-weight: 500;
  color: var(--muted);
}

.policies button {
  width: 42px;
  height: 24px;
  border-radius: 20px;
  background: #97968f;
  padding: 3px;
  flex-shrink: 0;
}

.policies button i {
  display: block;
  background: white;
  width: 18px;
  height: 18px;
  border-radius: 50%;
  transition: transform .24s;
}

button[aria-checked=true] {
  background: var(--accent);
}

button[aria-checked=true] i {
  transform: translateX(18px);
}

@keyframes flow {
  from {
    stroke-dashoffset: 0;
  }

  to {
    stroke-dashoffset: -98;
  }

}

@keyframes fill {
  from {
    transform: scaleY(0);
  }

}

@keyframes grow {
  from {
    transform: scaleX(0);
  }

}

@keyframes tick {
  from {
    background: var(--rule);
  }

}

@media (prefers-reduced-motion:no-preference) {
  .reveal .pulse {
    animation: flow 1.8s var(--delay) ease-in-out 2 both;
  }

  .reveal .bars div {
    animation: fill .65s var(--delay) both;
  }

  .reveal .progress i {
    animation: grow 1.5s both;
  }

  .reveal .ticks i {
    animation: tick .2s var(--delay) both;
  }

}

@media (prefers-reduced-motion:reduce) {
  .policies button i {
    transition: none;
  }

}

@media (max-width:480px) {
  .panel {
    font-size: 12px;
  }

  .targets span {
    padding: 5px 8px;
  }

  .ticks, .bars {
    gap: 2px;
  }

  .legend {
    gap: 10px;
  }

}
</style>
