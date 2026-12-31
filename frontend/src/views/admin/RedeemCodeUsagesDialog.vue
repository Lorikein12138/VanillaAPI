<template>
  <BaseDialog
    :show="true"
    :title="t('admin.redeem.usageTitle', { code: code.code })"
    width="wide"
    close-on-click-outside
    @close="emit('close')"
  >
    <p v-if="loading" class="py-8 text-center text-gray-500">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="py-8 text-center text-red-600 dark:text-red-400">
      {{ t('admin.redeem.failedToLoadUsages') }}
    </p>
    <p v-else-if="!usages?.items.length" class="py-8 text-center text-gray-500">
      {{ t('admin.redeem.noUsages') }}
    </p>
    <template v-else>
      <ul class="divide-y divide-gray-100 dark:divide-dark-700">
        <li v-for="usage in usages.items" :key="usage.id" class="flex items-center justify-between gap-3 py-3">
          <div class="min-w-0">
            <p class="break-all text-sm font-medium text-gray-900 dark:text-white">
              {{ usage.user_email || t('admin.redeem.userPrefix', { id: usage.user_id }) }}
            </p>
            <p class="text-xs text-gray-500 dark:text-dark-400">{{ formatDateTime(usage.used_at) }}</p>
          </div>
          <span class="text-sm font-medium text-green-700 dark:text-green-400">
            +{{ getSiteCurrencySymbol() }}{{ usage.value.toFixed(2) }}
          </span>
        </li>
      </ul>
      <Pagination
        v-if="usages.total > usages.page_size"
        :page="usages.page"
        :total="usages.total"
        :page-size="usages.page_size"
        :show-page-size-selector="false"
        @update:page="loadUsages"
      />
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import type { PaginatedResponse, RedeemCode, RedeemCodeUsage } from '@/types'
import { formatDateTime } from '@/utils/format'
import { getSiteCurrencySymbol } from '@/utils/siteCurrency'

const props = defineProps<{ code: RedeemCode }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const usages = ref<PaginatedResponse<RedeemCodeUsage>>()
const loading = ref(false)
const failed = ref(false)

async function loadUsages(page: number) {
  if (loading.value) return
  loading.value = true
  failed.value = false
  try {
    usages.value = await adminAPI.redeem.getUsages(props.code.id, page, 20)
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(() => loadUsages(1))
</script>
