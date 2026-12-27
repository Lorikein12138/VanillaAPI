<template>
  <section class="wb-stack">
    <div class="wb-between">
      <div>
        <h2>{{ t('workbench.tools') }}</h2>
        <small>{{ t('workbench.toolsHint') }}</small>
      </div>
      <button v-if="active" class="wb-btn wb-choice" @click="active = ''">
        <Icon name="grid" size="sm" />{{ t('workbench.allTools') }}
      </button>
    </div>
    <template v-if="!active">
      <div class="wb-tool-special">
        <button v-if="hasText" class="wb-card wb-launch" data-tool="agent" @click="active = 'agent'">
          <Icon name="sparkles" size="xl" /><span><b>{{ t('workbench.agent') }}</b><small>{{ t('workbench.agentHint') }}</small></span><Icon name="arrowRight" />
        </button>
        <button v-if="hasText" class="wb-card wb-launch" data-tool="roles" @click="active = 'roles'">
          <Icon name="userCircle" size="xl" /><span><b>{{ t('workbench.roles') }}</b><small>{{ t('workbench.rolesHint') }}</small></span><Icon name="arrowRight" />
        </button>
        <button v-if="hasText" class="wb-card wb-launch" data-tool="team" @click="active = 'team'">
          <Icon name="users" size="xl" /><span><b>{{ t('workbench.team') }}</b><small>{{ t('workbench.teamHint') }}</small></span><Icon name="arrowRight" />
        </button>
        <button class="wb-card wb-launch" data-tool="connections" @click="active = 'connections'">
          <Icon name="link" size="xl" /><span><b>{{ t('workbench.connections') }}</b><small>{{ t('workbench.appHint') }}</small></span><Icon name="arrowRight" />
        </button>
      </div>
      <div class="wb-row">
        <button class="wb-btn wb-choice" :aria-pressed="!filter" @click="filter = undefined">{{ t('workbench.all') }}</button>
        <button v-for="kind in kinds" :key="kind" class="wb-btn wb-choice" :aria-pressed="filter === kind" @click="filter = kind">
          {{ t('workbench.kind.' + kind) }}
        </button>
        <input v-model="search" type="search" class="wb-input wb-grow" :aria-label="t('workbench.findTool')" :placeholder="t('workbench.findTool')" />
      </div>
      <div v-if="available.length" class="wb-tool-list">
        <button v-for="tool in available" :key="tool.id" :data-tool="tool.id" class="wb-card wb-tool"
          @click="active = tool.id">
          <div class="wb-between"><KindArt :kind="tool.kind" /><small>{{ t('workbench.kind.' + tool.kind) }}</small></div>
          <b>{{ t('workbench.template.' + tool.id) }}</b>
          <small>{{ t('workbench.task.' + tool.id) }}</small>
        </button>
      </div>
      <div class="wb-empty" v-else>{{ t('workbench.noTools') }}</div>
    </template>
    <KeepAlive>
      <RolePanel v-if="active === 'roles'" />
      <TeamPanel v-else-if="active === 'team'" />
      <AgentPanel v-else-if="active === 'agent'" />
      <ConnectionPanel v-else-if="active === 'connections'" />
    </KeepAlive>
    <div v-if="current" class="wb-card wb-stack">
      <div class="wb-between">
        <h3>{{ t('workbench.template.' + current.id) }}</h3>
        <span class="wb-pill">{{ t('workbench.kind.' + current.kind) }}</span>
      </div>
      <p class="wb-muted">{{ t('workbench.task.' + current.id) }}</p>
      <div class="wb-row">
        <button v-for="(direction, i) in directions" :key="direction" class="wb-btn wb-choice"
          :aria-pressed="draft.direction === i" @click="draft.direction = i">{{ direction }}</button>
      </div>
      <label for="tool-brief">{{ t('workbench.brief') }}</label>
      <textarea id="tool-brief" v-model="draft.brief" class="wb-input" rows="5" :placeholder="t('workbench.briefHint')" />
      <div class="wb-tool-special">
        <label class="wb-stack">{{ t('workbench.audience') }}
          <input v-model="draft.audience" class="wb-input" :placeholder="t('workbench.audienceHint')" />
        </label>
        <label class="wb-stack">{{ t('workbench.style') }}
          <input v-model="draft.style" class="wb-input" :placeholder="t('workbench.styleHint')" />
        </label>
      </div>
      <div class="wb-summary">
        <label v-for="(step, i) in steps" :key="step" class="wb-between">
          <span>{{ i + 1 }} · {{ step }}</span>
          <input class="wb-input wb-grow" :data-step="i" v-model="draft.steps[i]" :placeholder="t('workbench.stepHint')" />
        </label>
      </div>
      <div class="wb-between">
        <small>{{ t('workbench.toolsHint') }}</small>
        <button class="wb-btn wb-primary" data-action="stage-tool" :disabled="!draft.brief.trim()" @click="stage">
          {{ t('workbench.stage') }}<Icon name="arrowRight" />
        </button>
      </div>
      <div v-if="output" class="wb-stack wb-footer">
        <div class="wb-between">
          <h3>{{ t('workbench.nextStep') }}</h3>
          <span class="wb-pill">{{ t('workbench.status.' + output.status) }}</span>
        </div>
        <TextProgress :job="output" />
        <p v-if="text" class="wb-prose wb-preview">{{ text }}</p>
        <div class="wb-row" v-if="text">
          <button v-for="next in nextOptions" :key="next.operation" class="wb-btn wb-choice"
            @click="s.stage({ kind: next.kind, optionId: next.id, prompt: text })">
            {{ t('workbench.operation.' + next.operation) }}<Icon name="arrowRight" size="sm" />
          </button>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { kinds, settledText, type Kind, type Option } from '@/api/workbench'
import TextProgress from './TextProgress.vue'
import { useWorkbench } from './useWorkbench'
import KindArt from './KindArt.vue'
import RolePanel from './RolePanel.vue'
import TeamPanel from './TeamPanel.vue'
import AgentPanel from './AgentPanel.vue'
import ConnectionPanel from './ConnectionPanel.vue'

const { t } = useI18n()
const s = useWorkbench()
const active = ref('')
const search = ref('')
const filter = ref<Kind>()
const hasText = computed(() => s.options.some(item => item.kind === 'text'))
const templates: { id: string; kind: Kind; operation?: Option['operation'] }[] = [
  ...['storyboard', 'localize', 'highlights', 'drama', 'presenter', 'commerce', 'comic',
    'deck', 'research', 'podcast', 'article', 'fiction'].map(id => ({ id, kind: 'text' as const })),
  ...['poster', 'product', 'portrait'].map(id => ({ id, kind: 'image' as const })),
  { id: 'retouch', kind: 'image', operation: 'edit' },
  { id: 'foley', kind: 'audio', operation: 'audio' },
  { id: 'ambience', kind: 'audio', operation: 'audio' },
  { id: 'motion', kind: 'video' },
  { id: 'short', kind: 'video' }
]
const available = computed(() => templates.filter(item => (!filter.value || item.kind === filter.value) &&
  (t('workbench.template.' + item.id) + t('workbench.task.' + item.id)).toLowerCase().includes(search.value.toLowerCase().trim()) &&
  s.options.some(opt => opt.kind === item.kind && (!item.operation || opt.operation === item.operation))))
const current = computed(() => templates.find(item => item.id === active.value))
const drafts = reactive(Object.fromEntries(templates.map(tool => [tool.id,
  { brief: '', audience: '', style: '', direction: 0, steps: [] as string[], jobId: '' }
])))
const draft = computed(() => drafts[active.value])
const directions = computed(() => t('workbench.directions.' + active.value).split('/'))
const steps = computed(() => t('workbench.steps.' + active.value).split('/'))
const output = computed(() => s.collection.tracked.get(draft.value.jobId))
const text = computed(() => settledText(output.value))
const nextOptions = computed(() => s.options.filter((opt, i, all) =>
  ['image', 'tts', 'video'].includes(opt.operation) && all.findIndex(item => item.operation === opt.operation) === i))
function stage() {
  const tool = current.value
  if (!tool) return
  const { brief, audience, style, direction, steps: notes } = draft.value
  const prompt = [
    t('workbench.task.' + tool.id),
    directions.value[direction],
    brief.trim(),
    audience.trim() && t('workbench.audience') + ' · ' + audience.trim(),
    style.trim() && t('workbench.style') + ' · ' + style.trim(),
    ...steps.value.map((step, i) => notes[i]?.trim() && step + ' · ' + notes[i].trim())
  ].filter(Boolean).join('\n\n')
  const match = s.options.find(opt => opt.operation === tool.operation)
  s.stage({ kind: tool.kind, prompt, optionId: match?.id },
    tool.kind === 'text' ? job => { drafts[tool.id].jobId = job.id } : undefined)
}
</script>
