<template>
  <section class="wb-stack">
    <div class="wb-between">
      <input class="wb-input wb-grow" v-model="graph.name" maxlength="100" :aria-label="t('workbench.graph.name')" />
      <div class="wb-row">
        <button class="wb-btn wb-choice" @click="arrange"><Icon name="grid" size="sm" />{{ t('workbench.graph.arrange') }}</button>
        <button class="wb-btn" @click="picker?.click()"><Icon name="upload" size="sm" />{{ t('workbench.graph.import') }}</button>
        <input ref="picker" type="file" accept=".json,application/json" hidden @change="importFile" />
        <button class="wb-btn" @click="exportFile"><Icon name="download" size="sm" />{{ t('workbench.export') }}</button>
        <button class="wb-btn wb-primary" :disabled="lib.saving || !lib.loadedDrafts" data-action="save-canvas" @click="save">
          <Icon name="cloud" />{{ t('workbench.save') }}
        </button>
      </div>
    </div>
    <div class="wb-card wb-stack">
      <div class="wb-between">
        <div class="wb-row">
          <button v-for="type in types" :key="type" class="wb-btn wb-choice" :data-action="'add-' + type"
            :disabled="graph.nodes.length >= maxNodes || (type !== 'input' && !s.options.some(o => o.kind === type))" @click="add(type)">
            <Icon name="plus" size="sm" />{{ t('workbench.kind.' + type) }}
          </button>
        </div>
        <div class="wb-row">
          <button class="wb-btn" :disabled="zoom <= 50" :aria-label="t('workbench.graph.out')" @click="zoom -= 10">−</button>
          <button class="wb-btn" @click="zoom = 100">{{ zoom }}%</button>
          <button class="wb-btn" :disabled="zoom >= 150" :aria-label="t('workbench.graph.in')" @click="zoom += 10">+</button>
          <button v-if="lib.drafts.canvas" class="wb-btn" @click="restore">{{ t('workbench.restore') }}</button>
          <button v-if="graph.nodes.length" class="wb-btn wb-danger" @click="pending = empty()">{{ t('workbench.graph.clear') }}</button>
        </div>
      </div>
      <small>{{ t('workbench.graph.hint') }}</small>
      <div class="wb-row" v-if="graph.nodes.length" data-action="order">
        <small>{{ t('workbench.sequence') }}</small>
        <span class="wb-pill">{{ order.map(number).join(' → ') }}</span>
      </div>
      <p v-if="linking" class="wb-banner" role="status">
        {{ t('workbench.graph.connectHint') }}<button class="wb-btn" @click="linking = ''">{{ t('common.cancel') }}</button>
      </p>
      <div ref="viewport" class="wb-viewport" tabindex="0" @keydown.esc="linking = ''">
        <div v-if="!graph.nodes.length" class="wb-empty wb-board-empty">
          <Icon name="cube" size="xl" />
          <h3>{{ t('workbench.graph.start') }}</h3>
          <button class="wb-btn wb-choice" @click="preset">{{ t('workbench.graph.template') }}</button>
        </div>
        <div v-else :style="{ width: width * scale + 'px', height: height * scale + 'px', overflow: 'hidden' }">
          <div class="wb-plane" :style="{ width: width + 'px', height: height + 'px', transform: 'scale(' + scale + ')' }">
            <svg class="wb-edges" :width="width" :height="height" aria-hidden="true">
              <defs><marker id="wb-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto">
                <path d="M0 0L8 4L0 8Z" fill="currentColor" />
              </marker></defs>
              <path v-for="edge in graph.edges" :key="edge.from + ':' + edge.to" :d="curve(edge)" fill="none" stroke="currentColor"
                stroke-width="2" marker-end="url(#wb-arrow)" />
            </svg>
            <div v-for="(node, index) in graph.nodes" :key="node.id" class="wb-node" :class="{ 'wb-linking': linking === node.id }"
              :style="{ width: nodeWidth + 'px', height: nodeHeight + 'px', left: node.x + 'px', top: node.y + 'px' }">
              <div class="wb-between">
                <button class="wb-grip" :title="t('workbench.graph.drag')" @pointerdown="startDrag($event, node)"
                  @pointermove="move($event, node)" @pointerup="drag = undefined" @pointercancel="drag = undefined"
                  @keydown="keyMove($event, node)">
                  <Icon name="grid" size="sm" />{{ index + 1 }} · {{ t('workbench.kind.' + node.kind) }}
                </button>
                <button class="wb-btn" :aria-label="t('workbench.remove')" @click="remove(node)"><Icon name="x" /></button>
              </div>
              <textarea class="wb-input" data-node-prompt v-model="node.prompt" :aria-label="t('workbench.prompt')"
                :placeholder="t(node.kind === 'input' ? 'workbench.graph.source' : 'workbench.graph.instruction')" />
              <div class="wb-node-state">
                <button v-if="node.jobId" class="wb-btn wb-link" @click="inspect(node)">
                  <Icon name="eye" size="sm" />{{ result(node) ? t('workbench.status.' + result(node)?.status) : t('workbench.graph.job') }}
                </button>
                <small v-else>{{ t('workbench.graph.sources', { n: inputs(node).length }) }}</small>
              </div>
              <div class="wb-between">
                <button class="wb-btn wb-choice" data-action="connect" :aria-pressed="linking === node.id" @click="connect(node)">
                  <Icon name="link" size="sm" />{{ t('workbench.graph.link') }}
                </button>
                <button v-if="node.kind !== 'input'" class="wb-btn wb-link" data-action="run-node" @click="run(node)">
                  {{ t('workbench.graph.run') }}<Icon name="arrowRight" size="sm" />
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
      <div v-if="graph.edges.length" class="wb-row">
        <small>{{ t('workbench.graph.disconnect') }}</small>
        <button v-for="(edge, i) in graph.edges" :key="edge.from + ':' + edge.to" class="wb-btn wb-choice"
          @click="graph.edges.splice(i, 1)">
          {{ number(edge.from) }} → {{ number(edge.to) }} <Icon name="x" size="sm" />
        </button>
      </div>
    </div>
    <BaseDialog :show="!!pending" width="narrow" :title="t('workbench.graph.replace')" @close="pending = undefined">
      <p>{{ t('workbench.replaceHint') }}</p>
      <template #footer>
        <button class="btn btn-secondary" @click="pending = undefined">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" @click="replace">{{ t('workbench.graph.replace') }}</button>
      </template>
    </BaseDialog>
    <BaseDialog :show="!!display" :title="t('workbench.details')" @close="displayId = undefined">
      <div v-if="display" class="wb wb-stack">
        <div class="wb-break">{{ display.model }} · {{ t('workbench.status.' + display.status) }}</div>
        <p v-if="settledText(display)" class="wb-prose">{{ settledText(display) }}</p>
        <MediaCard v-for="file in display.assets" :key="file.id" :asset="file" />
        <JobSettlement :job="display" />
        <small class="wb-break">{{ t('workbench.jobId') }} · {{ display.id }}</small>
      </div>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { settledText, type Attachment } from '@/api/workbench'
import { useWorkbench } from './useWorkbench'
import { download, failure, isActive } from './creation'
import MediaCard from './MediaCard.vue'
import JobSettlement from './JobSettlement.vue'
import { canConnect, maxNodes, nodeHeight, nodeWidth, parseGraph, position, types,
  type CanvasNode, type Edge, type Graph, type NodeKind } from './graph'

const { t } = useI18n()
const s = useWorkbench()
const lib = s.collection
const empty = (): Graph => ({ name: t('workbench.graph.name'), nodes: [], edges: [] })
const graph = ref<Graph>(empty())
const pending = ref<Graph>()
const displayId = ref<string>()
const display = computed(() => displayId.value ? lib.tracked.get(displayId.value) : undefined)
const viewport = ref<HTMLElement>()
const picker = ref<HTMLInputElement>()
const linking = ref('')
const zoom = ref(100)
const scale = computed(() => zoom.value / 100)
const width = computed(() => Math.max(380, ...graph.value.nodes.map(node => node.x + nodeWidth + 26)))
const height = computed(() => Math.max(450, ...graph.value.nodes.map(node => node.y + nodeHeight + 26)))
let revision = 0
const drag = ref<{ id: string; x: number; y: number }>()
const number = (id: string) => graph.value.nodes.findIndex(n => n.id === id) + 1
const find = (id: string) => graph.value.nodes[number(id) - 1]
const inputs = (node: CanvasNode) => graph.value.edges.filter(edge => edge.to === node.id).map(edge => find(edge.from))
const result = (node: CanvasNode) => node.jobId ? lib.tracked.get(node.jobId) : undefined
const order = computed(() => {
  const ordered = new Set<string>()
  function visit(node: CanvasNode) {
    if (ordered.has(node.id)) return
    inputs(node).forEach(visit)
    ordered.add(node.id)
  }
  graph.value.nodes.forEach(visit)
  return Array.from(ordered)
})

function curve(edge: Edge) {
  const start = find(edge.from)
  const end = find(edge.to)
  const x = start.x + nodeWidth
  const y = start.y + nodeHeight / 2
  const target = end.y + nodeHeight / 2
  const gap = Math.max(30, Math.abs(end.x - x) / 2)
  return 'M' + x + ',' + y + ' C' + (x + gap) + ',' + y + ' ' + (end.x - gap) + ',' + target + ' ' + end.x + ',' + target
}
function startDrag(event: PointerEvent, node: CanvasNode) {
  if (event.button !== 0) return
  const handle = event.currentTarget as HTMLElement
  handle.setPointerCapture(event.pointerId)
  drag.value = { id: node.id, x: event.clientX / scale.value - node.x, y: event.clientY / scale.value - node.y }
}
const limit = (value: number) => Math.max(0, Math.min(8000, Math.round(value)))
function move(event: PointerEvent, node: CanvasNode) {
  if (drag.value?.id !== node.id) return
  node.x = limit(event.clientX / scale.value - drag.value.x)
  node.y = limit(event.clientY / scale.value - drag.value.y)
}
function keyMove(e: KeyboardEvent, node: CanvasNode) {
  if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(e.key)) return
  e.preventDefault()
  node.x = limit(node.x + (e.key === 'ArrowLeft' ? -16 : e.key === 'ArrowRight' ? 16 : 0))
  node.y = limit(node.y + (e.key === 'ArrowUp' ? -16 : e.key === 'ArrowDown' ? 16 : 0))
}
function add(kind: NodeKind) {
  if (graph.value.nodes.length >= maxNodes) return
  const node = { id: crypto.randomUUID(), kind, prompt: '', ...position(graph.value.nodes.length) }
  graph.value.nodes.push(node)
  void nextTick(() => {
    if (!viewport.value) return
    viewport.value.scrollLeft = (node.x - 20) * scale.value
    viewport.value.scrollTop = (node.y - 20) * scale.value
  })
}
function remove(node: CanvasNode) {
  graph.value.nodes = graph.value.nodes.filter(n => n.id !== node.id)
  graph.value.edges = graph.value.edges.filter(edge => edge.from !== node.id && edge.to !== node.id)
  linking.value = ''
}
function connect(node: CanvasNode) {
  const from = linking.value
  if (!from) {
    linking.value = node.id
    return
  }
  linking.value = ''
  if (from === node.id) return
  if (!canConnect(graph.value, from, node.id)) return s.report('edge')
  graph.value.edges.push({ from, to: node.id })
  s.error = ''
}
function arrange() {
  graph.value.nodes.forEach((node, i) => Object.assign(node, position(i)))
}
function preset() {
  add('input')
  add('text')
  const [source, writer] = graph.value.nodes
  writer.prompt = t('workbench.graph.templateTask')
  graph.value.edges.push({ from: source.id, to: writer.id })
}
async function fetchResult(node: CanvasNode) {
  if (!node.jobId) return
  const id = node.jobId
  if (lib.retiredJobs.has(id)) return s.report('notFound')
  try {
    const job = await s.api.job(id)
    if (id !== node.jobId || id !== job.id || job.kind !== node.kind) return
    lib.tracked.set(id, job)
    return job
  } catch (err) {
    if (failure(err) === 'notFound') lib.forgetJob(id)
    s.report(failure(err))
  }
}
async function inspect(node: CanvasNode) {
  displayId.value = (await fetchResult(node))?.id
}
async function run(node: CanvasNode) {
  if (node.kind === 'input' || s.locked) return
  if (node.jobId) {
    const previous = result(node) ?? await fetchResult(node)
    if (previous?.can_recover === true) {
      displayId.value = previous.id
      return
    }
    if (!previous) return
    if (isActive(previous) || previous.status === 'unknown' || previous.billing_status === 'pending') return s.report('waiting')
  }
  const text: string[] = []
  const attachments: Attachment[] = []
  for (const source of inputs(node)) {
    if (source.kind === 'input') {
      if (!source.prompt.trim()) return s.report('waiting')
      text.push(source.prompt.trim())
      continue
    }
    const job = result(source) ?? await fetchResult(source)
    if (!job && source.jobId) return
    if (!job || job.status !== 'succeeded') return s.report('waiting')
    if (source.kind === 'text') {
      const answer = settledText(job)
      if (!answer) return s.report('waiting')
      text.push(answer)
    } else {
      const asset = job.assets?.[0]
      if (!asset) return s.report('waiting')
      lib.known[asset.id] = asset
      const role = node.kind === 'image' ? 'image' : node.kind === 'video' ? 'first_frame' : 'reference_video'
      if (attachments.some(a => a.role === role)) return s.report('edge')
      attachments.push({ id: asset.id, role })
    }
  }
  text.push(node.prompt.trim())
  s.stage({ kind: node.kind, prompt: text.filter(Boolean).join('\n\n'), attachments }, job => {
    node.jobId = job.id
  })
}
function load(data: unknown) {
  const parsed = parseGraph(data)
  if (!parsed) return s.report('graph')
  pending.value = parsed
  if (!graph.value.nodes.length) replace()
}
function replace() {
  if (!pending.value) return
  graph.value = pending.value
  pending.value = undefined
  linking.value = ''
  revision = lib.drafts.canvas?.revision ?? 0
}
function restore() {
  load(lib.drafts.canvas?.data)
}
watch(() => lib.loadedDrafts, loaded => {
  if (loaded && lib.drafts.canvas && !graph.value.nodes.length) restore()
}, { immediate: true })
async function save() {
  if (revision !== (lib.drafts.canvas?.revision ?? 0)) return s.report('conflict')
  if (await s.save('canvas', graph.value)) revision = lib.drafts.canvas?.revision ?? 0
}
function exportFile() {
  download(new Blob([JSON.stringify(graph.value, null, 2)], { type: 'application/json' }), graph.value.name + '.json')
}
async function importFile() {
  const file = picker.value?.files?.[0]
  if (!file || !picker.value) return
  picker.value.value = ''
  if (file.size > 256 * 1024) return s.report('draftSize')
  try {
    load(JSON.parse(await file.text()))
  } catch {
    s.report('graph')
  }
}
</script>
