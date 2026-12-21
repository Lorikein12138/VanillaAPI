<template>
  <div class="mx-auto max-w-6xl space-y-5">
    <div class="flex flex-wrap items-start justify-between gap-4"><div><h2 class="font-serif text-3xl">{{ t('tickets.settings') }}</h2><p class="mt-2 text-sm text-gray-500">{{ t('tickets.settingsDescription') }}</p></div></div>
    <p v-if="error" role="alert" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-900/30 dark:text-red-200">{{ error }}</p>
    <div v-if="!config" class="card p-8 text-center text-gray-500">{{ t('common.loading') }}</div>
    <template v-else>
      <section class="card"><header class="border-b px-6 py-4"><h3 class="font-serif text-xl">{{ t('tickets.generalSettings') }}</h3></header>
        <div class="divide-y px-6">
          <div class="flex items-center justify-between gap-4 py-5"><div><p class="font-medium">{{ t('tickets.enable') }}</p><p class="mt-1 text-sm text-gray-500">{{ t('tickets.enableHint') }}</p></div><Toggle v-model="config.enabled" :aria-label="t('tickets.enable')" /></div>
          <div class="flex items-center justify-between gap-4 py-5"><p class="font-medium">{{ t('tickets.autoClose') }}</p><Toggle v-model="config.auto_close_enabled" :aria-label="t('tickets.autoClose')" /></div>
          <div v-if="config.auto_close_enabled" class="flex items-center justify-between gap-4 py-5"><label for="ticket-auto-close">{{ t('tickets.autoCloseDays') }}</label><input id="ticket-auto-close" v-model.number="config.auto_close_days" class="input w-28" type="number" min="1" /></div>
        </div>
      </section>
      <section class="card"><header class="border-b px-6 py-4"><h3 class="font-serif text-xl">{{ t('tickets.responseRules') }}</h3></header><div class="grid grid-cols-2 gap-4 p-6 sm:grid-cols-4"><div v-for="priority in ticketPriorities" :key="priority"><label class="input-label" :for="'response-' + priority">{{ t('tickets.priorities.' + priority) }}</label><input :id="'response-' + priority" v-model.number="config.first_response_hours[priority]" type="number" min="1" class="input w-full" /></div></div></section>
      <section class="card"><div class="flex flex-wrap items-center justify-between gap-2 border-b px-6 py-4"><div><h3 class="font-serif text-xl">{{ t('tickets.categories') }}</h3><p class="mt-1 text-sm text-gray-500">{{ t('tickets.categoriesHint') }}</p></div><button type="button" class="btn btn-secondary" @click="editCategory()"><Icon name="plus" size="sm" />{{ t('tickets.addCategory') }}</button></div>
        <div class="overflow-x-auto"><table class="w-full text-left text-sm"><thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-800"><tr><th class="px-6 py-3 font-medium">{{ t('tickets.name') }}</th><th class="px-4 py-3 font-medium">{{ t('tickets.defaultPriority') }}</th><th class="px-4 py-3 font-medium">{{ t('tickets.defaultAssignee') }}</th><th class="px-4 py-3 font-medium">{{ t('tickets.sort') }}</th><th class="px-4 py-3 font-medium">{{ t('tickets.status') }}</th><th class="px-4 py-3"></th></tr></thead><tbody class="divide-y"><tr v-for="category in categories" :key="category.id"><td class="min-w-[200px] px-6 py-4"><p class="font-medium">{{ category.name }}</p><p class="mt-1 text-xs text-gray-500">{{ category.description }}</p></td><td class="whitespace-nowrap px-4 py-4">{{ t('tickets.priorities.' + category.default_priority) }}</td><td class="whitespace-nowrap px-4 py-4">{{ assignees.find(item => item.id === category.default_assignee_id)?.name || t('tickets.unassigned') }}</td><td class="px-4 py-4 tabular-nums">{{ category.sort_order }}</td><td class="px-4 py-4"><span class="rounded-full px-2 py-1 text-xs" :class="category.enabled ? 'bg-green-50 text-green-700 dark:bg-green-900/30 dark:text-green-300' : 'bg-gray-100 text-gray-500 dark:bg-dark-700'">{{ t(category.enabled ? 'tickets.active' : 'tickets.inactive') }}</span></td><td class="px-4 py-4"><button type="button" class="btn btn-secondary btn-sm" @click="editCategory(category)">{{ t('common.edit') }}</button></td></tr></tbody></table></div>
      </section>
      <section class="card"><header class="border-b px-6 py-4"><h3 class="font-serif text-xl">{{ t('tickets.limits') }}</h3><p class="mt-1 text-sm text-gray-500">{{ t('tickets.attachmentHint') }}</p></header><div class="grid gap-5 p-6 sm:grid-cols-2 lg:grid-cols-3"><div v-for="field in limits" :key="field.key"><label class="input-label" :for="field.key">{{ t(field.label) }}</label><input :id="field.key" v-model.number="config[field.key]" min="1" type="number" class="input w-full" /></div></div></section>
      <section class="card"><header class="border-b px-6 py-4"><h3 class="font-serif text-xl">{{ t('tickets.email') }}</h3><p class="mt-1 text-sm text-gray-500">{{ t('tickets.emailHint') }}</p></header><div class="grid gap-3 p-6 sm:grid-cols-2"><div v-for="event in emailEvents" :key="event" class="flex items-center justify-between gap-2 rounded-lg border p-3"><label>{{ t('tickets.events.' + event) }}</label><Toggle v-model="config.email_events[event]" :aria-label="t('tickets.events.' + event)" /></div></div></section>
      <section class="card"><header class="flex flex-wrap items-center justify-between gap-3 border-b px-6 py-4"><div><h3 class="font-serif text-xl">{{ t('tickets.templates') }}</h3><p class="mt-1 text-sm text-gray-500">{{ t('tickets.templatesHint') }}</p></div><button type="button" class="btn btn-secondary" @click="editTemplate()"><Icon name="plus" size="sm" />{{ t('tickets.addTemplate') }}</button></header><p v-if="!templates.length" class="p-6 text-sm text-gray-500">{{ t('tickets.noTemplates') }}</p><div v-else class="divide-y"><div v-for="template in templates" :key="template.id" class="flex items-start justify-between gap-3 px-6 py-4"><div class="min-w-0"><p class="font-medium">{{ template.name }} <span class="ml-2 text-xs text-gray-500">{{ categories.find(item => item.id === template.category_id)?.name || t('tickets.anyCategory') }} · {{ t(template.enabled ? 'tickets.active' : 'tickets.inactive') }}</span></p><p class="mt-1 truncate text-sm text-gray-500">{{ template.body }}</p></div><button type="button" class="btn btn-secondary btn-sm" @click="editTemplate(template)">{{ t('common.edit') }}</button></div></div></section>
      <div class="sticky bottom-3 z-10 flex items-center justify-end gap-3 rounded-xl border bg-white/95 p-3 shadow-sm backdrop-blur dark:bg-dark-800/95"><span v-if="saved" role="status" class="text-xs text-emerald-600">{{ t('tickets.saved') }}</span><button type="button" class="btn btn-primary" :disabled="saving" @click="save">{{ t('common.save') }}</button></div>
    </template>
    <BaseDialog :show="!!categoryDraft" :title="t(categoryDraft?.id ? 'common.edit' : 'tickets.addCategory')" @close="categoryDraft = null">
      <div v-if="categoryDraft" class="space-y-4"><label class="block"><span class="input-label">{{ t('tickets.name') }}</span><input v-model="categoryDraft.name" class="input w-full" /></label><label class="block"><span class="input-label">{{ t('tickets.description') }}</span><textarea v-model="categoryDraft.description" class="input w-full" rows="3"/></label><div class="grid gap-3 sm:grid-cols-2"><div><label class="input-label" for="category-priority">{{ t('tickets.defaultPriority') }}</label><Select id="category-priority" v-model="categoryDraft.default_priority" :options="priorityOptions"/></div><div><label class="input-label" for="category-assignee">{{ t('tickets.defaultAssignee') }}</label><Select id="category-assignee" v-model="categoryDraft.default_assignee_id" :options="assigneeOptions"/></div></div><div class="flex items-center justify-between"><label>{{ t('tickets.active') }}</label><Toggle v-model="categoryDraft.enabled" :aria-label="t('tickets.active')"/></div><label class="block"><span class="input-label">{{ t('tickets.sort') }}</span><input v-model.number="categoryDraft.sort_order" type="number" min="0" class="input w-full"/></label></div>
      <template #footer><div class="flex justify-end gap-2"><button type="button" class="btn btn-secondary" @click="categoryDraft = null">{{ t('common.cancel') }}</button><button type="button" class="btn btn-primary" :disabled="saving || !categoryDraft?.name.trim()" @click="saveCategory">{{ t('common.save') }}</button></div></template>
    </BaseDialog>
    <BaseDialog :show="!!templateDraft" :title="t(templateDraft?.id ? 'common.edit' : 'tickets.addTemplate')" @close="templateDraft = null">
      <div v-if="templateDraft" class="space-y-4"><label class="block"><span class="input-label">{{ t('tickets.name') }}</span><input v-model="templateDraft.name" class="input w-full"/></label><div><label for="template-category" class="input-label">{{ t('tickets.category') }}</label><Select id="template-category" v-model="templateDraft.category_id" :options="categoryOptions"/></div><label class="block"><span class="input-label">{{ t('tickets.body') }}</span><textarea v-model="templateDraft.body" class="input w-full" rows="5"/></label><div class="flex items-center justify-between"><label>{{ t('tickets.active') }}</label><Toggle v-model="templateDraft.enabled" :aria-label="t('tickets.active')"/></div><label class="block"><span class="input-label">{{ t('tickets.sort') }}</span><input v-model.number="templateDraft.sort_order" type="number" min="0" class="input w-full"/></label></div>
      <template #footer><div class="flex justify-end gap-2"><button type="button" class="btn btn-secondary" @click="templateDraft = null">{{ t('common.cancel') }}</button><button type="button" class="btn btn-primary" :disabled="saving || !templateDraft?.name.trim() || !templateDraft?.body.trim()" @click="saveTemplate">{{ t('common.save') }}</button></div></template>
    </BaseDialog>
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useAppStore } from '@/stores/app'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useTicketApi, ticketPriorities, type TicketConfig, type TicketCategory, type TicketTemplate, type TicketPerson } from '@/api/tickets'
const api = useTicketApi(true)
const app = useAppStore()
const { t } = useI18n()
const config = ref<TicketConfig>()
const categories = ref<TicketCategory[]>([])
const templates = ref<TicketTemplate[]>([])
const assignees = ref<TicketPerson[]>([])
const saving = ref(false)
const saved = ref(false)
const error = ref('')
const categoryDraft = ref<(Omit<TicketCategory,'id'> & {id?: number}) | null>(null)
const templateDraft = ref<(Omit<TicketTemplate,'id'> & {id?: number}) | null>(null)
const priorityOptions = computed(() => ticketPriorities.map(value => ({ value, label: t('tickets.priorities.' + value) })))
const assigneeOptions = computed(() => [{ value: null, label: t('tickets.unassigned') }, ...assignees.value.map(item => ({ value: item.id, label: item.name }))])
const categoryOptions = computed(() => [{ value: null, label: t('tickets.anyCategory') }, ...categories.value.map(item => ({ value: item.id, label: item.name }))])
const limits = [
  { key: 'max_open_tickets', label: 'tickets.maxOpen' }, { key: 'max_tickets_per_hour', label: 'tickets.maxRate' },
  { key: 'max_attachments_per_message', label: 'tickets.maxFiles' }, { key: 'max_attachment_mib', label: 'tickets.maxFile' },
  { key: 'max_ticket_attachment_mib', label: 'tickets.maxTicket' }, { key: 'max_user_attachment_mib', label: 'tickets.maxUser' },
  { key: 'total_attachment_warning_mib', label: 'tickets.warningTotal' }
] as const
const emailEvents = ['created','replied','resolved','closed','assigned','overdue'] as const
function editCategory(value?: TicketCategory) { categoryDraft.value = value ? { ...value } : { name: '', description: '', enabled: true, sort_order: 0, default_priority: 'normal', default_assignee_id: null } }
function editTemplate(value?: TicketTemplate) { templateDraft.value = value ? { ...value } : { name: '', body: '', category_id: null, enabled: true, sort_order: 0 } }
async function run(operation: () => Promise<void>) {
  if (saving.value) return
  saving.value = true; error.value = ''; saved.value = false
  try { await operation(); saved.value = true } catch (err) { error.value = (err as Error).message || t('tickets.saveFailed') } finally { saving.value = false }
}
async function save() { if (config.value) await run(async () => { if (config.value) config.value = await api.saveConfig(config.value); await app.fetchPublicSettings(true) }) }
async function saveCategory() { if (categoryDraft.value) await run(async () => { if (categoryDraft.value) await api.saveCategory(categoryDraft.value); categories.value = await api.categories(); categoryDraft.value = null }) }
async function saveTemplate() { if (templateDraft.value) await run(async () => { if (templateDraft.value) await api.saveTemplate(templateDraft.value); templates.value = await api.templates(); templateDraft.value = null }) }
onMounted(async () => { try { [config.value, categories.value, templates.value, assignees.value] = await Promise.all([api.getConfig(), api.categories(), api.templates(), api.assignees()]) } catch (err) { error.value = (err as Error).message || t('tickets.operationFailed') } })
</script>
