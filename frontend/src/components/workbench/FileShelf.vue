<template>
  <div class="wb-stack">
    <input v-if="lib.files.length" id="studio-file-search" class="wb-input" type="search" v-model.trim="query"
      :aria-label="t('workbench.fileSearch')" :placeholder="t('workbench.fileSearch')" />
    <div v-if="page.busy" class="wb-empty" role="status">{{ t('common.loading') }}</div>
    <div v-else-if="!visible.length" class="wb-empty">
      <Icon name="inbox" size="xl" />{{ t('workbench.noFiles') }}
    </div>
    <div v-else class="wb-gallery">
      <MediaCard v-for="file in visible" :key="file.id" :asset="file" :slot-input="slotInput"
        :removable="!slotInput" :auto="file.kind === 'image' && file.size <= 1024 * 1024" />
    </div>
    <PageControls :page="page.page" :total="page.total" @go="lib.listFiles($event, page.kind)" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Input } from '@/api/workbench'
import Icon from '@/components/icons/Icon.vue'
import { useWorkbench } from './useWorkbench'
import PageControls from './PageControls.vue'
import MediaCard from './MediaCard.vue'

defineProps<{ slotInput?: Input }>()
const { t } = useI18n()
const lib = useWorkbench().collection
const page = lib.filePage
const query = ref('')
const visible = computed(() => lib.files.filter(file => file.name.toLowerCase().includes(query.value.toLowerCase())))
</script>
