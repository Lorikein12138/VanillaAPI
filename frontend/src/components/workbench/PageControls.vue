<template>
  <div v-if="page > 1 || total > pageSize" class="wb-row wb-pagination">
    <button class="wb-btn wb-choice" :disabled="page === 1" :aria-label="t('workbench.previous')" @click="emit('go', page - 1)">
      <Icon name="chevronLeft" />
    </button>
    {{ page }} / {{ Math.max(1, Math.ceil(total / pageSize)) }}
    <button class="wb-btn wb-choice" :disabled="page * pageSize >= total" :aria-label="t('workbench.next')" @click="emit('go', page + 1)">
      <Icon name="chevronRight" />
    </button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { pageSize } from './creation'
defineProps<{ page: number; total: number }>()
const emit = defineEmits<{ go: [page: number] }>()
const { t } = useI18n()
</script>
