<template>
  <div class="wb-media">
    <div v-if="url" class="wb-player">
      <img v-if="asset.kind === 'image'" :src="url" :alt="asset.name" @error="failed = true" />
      <audio v-else-if="asset.kind === 'audio'" :src="url" controls :aria-label="asset.name" @error="failed = true" />
      <video v-else :src="url" controls playsinline :aria-label="asset.name" @error="failed = true"></video>
    </div>
    <button v-else class="wb-preview-btn" :disabled="loading || expired" @click="load(false)">
      <KindArt :kind="asset.kind" />
      <span><Icon name="eye" />{{ t(expired ? 'workbench.expired' : loading ? 'common.loading' : 'workbench.preview') }}</span>
    </button>
    <div class="wb-stack wb-caption">
      <div class="wb-between">
        <b class="wb-break">{{ asset.name }}</b>
        <button class="wb-btn" :aria-label="t('workbench.download')" :title="t('workbench.download')" :disabled="loading || expired" @click="load(true)">
          <Icon name="download" />
        </button>
      </div>
      <small>{{ formatBytes(asset.size) }}<template v-if="!hideExpiry"> · {{ t('workbench.expires', { time: date(asset.expires_at) }) }}</template></small>
      <small v-if="failed" class="wb-danger" role="alert">{{ t('workbench.error.preview') }}</small>
      <div class="wb-row">
        <button v-if="slotInput" class="wb-btn wb-primary" :disabled="expired || selected"
          :data-asset="asset.id" @click="s.attach(asset, slotInput)">{{ t(selected ? 'workbench.selected' : 'workbench.choose') }}</button>
        <template v-else-if="!s.recordsOnly && !expired">
          <button v-for="item in uses" :key="item.role + item.kind" class="wb-btn wb-choice"
            @click="s.stage({ kind: item.kind, prompt: '', optionId: item.id, attachments: [{ id: asset.id, role: item.role }] })">
            <Icon name="arrowRight" size="sm" />{{ t('workbench.reuse.' + item.role) }}
          </button>
        </template>
        <button v-if="removable" class="wb-btn wb-danger" @click="s.collection.deleting = { type: 'assets', id: asset.id, name: asset.name }">
          <Icon name="trash" size="sm" />{{ t('workbench.remove') }}
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Asset, Input } from '@/api/workbench'
import { formatBytes } from '@/utils/format'
import Icon from '@/components/icons/Icon.vue'
import { useWorkbench } from './useWorkbench'
import { date, download, failure } from './creation'
import KindArt from './KindArt.vue'

const props = defineProps<{ asset: Asset; removable?: boolean; slotInput?: Input; auto?: boolean; hideExpiry?: boolean }>()
const s = useWorkbench()
const { t } = useI18n()
const url = ref('')
const loading = ref(false)
const failed = ref(false)
const expired = computed(() => Date.parse(props.asset.expires_at) <= Date.now())
const selected = computed(() => s.input.assets.some(a => a.id === props.asset.id))
const uses = computed(() => {
  const seen = new Set<string>()
  return s.options.flatMap(option => option.inputs.filter(slot => {
    const key = option.kind + slot.role
    if (slot.kind !== props.asset.kind || seen.has(key)) return false
    seen.add(key)
    return true
  }).map(slot => ({ id: option.id, role: slot.role, kind: option.kind })))
})
let bytes: Blob | undefined
let revision = 0
async function load(save: boolean) {
  if (loading.value || expired.value) return
  const request = ++revision
  loading.value = true
  failed.value = false
  try {
    const data = bytes ?? await s.api.content(props.asset.id)
    if (request !== revision) return
    if (!data.size || !data.type.startsWith(props.asset.kind + '/') || data.type === 'image/svg+xml') {
      failed.value = true
      return
    }
    if (save) download(data, props.asset.name)
    else {
      bytes = data
      url.value = URL.createObjectURL(data)
    }
  } catch (err) {
    if (request !== revision) return
    if (failure(err) === 'notFound') {
      release()
      s.collection.forgetFile(props.asset.id)
      s.report('notFound')
    } else failed.value = true
  } finally {
    if (request === revision) loading.value = false
  }
}
function release() {
  ++revision
  if (url.value) URL.revokeObjectURL(url.value)
  url.value = ''
  loading.value = false
  bytes = undefined
}
watch(() => props.asset.id, () => {
  release()
  if (props.auto) void load(false)
}, { immediate: true })
onUnmounted(release)
</script>
