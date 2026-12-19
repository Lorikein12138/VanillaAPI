<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import en from '@/i18n/locales/en/storyPieces'
import zh from '@/i18n/locales/zh/storyPieces'

const props = defineProps<{ scene: number; index: number; models: string[]; photo?: string }>()
const { locale } = useI18n()
const copy = computed(() => locale.value?.startsWith('zh') ? zh : en)
const families = [
  ['Claude', 'anthropic', '#d77850', '#f9efe4'],
  ['GPT', 'openai', '#f0fff7', '#172821'],
  ['DeepSeek', 'deepseek', '#345df6', '#fff'],
  ['Gemini', 'gemini', '#427ff8', '#ddeaff'],
  ['Kimi', 'kimi', '#181818', '#fff'],
  ['MiniMax', 'minimax', '#f04071', '#ffebee'],
  ['GLM', 'zhipu', '#4767ef', '#fff'],
  ['Grok', 'grok', '#fff', '#18181a'],
  ['Qwen', null, '#fff', '#6d59f1'],
  ['MiMo', null, '#202023', '#ffc365']
] as const
const family = computed(() => families[props.index])
const model = computed(() => props.models.find(id => id.toLowerCase().startsWith(family.value[0].toLowerCase())))
const tools = ['Claude Code', 'Codex', 'OpenCode', 'TRAE', 'Reasonix', 'DeepSeek Harness', 'WorkBuddy', 'CC Switch', 'App.vue', 'main']
const toolIcons = ['anthropic', 'openai', 'opencode_go', null, null, 'deepseek'] as const
const apps = ['Claude Desktop', 'Cherry Studio', 'Chatbox', 'Kelivo']
const bars = [24, 34, 28, 41, 55, 45, 64, 68, 60, 72, 77, 50, 56, 75, 82, 70, 85, 92]
</script>

<template>
  <div class="piece" aria-hidden="true" :data-index="index">
    <div v-if="scene === 1" class="brand" :style="{color: family[2], background: family[3]}">
      <PlatformIcon v-if="family[1]" :platform="family[1]" />
      <div>
        <strong>{{ family[0] }}</strong>
        <small v-if="model">{{ model }}</small>
        <small v-else-if="index < 4">{{ copy.models[index] }}</small>
      </div>
    </div>

    <template v-else-if="scene === 2">
      <div v-if="[0, 2, 5].includes(index)" class="shell terminal">
        <header><i class="lights" />{{ tools[index] }}<PlatformIcon v-if="toolIcons[index]" :platform="toolIcons[index] ?? undefined" /></header>
        <code v-if="index === 0"><b>❯</b> claude<br>└ src/api/chat.ts<br><em>+ stream: true,</em><br><em>+ input: prompt,</em></code>
        <code v-else-if="index === 2"><b>❯</b> opencode<br>╭─ src/chat<br>├── Composer.vue<br>╰── useChat.ts</code>
        <code v-else><b>❯</b> pnpm test<br><em>✓ api.spec.ts<br>✓ chat.spec.ts</em><br>{{ copy.test }}</code>
      </div>
      <div v-else-if="index === 8" class="paper diff">
        <header>{{ tools[index] }} <b>+2 −1</b></header>
        <code>12 &nbsp; setup() {<br><del>− &nbsp; return {}</del><em>+ &nbsp; const api = useAPI()<br>+ &nbsp; return { api }</em>16 &nbsp; }</code>
      </div>
      <div v-else-if="index === 9" class="chip">⑂ &nbsp; {{ tools[index] }} &nbsp; <b>✓</b></div>
      <div v-else class="tool">
        <PlatformIcon v-if="toolIcons[index]" :platform="toolIcons[index] ?? undefined" />
        {{ tools[index] }}
      </div>
    </template>

    <template v-else-if="scene === 3">
      <div v-if="index < 4" class="paper chat">
        <header>
          <PlatformIcon v-if="!index" platform="anthropic" />
          <svg v-else-if="index === 1" viewBox="0 0 24 24" fill="#b91c3c">
            <path d="M6 17Q16 11 16 4Q15 10 19 17M16 4Q9 1 7 5Q10 8 16 4" fill="none" stroke="currentColor" stroke-width="1.8" />
            <circle cx="6" cy="17" r="5"/><circle cx="18" cy="17" r="5"/>
          </svg>
          <i v-else class="avatar">{{ apps[index][0] }}</i>
          {{ apps[index] }}
        </header>
        <span>{{ [copy.caption, copy.note, copy.invite, copy.audioNote][index] }}</span>
        <div v-if="index % 2" class="checklist">
          <div v-for="item in index === 1 ? copy.list : copy.audioList" :key="item">□ &nbsp; {{ item }}</div>
        </div>
        <div v-else>{{ index ? copy.invitation : copy.line }}</div>
      </div>
      <div v-else-if="index === 4" class="paper memo">
        <strong>Markdown</strong>
        <div v-for="(item, n) in copy.list" :key="item">{{ n + 1 }}. &nbsp; {{ item }}</div>
      </div>
      <div v-else-if="index === 5" class="chip"><b>＋</b>{{ copy.compose }} <i>↑</i></div>
      <div v-else-if="index === 6" class="paper file"><i>PDF</i><div>brief.pdf<small>{{ copy.document }}</small></div></div>
      <div v-else-if="index === 7" class="wave"><span v-for="n in 44" :key="n" :style="{height: 12 + 78 * Math.abs(Math.sin(n * .49) * Math.sin(n * .29)) + '%'}" /></div>
      <div v-else class="bubble">{{ index === 8 ? copy.prompt : copy.reply }}</div>
    </template>

    <template v-else-if="scene === 4">
      <div v-if="index === 0 || index === 3" class="paper tasks">
        <header>{{ index ? 'Hermes Agent' : 'OpenClaw' }} <small>{{ index ? copy.done : copy.run }}</small></header>
        <div v-for="(task, n) in index ? copy.prints : copy.agent" :key="task"><b>{{ index || n < 2 ? '✓' : '◌' }}</b>{{ task }}</div>
      </div>
      <div v-else-if="index === 1 || index === 6" class="shell terminal">
        <header><i class="lights" />{{ index === 1 ? 'Hermes Agent' : 'OpenClaw' }}</header>
        <code v-if="index === 1"><b>❯</b> hermes<br>├ read album.md<br>├ list prints/<br><em>╰ write index.json ✓</em></code>
        <code v-else><b>~/assets</b><br>├─ covers/<br>├─ prints/<br>└─ catalog.md</code>
      </div>
      <div v-else-if="index === 2 || index === 7" class="workflow">
        <i>{{ index === 2 ? 'MD' : 'PDF' }}</i><b/><i>✳</i><b/><i>✓</i>
      </div>
      <div v-else-if="index === 4 || index === 8" class="folder">{{ index === 4 ? 'covers/' : 'prints/' }}</div>
      <div v-else class="chip"><b>✓</b> {{ index === 5 ? 'catalog.md' : 'index.json' }}</div>
    </template>

    <div v-else-if="scene === 5" class="print">
      <img v-if="photo" :src="photo" alt="" decoding="async" />
      <div v-if="index === 2 || index === 6" class="print-label">{{ copy.image }} <b>✓ {{ copy.done }}</b></div>
      <div v-else-if="index === 1 || index === 7" class="print-label"><b>{{ index === 1 ? copy.architecture : copy.palette }}</b><code>0{{ index + 1 }} / 10</code></div>
    </div>

    <div v-else class="paper panel" :class="{ receipt: scene === 7 && index === 2 }">
      <header>{{ (scene === 6 ? copy.routing : copy.usage)[index] }} <small>{{ copy.sample }}</small></header>
      <template v-if="scene === 6">
        <svg v-if="index === 0 || index === 7" viewBox="0 0 200 93" class="routes">
          <path d="M8 46H55C105 46 110 10 181 10M55 46H181M55 46C105 46 110 82 181 82" fill="none" stroke="#b3b3ad" />
          <path class="route" :d="index ? 'M8 46H181' : 'M8 46H55C105 46 110 10 181 10'" fill="none" stroke="#178965" stroke-width="3"/>
          <circle v-for="n in 3" :key="n" cx="181" :cy="n * 36 - 26" r="7" :fill="n === (index ? 2 : 1) ? '#178965' : '#d9d9d5'"/>
          <text v-for="n in 3" :key="'route-'+n" x="192" :y="n*36-22" font-size="10" fill="#62635d">{{ ['A','B','C'][n-1] }}</text>
          <circle cx="55" cy="46" r="16" fill="#191a16"/>
          <text x="55" y="50" fill="white" font-size="11" text-anchor="middle">VA</text>
        </svg>
        <div v-else-if="index === 1 || index === 6" class="spark">
          <strong>{{ index === 1 ? '186 ms' : '32%' }}</strong>
          <svg viewBox="0 0 180 55">
            <path d="M0 15H180M0 35H180" stroke="currentColor" stroke-opacity=".16" stroke-dasharray="3 3"/>
            <polyline :points="bars.map((v,i) => [i*10,55-v*.56]).join(' ')" stroke="currentColor" stroke-width="3" fill="none"/>
            <circle cx="170" cy="3.48" r="3.4" fill="currentColor"/>
          </svg>
        </div>
        <template v-else-if="index === 3 || index === 5">
          <div class="status"><PlatformIcon :platform="index === 3 ? 'openai' : 'anthropic'"/>{{ index === 3 ? 'GPT' : 'Claude' }} <b>✓ {{ copy.done }}</b></div>
        </template>
        <div v-else-if="index === 8" class="trace">
          <div v-for="(step,n) in ['POST', '/v1/responses', '200 OK']" :key="step">
            <b>●</b><code>{{ step }}</code><small>{{ [0,12,186][n] }} ms</small>
          </div>
        </div>
        <div v-else-if="index === 9" class="workflow">
          <i>A</i><b/><i>VA</i><b/><i>B</i>
        </div>
        <template v-else>
          <div v-for="n in 2" :key="n" class="strip">{{ copy.route }} {{ n === 1 ? 'A' : 'B' }}
            <div><i v-for="j in 18" :key="j" :class="{ gap: n === 1 && j > index && j < index + 5 }"/></div>
          </div>
        </template>
      </template>
      <div v-else-if="index === 0 || index === 3" class="split">
        <div class="pie" :class="{ cache: index }"/>
        <div v-if="index"><strong>74%</strong></div>
        <div v-else class="legend"><span>● GPT</span><br><span>● Claude</span><br><span>● Gemini</span></div>
      </div>
      <div v-else-if="index === 2" class="ledger">
        <div v-for="(label,n) in [copy.input,copy.output,copy.cache]" :key="label">{{ label }}<span>{{ ['¥0.12', '¥0.41', '¥0.02'][n] }}</span></div>
        <strong>¥0.55</strong>
      </div>
      <div v-else-if="index === 4 || index === 9" class="bars">
        <i v-for="(value,n) in bars" :key="n" :style="{height:value + '%', animationDelay: n * 40 + 'ms'}" />
      </div>
      <template v-else>
        <code>{{ ['', 'sk-••••••••••', '', '', '', '¥32 / ¥100', '192.0.2.1', 'CC Switch · ¥86', '30 d'][index] }}</code>
        <div v-if="index === 5" class="meter"/>
      </template>
    </div>
  </div>
</template>

<style scoped>
.piece {
  container-type: inline-size;
  width: 100%;
  color: #171717;
  pointer-events: none;
  user-select: none;
}
.piece > * {
  box-sizing: border-box;
  font: 500 5.5cqw/1.35 Arial, 'Microsoft YaHei', sans-serif;
  text-align: left;
  letter-spacing: -.025em;
  white-space: normal;
}
.piece code, .piece small { display: block; font: 500 5cqw/1.55 Consolas, monospace; letter-spacing: -.025em; }
.piece small { font-size: 4.8cqw; }
.piece header, .print-label, .ledger div, .status {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 3cqw;
  font-weight: 600;
}
.piece header { margin-bottom: 6cqw; font-size: 6.5cqw; }
.piece header small { color: #777; font-family: inherit; }
.paper, .shell, .print, .chip, .brand, .tool, .bubble {
  border-radius: 5cqw;
  box-shadow: 0 1cqw 1.5cqw #2822170a, 0 6cqw 8cqw -4cqw #28221735;
  overflow: hidden;
}
.paper, .chip { background: #fff; padding: 7cqw; }
.brand, .tool, .chip, .wave, .file, .split, .workflow { display: flex; align-items: center; gap: 5cqw; }
.brand { padding: 9cqw; }
.brand div { min-width: 0; }
.brand strong { font-size: 11cqw; line-height: 1.05; letter-spacing: -.055em; }
.brand small { opacity: .85; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-top: 2cqw; }
.brand :deep(svg), .tool :deep(svg) { width: 20cqw; height: 20cqw; }
[data-index="0"] .brand strong { font-family: Georgia, serif; letter-spacing: -.065em; }
:is([data-index="1"],[data-index="4"],[data-index="6"],[data-index="7"]) .brand {
  display: grid;
  width: 79cqw;
  margin: auto;
  place-items: center;
  aspect-ratio: 1;
  border-radius: 19cqw;
}
:is([data-index="1"],[data-index="4"],[data-index="6"],[data-index="7"]) .brand :deep(svg) { width: 34cqw; height: 34cqw; }
:is([data-index="1"],[data-index="4"],[data-index="6"],[data-index="7"]) .brand div { text-align: center; max-width: 60cqw; }
:is([data-index="2"],[data-index="5"]) .brand { border-radius: 30cqw; }
:is([data-index="8"],[data-index="9"]) .brand { padding: 14cqw 9cqw; }
:is([data-index="8"],[data-index="9"]) .brand strong { font-size: 19cqw; line-height: 1; }
.terminal { padding: 6cqw; background: #1e2224; color: #f1f3fa; }
.terminal header { justify-content: flex-start; font: 500 5cqw/1.2 Consolas, monospace; gap: 13cqw; }
.terminal :deep(svg) { margin-left: auto; width: 7cqw; height: 7cqw; }
.lights { width: 3cqw; height: 3cqw; border-radius: 50%; background: #ff7864; box-shadow: 4.5cqw 0 #ffca59, 9cqw 0 #6fd38b; }
.terminal b { color: #f5b87f; }
.terminal em { color: #90dfb1; font-style: normal; }
.terminal code::after { content: ''; display: inline-block; width: 3cqw; height: 4cqw; background: currentColor; }
.diff em, .diff del { display: block; font-style: normal; }
.diff del { color: #b34442; background: #ffebe8; }
.diff em { color: #246a40; background: #e4f9e6; }
.piece .tool { justify-content: center; padding-block: 16cqw; font-weight: 700; font-size: 15cqw; letter-spacing: -.06em; background: #cfefdf; }
[data-index="3"] .tool { background: #171717; color: #37ed99; font-family: monospace; }
[data-index="4"] .tool { background: #e2e9ff; color: #38418a; }
[data-index="6"] .tool { background: #2958de; font-size: 13cqw; color: white; }
[data-index="7"] .tool { background: #fbfbfb; color: #292c32; font-size: 12cqw; }
.piece .chip { width: max-content; max-width: 100%; margin: auto; border-radius: 30cqw; font-size: 6cqw; padding: 4cqw 8cqw; }
.chip i, .avatar, .workflow i { display: grid; place-items: center; font-style: normal; border-radius: 50%; background: #1a1b1c; color: white; width: 11cqw; height: 11cqw; }
.chip b, .tasks b, .status b, .print-label b { color: #168960; }
.chat header, .tasks div { justify-content: flex-start; }
.chat :deep(svg), .status :deep(svg) { width: 10cqw; height: 10cqw; color: #c96e46; }
.chat { background: #fffcf6; }
.chat span, .piece .bubble { background: #ede9e2; display: block; width: fit-content; padding: 3cqw 5cqw; border-radius: 6cqw 6cqw 0 6cqw; }
.chat span { margin: 0 0 5cqw auto; }
[data-index="1"] .chat svg { color: #b91c3c; }
[data-index="2"] .avatar { background: #3d65ff; }
[data-index="3"] .avatar { background: #6251bc; }
.piece .bubble { background: #3274f1; color: white; font-size: 7cqw; padding: 6cqw; }
[data-index="9"] .bubble { background: white; color: #121212; border-radius: 6cqw 6cqw 6cqw 0; }
.piece .memo { padding: 11cqw 8cqw; background: #fff1a8; border-radius: 1cqw; font: italic 7cqw/1.7 Georgia, serif; }
.memo strong { font-size: 11cqw; }
.file i { background: #cb4940; color: white; font-style: normal; padding: 6cqw 3cqw; border-radius: 2cqw; }
.wave { background: #f5c257; gap: .8cqw; border-radius: 4cqw; padding: 5cqw; height: 30cqw; }
.wave span { flex: 1; background: white; border-radius: 3cqw; }
.tasks div { display: flex; align-items: center; gap: 3cqw; border-top: .3cqw solid #ecece8; padding-block: 3cqw; }
.tasks b { font-size: 7cqw; }
.workflow { gap: 0; }
.workflow b { flex: 1; height: .9cqw; background: #676a62; }
.workflow i { width: 23cqw; height: 23cqw; font: 700 7cqw/1 monospace; background: white; color: #221d1a; }
.workflow i:nth-of-type(2) { color: white; background: #e2724a; font-size: 15cqw; }
.workflow i:last-child { color: #13744e; background: #bfeaba; font-size: 10cqw; }
.piece .folder {
  display: flex; align-items: flex-end; width: 77cqw; height: 56cqw; padding: 5cqw; margin: auto;
  background: linear-gradient(#9dd8ff,#379feb); border-radius: 4cqw; font: 600 6cqw monospace; color: #104b7a;
  box-shadow: inset 0 13cqw #4895ca, inset 0 15cqw #bddffe, 0 4cqw 6cqw #1112;
  clip-path: polygon(0 0, 30% 0, 39% 10%, 100% 10%, 100% 100%, 0 100%);
}
.print { background: #fff; }
.print img { width: 100%; aspect-ratio: 1.42; object-fit: cover; display: block; }
.print-label { padding: 4cqw; }
:is([data-index="1"],[data-index="7"]) .print { padding: 4cqw; border-radius: .7cqw; }
:is([data-index="1"],[data-index="7"]) .print-label { padding: 4cqw 0 0; }
:is([data-index="0"],[data-index="4"]) .print img { aspect-ratio: 1; }
[data-index="3"] .print { border-radius: 50%; }
[data-index="3"] .print img { aspect-ratio: 1; }
[data-index="8"] .print { width: 74cqw; margin: auto; border-radius: 38cqw 38cqw 3cqw 3cqw; }
[data-index="8"] .print img { aspect-ratio: .78; }
[data-index="9"] .print { padding: 4cqw 0; background: #171717; border-radius: 0; }
.panel svg { display: block; width: 100%; }
.panel strong { font-size: 12cqw; letter-spacing: -.06em; }
.trace div { display: flex; align-items: center; gap: 3cqw; margin-top: 2cqw; }
.trace b { color: #258968; }
.trace small { margin-left: auto; color: #717171; }
.panel .workflow i { background: #eeece6; color: #222; font-size: 8cqw; }
.panel .workflow i:nth-of-type(2) { color: white; background: #222; }
.spark { color: #225abe; }
[data-index="6"] .spark { color: #127563; }
.strip { margin-top: 4cqw; }
.strip div, .bars { display: flex; gap: 1cqw; margin-top: 2cqw; }
.strip i, .bars i { flex: 1; height: 6cqw; border-radius: 1cqw; background: #32bb8e; }
.strip .gap { background: #f16a48; }
.panel .status :deep(svg) { width: 11cqw; height: 11cqw; }
.status b { margin-left: auto; }
.pie { background: conic-gradient(#e17650 45%,#537def 45% 80%,#ffd551 80%); width: 40cqw; height: 40cqw; border-radius: 50%; mask-image: radial-gradient(circle, transparent 43%, black 44%); }
.pie.cache { background: conic-gradient(#509d85 74%,#eaeee8 74%); }
.legend span:nth-of-type(1) {color:#b85b35}
.legend span:nth-of-type(2) {color:#4268ba}
.legend span:nth-of-type(3) {color:#99740e}
.ledger div { padding-block: 2cqw; font-weight: 400; }
.ledger strong { display: block; text-align: right; border-top: .5cqw dashed #a1a09b; margin-top: 3cqw; }
.receipt { border-radius: 0; font-family: monospace; }
.bars { align-items: flex-end; height: 37cqw; }
.bars i { border-radius: 1cqw 1cqw 0 0; background: #4685eb; transform-origin: bottom; }
[data-index="9"] .bars i { background: #ee845b; }
.meter { height: 4cqw; margin-top: 5cqw; background: linear-gradient(90deg,#337cca 32%, #edf1f4 32%); border-radius: 4cqw; }
@media (prefers-reduced-motion:no-preference) {
  .bars i { animation: rise .65s ease-out backwards; }
  .terminal code::after { animation: blink 1.3s steps(2) infinite; }
  .route { stroke-dasharray: 27 165; animation: pass 2.8s linear infinite; }
}
@keyframes rise { from { transform: scaleY(0); } }
@keyframes blink { 50% { opacity: 0; } }
@keyframes pass { to { stroke-dashoffset: -192; } }
</style>
