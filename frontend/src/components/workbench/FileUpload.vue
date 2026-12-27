<template>
  <input type="file" hidden ref="picker" :accept="accept" @change="upload" />
  <button class="wb-btn wb-choice" :disabled="s.collection.uploading" @click="picker?.click()">
    <Icon name="upload" size="sm" />{{ t(s.collection.uploading ? 'common.loading' : 'workbench.upload') }}
  </button>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Input } from '@/api/workbench'
import Icon from '@/components/icons/Icon.vue'
import { fileTypes } from './creation'
import { useWorkbench } from './useWorkbench'
const props = defineProps<{ slotInput?: Input }>()
const picker = ref<HTMLInputElement>()
const { t } = useI18n()
const s = useWorkbench()
const accept = computed(() => (props.slotInput ? fileTypes[props.slotInput.kind] : [...fileTypes.image, ...fileTypes.video]).join(','))
async function upload() {
  const file = picker.value?.files?.[0]
  if (!file || !picker.value || s.recordsOnly) return
  picker.value.value = ''
  const slot = props.slotInput
  const result = await s.collection.upload(file, slot)
  if (result && slot) s.attach(result, slot)
}
</script>
