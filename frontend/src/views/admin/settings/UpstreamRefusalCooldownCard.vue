<template>
  <section class="card" aria-labelledby="upstream-refusal-title">
    <header class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 id="upstream-refusal-title" class="text-lg font-serif font-normal text-gray-950 dark:text-white">
        {{ tr('title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ tr('description') }}</p>
    </header>

    <div class="space-y-6 px-6 py-4">
      <p v-if="loadingConfig" role="status" class="text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</p>
      <div v-if="configError" id="refusal-config-error" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-red-700 dark:text-red-400">
        {{ configError }}
        <button v-if="!form" type="button" class="btn btn-secondary btn-sm" @click="loadConfig">{{ tr('refresh') }}</button>
        <button v-if="conflict" type="button" class="btn btn-secondary btn-sm" :disabled="loadingConfig" @click="confirmReload = true">{{ tr('reload') }}</button>
      </div>
      <form v-if="form" id="upstream-refusal-form" novalidate class="space-y-5" @submit.stop.prevent="save">
        <fieldset :disabled="saving" class="space-y-4 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
          <legend class="px-1.5 text-sm font-semibold text-gray-900 dark:text-white">{{ tr('triggerTitle') }}</legend>
          <div class="space-y-2">
            <label for="refusal-mode" class="input-label">{{ tr('mode') }}</label>
            <Select id="refusal-mode" v-model="form.mode" class="max-w-64" :options="modeOptions" :disabled="saving" :aria-label="tr('mode')" />
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ tr(`modeHelp.${form.mode}`) }}</p>
          </div>
          <fieldset class="space-y-2">
            <legend class="input-label">{{ tr('categoriesTitle') }}</legend>
            <div class="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
              <label v-for="category in categories" :key="category" class="flex items-center gap-2 text-sm">
                <input v-model="form.categories" type="checkbox" :value="category" class="checkbox" />
                {{ tr(`category.${category}`) }}
              </label>
            </div>
          </fieldset>
          <div class="grid gap-4 xl:grid-cols-2">
            <RefusalEntitySelector
              v-model="form.account_ids"
              input-id="refusal-accounts"
              kind="account"
              :label="tr('accounts')"
              :placeholder="tr('accountSearch')"
              :empty-hint="tr('unrestricted')"
              :disabled="saving"
            />
            <RefusalEntitySelector
              v-model="form.group_ids"
              input-id="refusal-groups"
              kind="group"
              :label="tr('groups')"
              :placeholder="tr('groupSearch')"
              :empty-hint="tr('unrestricted')"
              :disabled="saving"
            />
          </div>
          <p v-if="form.account_ids.length && form.group_ids.length" class="text-xs text-gray-500 dark:text-gray-400">{{ tr('bothFilters') }}</p>
        </fieldset>

        <fieldset :disabled="saving" class="space-y-4 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
          <legend class="px-1.5 text-sm font-semibold text-gray-900 dark:text-white">{{ tr('rulesTitle') }}</legend>
          <div class="grid gap-4 sm:grid-cols-2">
            <div>
              <label for="refusal-scope" class="input-label">{{ tr('scopeTitle') }}</label>
              <Select id="refusal-scope" v-model="form.scope" :options="scopeOptions" :disabled="saving" :aria-label="tr('scopeTitle')" />
            </div>
            <div>
              <label for="refusal-window" class="input-label">{{ tr('windowHours') }}</label>
              <input id="refusal-window" v-model.number="form.window_hours" type="number" min="1" max="168" step="1" class="input" :aria-invalid="invalidId === 'refusal-window'" :aria-describedby="invalidId === 'refusal-window' ? 'refusal-config-error' : undefined" />
            </div>
            <div>
              <label for="refusal-allowed" class="input-label">{{ tr('allowedCount') }}</label>
              <input id="refusal-allowed" v-model.number="form.allowed_count" type="number" min="0" step="1" class="input" :aria-invalid="invalidId === 'refusal-allowed'" :aria-describedby="invalidId === 'refusal-allowed' ? 'refusal-config-error' : undefined" />
            </div>
            <div>
              <label for="refusal-overflow-hours" class="input-label">{{ tr('overflowHours') }}</label>
              <input id="refusal-overflow-hours" v-model.number="form.overflow_hours" type="number" min="1" max="720" step="1" class="input" :aria-invalid="invalidId === 'refusal-overflow-hours'" :aria-describedby="invalidId === 'refusal-overflow-hours' ? 'refusal-config-error' : undefined" />
            </div>
            <div class="sm:col-span-2">
              <label for="refusal-overflow-scope" class="input-label">{{ tr('overflowScope') }}</label>
              <Select id="refusal-overflow-scope" v-model="form.overflow_scope" class="max-w-96" :options="overflowOptions" :disabled="saving" :aria-label="tr('overflowScope')" />
              <p v-if="form.overflow_scope === 'site'" class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ tr('siteHelp') }}</p>
            </div>
          </div>
          <fieldset class="space-y-2">
            <legend class="input-label">{{ tr('ladderTitle') }}</legend>
            <p id="refusal-ladder-help" class="text-xs text-gray-500 dark:text-gray-400">{{ tr('ladderHelp') }}</p>
            <div class="flex flex-wrap gap-2">
              <div v-for="(_, index) in form.ladder_minutes" :key="index" class="flex items-center gap-1">
                <input
                  :id="`refusal-step-${index}`"
                  v-model.number="form.ladder_minutes[index]"
                  type="number"
                  min="1"
                  step="1"
                  class="input w-24"
                  :aria-label="tr('ladderStep', { number: index + 1 })"
                  :aria-invalid="invalidId === `refusal-step-${index}`"
                  :aria-describedby="invalidId === `refusal-step-${index}` ? 'refusal-ladder-help refusal-config-error' : 'refusal-ladder-help'"
                />
                <button
                  type="button"
                  class="btn btn-secondary btn-sm"
                  :disabled="form.ladder_minutes.length === 1"
                  :aria-label="tr('removeStep', { number: index + 1 })"
                  @click="form.ladder_minutes.splice(index, 1)"
                >
                  <Icon name="x" size="xs" />
                </button>
              </div>
            </div>
            <button type="button" class="btn btn-secondary btn-sm" @click="addStep">{{ tr('addStep') }}</button>
          </fieldset>
        </fieldset>

        <fieldset :disabled="saving" class="space-y-4 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
          <legend class="px-1.5 text-sm font-semibold text-gray-900 dark:text-white">{{ tr('exemptionsTitle') }}</legend>
          <div class="grid gap-4 xl:grid-cols-2">
            <RefusalEntitySelector
              v-model="form.exempt_user_ids"
              input-id="refusal-exempt-users"
              kind="user"
              :label="tr('allExemptions')"
              :placeholder="tr('userSearch')"
              :excluded-ids="form.site_exempt_user_ids"
              :disabled="saving"
            />
            <RefusalEntitySelector
              v-model="form.site_exempt_user_ids"
              input-id="refusal-site-exempt-users"
              kind="user"
              :label="tr('siteExemptions')"
              :placeholder="tr('userSearch')"
              :excluded-ids="form.exempt_user_ids"
              :disabled="saving"
            />
          </div>
        </fieldset>
        <div class="flex items-center justify-end gap-3">
          <span v-if="saved" role="status" class="text-sm text-green-700 dark:text-green-400">{{ tr('saved') }}</span>
          <button type="submit" class="btn btn-primary btn-sm" :disabled="saving || loadingConfig || conflict || !dirty">
            {{ saving ? t('common.loading') : t('common.save') }}
          </button>
        </div>
      </form>

      <section class="space-y-3 border-t border-gray-100 pt-5 dark:border-dark-700" aria-labelledby="refusal-active-title">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 id="refusal-active-title" class="text-base font-semibold text-gray-900 dark:text-white">{{ tr('activeTitle') }}</h3>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="listLoading" @click="refresh">{{ tr('refresh') }}</button>
        </div>
        <p v-if="listError" role="alert" class="text-sm text-red-700 dark:text-red-400">{{ listError }}</p>
        <DataTable v-if="!listError || rows.length" :columns="columns" :data="rows" :loading="listLoading" :expandable-actions="false">
          <template #empty>{{ tr('activeEmpty') }}</template>
          <template #cell-user_id="{ value }">#{{ value }}</template>
          <template #cell-scope="{ row }">{{ activeScope(row) }}</template>
          <template #cell-until_ms="{ value }">{{ formatDateTime(new Date(value)) }}</template>
          <template #cell-retry_after="{ row }">{{ tr('seconds', { seconds: Math.max(0, Math.ceil((row.until_ms - clock) / 1000)) }) }}</template>
          <template #cell-category="{ row }">{{ tr(`category.${row.category}`) }} · {{ row.count }}</template>
          <template #cell-actions="{ row }">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="clearing" @click="confirm = row">{{ tr('clear') }}</button>
          </template>
        </DataTable>
        <Pagination v-if="total > pageSize" :page="page" :page-size="pageSize" :total="total" :show-page-size-selector="false" @update:page="setPage" />
      </section>
    </div>

    <ConfirmDialog
      :show="confirmReload"
      :title="tr('reload')"
      :message="tr('reloadPrompt')"
      :confirm-text="tr('reload')"
      @cancel="confirmReload = false"
      @confirm="reloadConfig"
    />
    <ConfirmDialog
      :show="confirm !== null && !clearing"
      :title="tr('clear')"
      :message="confirm ? tr('clearPrompt', { user: confirm.user_id, scope: activeScope(confirm) }) : ''"
      :confirm-text="tr('clear')"
      @cancel="confirm = null"
      @confirm="clear"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useIntervalFn } from '@vueuse/core'
import { upstreamRefusalCooldown, type ActiveRefusalCooldown, type RefusalCategory, type RefusalConfig } from '@/api/admin/upstreamRefusalCooldown'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'
import RefusalEntitySelector from './RefusalEntitySelector.vue'

const props = defineProps<{ active: boolean }>()
const { t } = useI18n()
const tr = (name: string, values: Record<string, string | number> = {}) => t(`admin.settings.upstreamRefusal.${name}`, values)
const categories: RefusalCategory[] = ['frontier_llm', 'reasoning_extraction', 'cyber', 'bio', 'general_harms', 'uncategorized']
const options = (prefix: string, values: string[]) => values.map((value) => ({ value, label: tr(`${prefix}.${value}`) }))
const modeOptions = computed(() => options('modes', ['off', 'observe', 'enforce']))
const scopeOptions = computed(() => options('scopes', ['account', 'group']))
const overflowOptions = computed(() => options('overflow', ['account', 'site']))
const columns = computed(() => [
  { key: 'user_id', label: tr('table.user') },
  { key: 'scope', label: tr('table.scope') },
  { key: 'until_ms', label: tr('table.until') },
  { key: 'retry_after', label: tr('table.remaining') },
  { key: 'category', label: tr('table.trigger') },
  { key: 'actions', label: tr('table.actions') },
])

const form = ref<RefusalConfig | null>(null)
const savedForm = ref('')
const dirty = computed(() => JSON.stringify(form.value) !== savedForm.value)
const loadingConfig = ref(false)
const saving = ref(false)
const saved = ref(false)
const configError = ref('')
const invalidId = ref('')
const conflict = ref(false)
const confirmReload = ref(false)
const listError = ref('')
const listLoading = ref(false)
const rows = ref<ActiveRefusalCooldown[]>([])
const confirm = ref<ActiveRefusalCooldown | null>(null)
const clearing = ref(false)
const pageSize = 20
const page = ref(1)
const total = ref(0)
const clock = ref(Date.now())
const interval = useIntervalFn(() => { clock.value = Date.now() }, 1000, { immediate: false })

function setForm(config: RefusalConfig) {
  form.value = config
  savedForm.value = JSON.stringify(config)
  conflict.value = false
  invalidId.value = ''
}

async function loadConfig() {
  if (loadingConfig.value) return
  loadingConfig.value = true
  configError.value = ''
  try {
    setForm(await upstreamRefusalCooldown.getConfig())
  } catch {
    configError.value = tr(conflict.value ? 'reloadFailed' : 'loadFailed')
  } finally {
    loadingConfig.value = false
  }
}

async function reloadConfig() {
  confirmReload.value = false
  await loadConfig()
}

function focusInvalid(id: string, message: string) {
  invalidId.value = id
  configError.value = message
  void nextTick(() => document.getElementById(id)?.focus())
}

function addStep() {
  if (!form.value) return
  const last = Number(form.value.ladder_minutes.at(-1))
  form.value.ladder_minutes.push(Number.isSafeInteger(last) && last > 0 ? last + 5 : 5)
}

async function save() {
  if (!form.value || saving.value || loadingConfig.value || conflict.value || !dirty.value) return
  const draft = form.value
  saved.value = false
  configError.value = ''
  invalidId.value = ''
  const whole = (number: number, minimum: number) => Number.isSafeInteger(number) && number >= minimum
  const numericFields = [
    { id: 'refusal-window', valid: whole(draft.window_hours, 1) && draft.window_hours <= 168 },
    { id: 'refusal-allowed', valid: whole(draft.allowed_count, 0) },
    { id: 'refusal-overflow-hours', valid: whole(draft.overflow_hours, 1) && draft.overflow_hours <= 720 },
  ]
  const invalidNumber = numericFields.find(({ valid }) => !valid)
  if (invalidNumber) {
    focusInvalid(invalidNumber.id, tr('invalidNumbers'))
    return
  }
  const invalidStep = draft.ladder_minutes.findIndex((minutes, index, durations) => !whole(minutes, 1) || (index > 0 && minutes <= durations[index - 1]))
  if (invalidStep >= 0) {
    focusInvalid(`refusal-step-${invalidStep}`, tr('invalidLadder'))
    return
  }
  saving.value = true
  try {
    setForm(await upstreamRefusalCooldown.saveConfig(draft))
    saved.value = true
  } catch (error) {
    conflict.value = typeof error === 'object' && error !== null && 'status' in error && error.status === 409
    configError.value = tr(conflict.value ? 'conflict' : 'saveFailed')
  } finally {
    saving.value = false
  }
}

async function refresh() {
  if (listLoading.value) return
  listLoading.value = true
  listError.value = ''
  try {
    const response = await upstreamRefusalCooldown.list(page.value, pageSize)
    rows.value = response.items
    total.value = response.total
    clock.value = Date.now()
  } catch {
    listError.value = tr('listFailed')
  } finally {
    listLoading.value = false
  }
}

function setPage(next: number) {
  if (listLoading.value) return
  page.value = next
  void refresh()
}

function activeScope(row: ActiveRefusalCooldown) {
  if (row.scope === 'site') return tr('overflow.site')
  if (row.scope === 'group' && row.target_id === 0) return tr('ungrouped')
  return tr(`target.${row.scope}`, { id: row.target_id })
}

async function clear() {
  if (!confirm.value || clearing.value) return
  const id = confirm.value.id
  clearing.value = true
  listError.value = ''
  try {
    await upstreamRefusalCooldown.clear(id)
    confirm.value = null
    rows.value = rows.value.filter((row) => row.id !== id)
    total.value = Math.max(0, total.value - 1)
    page.value = 1
    await refresh()
  } catch {
    listError.value = tr('clearFailed')
    confirm.value = null
  } finally {
    clearing.value = false
  }
}

watch(dirty, (changed) => { if (changed) saved.value = false })
watch(() => props.active, (active) => {
  if (active) {
    interval.resume()
    if (!form.value) void loadConfig()
    void refresh()
  } else {
    interval.pause()
  }
}, { immediate: true })
</script>
