<template>
  <div class="mx-auto max-w-[1500px] space-y-5">
    <div v-if="!enabled && !admin" class="card p-12 text-center text-gray-500">{{ t('tickets.disabledHint') }}</div>
    <template v-else>
      <p v-if="error" role="alert" class="rounded-lg border border-red-200 bg-red-50 p-3 text-sm text-red-800 dark:border-red-900 dark:bg-red-900/20 dark:text-red-200">{{ error }}</p>
      <template v-if="!detail">
        <div class="flex flex-wrap items-start justify-between gap-4">
          <div><h2 class="font-serif text-2xl font-normal tracking-tight lg:sr-only">{{ t(admin ? 'tickets.management' : 'tickets.myTickets') }}</h2><p class="mt-1 text-sm text-gray-500 dark:text-dark-300 lg:mt-2">{{ t(admin ? 'tickets.adminDescription' : 'tickets.userDescription') }}</p></div>
          <button type="button" class="btn btn-primary" @click="startCreate()"><Icon name="plus" size="sm" />{{ t('tickets.new') }}</button>
        </div>
        <div v-if="admin" class="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <button v-for="metric in metrics" :key="metric.key" type="button" class="card group text-left hover:border-primary-400 focus-visible:ring-2 focus-visible:ring-primary-500" :class="{ 'ring-1 ring-primary-400': metric.key === filters.queue || (metric.key === 'overdue' && filters.overdue) }" @click="chooseMetric(metric.key)">
            <div class="flex items-start justify-between p-4 sm:p-5"><div><p class="text-sm text-gray-500 dark:text-dark-400">{{ metric.label }}</p><p class="mt-3 font-serif text-3xl tabular-nums">{{ counts[metric.key] ?? '—' }}</p></div><span :class="metric.tone" class="rounded-lg p-2"><Icon :name="metric.icon" size="md" /></span></div>
          </button>
        </div>
        <section class="card overflow-hidden">
          <div v-if="admin" class="flex flex-nowrap gap-1 overflow-x-auto border-b px-4 pt-2 dark:border-dark-700">
            <button v-for="queue in queues" :key="queue" type="button" :aria-pressed="filters.queue === queue && !filters.overdue" :class="filters.queue === queue && !filters.overdue ? 'border-primary-600 text-primary-700 dark:text-primary-300' : 'border-transparent text-gray-500 dark:text-dark-400'" class="flex shrink-0 items-center gap-2 border-b-2 px-3 py-3 text-sm font-medium hover:text-gray-900 dark:hover:text-white" @click="selectQueue(queue)">{{ queueLabel(queue) }}<span v-if="counts[queue] !== undefined" class="rounded-md bg-gray-100 px-1.5 py-0.5 text-xs tabular-nums dark:bg-dark-700">{{ counts[queue] }}</span></button>
          </div>
          <form class="flex flex-wrap items-center gap-2 border-b p-4 dark:border-dark-700" @submit.prevent="applyFilters">
            <div class="relative min-w-[190px] grow md:max-w-xs"><Icon name="search" size="sm" class="absolute left-3 top-3.5 text-gray-400" /><input v-model="search" class="input w-full pl-9" :aria-label="t(admin ? 'tickets.searchAdmin' : 'tickets.search')" :placeholder="t(admin ? 'tickets.searchAdmin' : 'tickets.search')" /></div>
            <Select v-model="filters.status" :options="statusFilters" :aria-label="t('tickets.status')" :placeholder="t('tickets.anyStatus')" class="min-w-[130px]" @change="applyFilters" />
            <Select v-model="filters.category_id" :options="categoryFilters" :aria-label="t('tickets.category')" :placeholder="t('tickets.anyCategory')" class="min-w-[135px]" @change="applyFilters" />
            <Select v-if="admin" v-model="filters.priority" :options="priorityFilters" :aria-label="t('tickets.priority')" :placeholder="t('tickets.anyPriority')" class="min-w-[120px]" @change="applyFilters" />
            <button class="btn btn-secondary" type="submit">{{ t('tickets.searchAction') }}</button>
            <button type="button" class="btn btn-secondary" :aria-label="t('common.refresh')" @click="loadList"><Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" /></button>
            <div class="flex w-full flex-wrap items-center justify-between gap-2 pt-1">
              <div class="flex flex-wrap items-center gap-4 text-sm text-gray-600 dark:text-dark-300"><label class="flex cursor-pointer items-center gap-2"><input v-model="filters.unread" class="table-selection-checkbox" type="checkbox" @change="applyFilters" />{{ t('tickets.unreadOnly') }}</label><label v-if="admin" class="flex cursor-pointer items-center gap-2"><input v-model="filters.overdue" class="table-selection-checkbox" type="checkbox" @change="applyFilters" />{{ t('tickets.overdueOnly') }}</label></div>
              <Select v-model="filters.sort" :options="sortOptions" :aria-label="t('tickets.latest')" @change="applyFilters" />
            </div>
          </form>
          <div v-if="admin && selectedIds.length" class="flex flex-wrap items-center gap-2 border-b p-3">
  <Select v-model="batchField" :disabled="busy || loading" :options="batchFields" :aria-label="t('tickets.batchField')" @change="batchValue = undefined" />
  <Select v-model="batchValue" :disabled="busy || loading" :options="batchOptions" :aria-label="t('tickets.batchValue')" />
  <button class="btn btn-secondary" type="button" :disabled="busy || loading || batchValue === undefined" @click="applyBatch">{{ t('tickets.applyBatch', { count: selectedIds.length }) }}</button>
</div>
<div v-if="loading && !items.length" class="p-12 text-center text-sm text-gray-500">{{ t('common.loading') }}</div>
          <div v-else-if="!items.length" class="flex flex-col items-center gap-2 px-6 py-16 text-center"><span class="mb-2 rounded-xl bg-gray-100 p-3 text-gray-500 dark:bg-dark-700"><Icon name="chat" size="xl" /></span><h3 class="font-medium">{{ t('tickets.empty') }}</h3><p class="text-sm text-gray-500">{{ t('tickets.emptyDescription') }}</p></div>
          <div v-else class="overflow-x-auto">
            <table class="w-full text-left text-sm">
              <thead class="border-b bg-gray-50/80 text-xs text-gray-500 dark:bg-dark-800/60 dark:text-dark-400">
                <tr><th v-if="admin" class="px-3"><input class="table-selection-checkbox" type="checkbox" :disabled="busy || loading" :checked="items.length > 0 && items.every(item => selectedIds.includes(item.id))" :aria-label="t('tickets.selectPage')" @change="togglePage" /></th><th class="px-5 py-3 font-medium">{{ t('tickets.subject') }}</th><th v-if="admin" class="px-4 py-3 font-medium">{{ t('tickets.user') }}</th><th class="px-4 py-3 font-medium">{{ t('tickets.category') }}</th><th class="px-4 py-3 font-medium">{{ t('tickets.status') }}</th><th v-if="admin" class="px-4 py-3 font-medium">{{ t('tickets.priority') }}</th><th v-if="admin" class="px-4 py-3 font-medium">{{ t('tickets.assignee') }}</th><th class="px-4 py-3 font-medium">{{ t(admin ? 'tickets.latest' : 'tickets.lastPublic') }}</th><th v-if="admin" class="px-4 py-3 font-medium">{{ t('tickets.waiting') }}</th><th class="w-10 px-3"><span class="sr-only">{{ t('tickets.info') }}</span></th></tr>
              </thead>
              <tbody class="divide-y dark:divide-dark-700">
                <tr v-for="item in items" :key="item.id" class="group cursor-pointer transition-colors hover:bg-gray-50 dark:hover:bg-dark-800/60" @click="open(item.id)">
                  <td v-if="admin" class="px-3" @click.stop><input v-model="selectedIds" :disabled="busy || loading" :value="item.id" :aria-label="item.number" class="table-selection-checkbox" type="checkbox" /></td><td class="min-w-[205px] px-5 py-4"><div class="flex items-center gap-2"><button class="text-left font-medium hover:text-primary-700 dark:hover:text-primary-300" type="button" :disabled="loading || busy" @click.stop="open(item.id)">{{ item.subject }}</button><span v-if="item.unread" :title="t('tickets.unread')" class="h-2 w-2 shrink-0 rounded-full bg-primary-500" /></div><div class="mt-1 flex flex-wrap items-center gap-2 text-xs text-gray-500 dark:text-dark-400"><span class="font-mono">#{{ item.number }}</span><span v-if="item.unread" class="rounded bg-primary-50 px-1.5 py-0.5 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300">{{ t('tickets.unread') }}</span></div></td>
                  <td v-if="admin" class="min-w-[100px] px-4 py-4"><p>{{ item.user.name }}</p><p v-if="item.user.email" class="mt-1 max-w-[125px] truncate text-xs text-gray-500">{{ item.user.email }}</p></td>
                  <td class="whitespace-nowrap px-4 py-4 text-gray-600 dark:text-dark-200">{{ item.category.name }}</td>
                  <td class="whitespace-nowrap px-4 py-4"><TicketStatusBadge :status="item.status" /></td>
                  <td v-if="admin" class="whitespace-nowrap px-4 py-4"><span :class="priorityTone(item.priority)" class="inline-flex items-center gap-1.5 font-medium"><span class="h-2 w-2 rounded-full bg-current" />{{ t('tickets.priorities.' + item.priority) }}</span></td>
                  <td v-if="admin" class="whitespace-nowrap px-4 py-4 text-gray-600 dark:text-dark-300">{{ item.assignee?.name || t('tickets.unassigned') }}</td>
                  <td class="whitespace-nowrap px-4 py-4 text-xs text-gray-500 dark:text-dark-300">{{ formatDate(admin ? item.updated_at : item.last_public_reply_at || item.created_at) }}</td>
                  <td v-if="admin" class="whitespace-nowrap px-4 py-4 text-xs" :class="item.overdue ? 'font-medium text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-dark-400'">{{ item.waiting_since ? formatDuration(Math.max(0, (Date.now() - new Date(item.waiting_since).getTime()) / 1000)) : '—' }}</td><td class="px-3 py-4 text-gray-400"><Icon name="chevronRight" size="sm" /></td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-if="total > 0" class="px-4 py-2"><Pagination :page="filters.page" :page-size="filters.page_size" :total="total" @update:page="changePage" @update:page-size="changeSize" /></div>
        </section>
        <section v-if="admin" class="card p-5"><div class="flex flex-wrap items-start justify-between gap-3"><div><h3 class="font-serif text-xl">{{ t('tickets.statistics') }}</h3><p class="mt-1 text-xs text-gray-500">{{ t('tickets.statsHint') }}</p></div><Select v-model="days" :options="periods" @change="loadStats" /></div><div class="mt-5 grid grid-cols-2 gap-4 md:grid-cols-3 xl:grid-cols-5"><div v-for="metric in statisticMetrics" :key="metric.label" class="border-t pt-4"><p class="text-xs text-gray-500">{{ metric.label }}</p><p class="mt-2 font-serif text-2xl tabular-nums">{{ metric.value }}</p></div></div></section>
      </template>

      <template v-else>
        <div class="space-y-3"><button type="button" :disabled="busy || loading" class="inline-flex items-center gap-1.5 text-sm text-gray-500 hover:text-primary-700 dark:text-dark-400" @click="returnList"><Icon name="arrowLeft" size="sm" />{{ t('tickets.back') }}</button>
          <div class="flex flex-wrap items-start justify-between gap-3"><div><div class="mb-2 flex flex-wrap items-center gap-3"><span class="font-mono text-sm text-gray-500">#{{ detail.number }}</span><TicketStatusBadge :status="detail.status" /></div><h2 class="break-words font-serif text-3xl font-normal">{{ detail.subject }}</h2></div>
            <div class="flex flex-wrap gap-2"><button type="button" class="btn btn-secondary" :disabled="busy || loading" @click="open(detail.id)"><Icon name="refresh" size="sm" />{{ t('common.refresh') }}</button><button v-if="admin && !detail.assignee && detail.status !== 'closed'" :disabled="busy || loading || !currentUserId" class="btn btn-secondary" type="button" @click="update({ assignee_id: currentUserId })"><Icon name="userPlus" size="sm" />{{ t('tickets.claim') }}</button><button v-if="detail.status === 'resolved' || detail.status === 'closed'" :disabled="busy || loading" type="button" class="btn btn-secondary" @click="beginStatus('pending')">{{ t('tickets.reopen') }}</button><button v-if="detail.status !== 'closed'" :disabled="busy || loading" type="button" :class="detail.status === 'resolved' ? 'btn btn-primary' : 'btn btn-secondary'" @click="beginStatus('closed')">{{ t(detail.status === 'resolved' ? 'tickets.confirmSolved' : 'tickets.close') }}</button><button v-if="!admin" class="btn btn-secondary" type="button" :disabled="busy || loading" @click="beginEdit()">{{ t('tickets.editSubject') }}</button></div>
          </div>
        </div>
        <div class="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_280px]">
          <section class="card order-2 min-w-0 overflow-hidden lg:order-1">
            <header class="flex items-center gap-2 border-b px-5 py-4"><Icon name="chat" size="md" class="text-gray-500" /><h3 class="font-medium">{{ t('tickets.conversation') }}</h3><span class="text-xs text-gray-500">{{ detail.messages.length }}</span><button v-if="detail.has_older_messages" type="button" class="ml-auto text-xs text-primary-600 disabled:opacity-50" :disabled="loading || busy" @click="loadOlder">{{ t('tickets.loadOlder') }}</button></header>
            <div class="space-y-5 p-4 sm:p-6">
              <article v-for="message in detail.messages" :key="message.id" class="flex items-start gap-3" :class="{ 'justify-center': message.author_role === 'system' }">
                <div v-if="message.author_role === 'system'" class="max-w-full rounded-2xl bg-gray-100 px-3 py-1.5 text-center text-xs text-gray-600 dark:bg-dark-700 dark:text-dark-200" data-testid="ticket-system-event"><span v-if="newMessageAfterSequence !== null && message.sequence > newMessageAfterSequence && !message.authored_by_viewer" class="mb-1 inline-block rounded bg-primary-50 px-1.5 py-0.5 font-medium text-primary-700 dark:bg-primary-900/40 dark:text-primary-300">{{ t('tickets.newMessage') }}</span><p class="break-words whitespace-pre-wrap">{{ formatSystemMessage(message.body) }}</p><time class="block text-gray-500 dark:text-dark-300">{{ formatDate(message.created_at) }}</time></div>
                <template v-else>
                <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full text-xs font-semibold" :class="message.author_role === 'admin' ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300' : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-100'">{{ message.author.name.slice(0,2).toUpperCase() }}</div>
                <div class="min-w-0 grow"><div class="mb-2 flex flex-wrap items-center gap-x-2 gap-y-1"><span class="text-sm font-medium">{{ message.author.name }}</span><span v-if="newMessageAfterSequence !== null && message.sequence > newMessageAfterSequence && !message.authored_by_viewer" class="rounded bg-primary-50 px-1.5 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/40 dark:text-primary-300">{{ t('tickets.newMessage') }}</span><span v-if="message.author_role === 'admin'" class="rounded bg-primary-50 px-1.5 py-0.5 text-xs text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">{{ t('tickets.assignee') }}</span><span class="ml-auto text-xs text-gray-500">{{ formatDate(message.created_at) }}</span><button v-if="!admin && message.author_role === 'user' && message.authored_by_viewer && message.visibility === 'public'" type="button" class="text-xs text-primary-600 hover:underline dark:text-primary-400" :disabled="busy || loading" @click="beginEdit(message)">{{ t('tickets.editMessage') }}</button></div>
                <div class="rounded-xl border p-4" :class="message.visibility === 'internal' ? 'border-amber-200 bg-amber-50 dark:border-amber-900 dark:bg-amber-900/20' : 'bg-gray-50/80 dark:bg-dark-800/60'">
                  <p v-if="message.visibility === 'internal'" class="mb-2 flex items-center gap-1.5 text-xs font-semibold text-amber-700 dark:text-amber-300"><Icon name="eyeOff" size="sm" />{{ t('tickets.internalNote') }}</p>
                  <div class="ticket-markdown break-words text-sm leading-7" v-html="renderMessage(message.body)" /><p v-if="message.edited_at" class="mt-2 text-xs text-gray-500 dark:text-dark-300">{{ t('tickets.edited') }} · {{ formatDate(message.edited_at) }}</p>
                  <button v-for="file in message.attachments" :key="file.id" class="mt-2 flex max-w-full items-center gap-2 rounded-md border bg-white px-3 py-2 text-xs dark:bg-dark-800" type="button" @click="download(file.id, file.filename)"><Icon name="document" size="sm" /><span class="truncate">{{ file.filename }}</span><span class="text-gray-500">{{ Math.ceil(file.size / 1024) }} KB</span></button>
                </div></div>
                </template>
              </article>
            </div>
            <div v-if="detail.status === 'closed'" class="border-t p-5 text-center text-sm text-gray-500">{{ t('tickets.closedHint') }}</div>
            <form v-else class="border-t p-4 sm:p-5" @submit.prevent="sendReply">
              <div class="mb-3 flex flex-wrap items-center justify-between gap-2"><div v-if="admin" class="flex gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-800"><button v-for="mode in modes" :key="mode" type="button" :disabled="busy || loading" :aria-pressed="visibility === mode" class="rounded-md px-3 py-2 text-xs font-medium" :class="visibility === mode ? mode === 'internal' ? 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-200' : 'bg-white shadow-sm dark:bg-dark-600' : 'text-gray-500 dark:text-dark-300'" @click="visibility = mode"><Icon :name="mode === 'internal' ? 'eyeOff' : 'chat'" size="xs" class="inline" /> {{ t(mode === 'internal' ? 'tickets.internalNote' : 'tickets.publicReply') }}</button></div><h3 v-else class="font-medium">{{ t('tickets.publicReply') }}</h3><Select v-if="admin && visibility === 'public'" :model-value="templateId" :disabled="busy || loading" :options="templateOptions" :placeholder="t('tickets.quickReply')" :aria-label="t('tickets.quickReply')" @change="useTemplate" /></div>
              <textarea v-model="replyBody" :disabled="busy || loading" class="input min-h-32 w-full resize-y" :class="visibility === 'internal' ? 'border-amber-300 bg-amber-50/50 dark:border-amber-800 dark:bg-amber-900/10' : ''" :aria-label="t(visibility === 'internal' ? 'tickets.internalNote' : 'tickets.publicReply')" :placeholder="t(visibility === 'internal' ? 'tickets.notePlaceholder' : 'tickets.replyPlaceholder')" />
              <p class="mt-2 text-xs text-gray-500">{{ t(visibility === 'internal' ? 'tickets.internalHint' : 'tickets.replyHint') }}</p>
              <div class="mt-3 flex flex-wrap items-center gap-2"><label class="btn btn-secondary btn-sm cursor-pointer"><Icon name="document" size="sm" />{{ t('tickets.attach') }}<input type="file" :disabled="busy || loading" multiple accept=".png,.jpg,.jpeg,.webp,.txt,.log" class="sr-only" @change="selectFiles($event, false)" /></label><span v-for="(file,index) in replyFiles" :key="file.name + index" class="flex items-center gap-1 rounded border px-2 py-1 text-xs">{{ file.name }}<button type="button" :disabled="busy || loading" :aria-label="t('common.remove')" @click="replyFiles.splice(index,1)"><Icon name="x" size="xs" /></button></span></div>
              <div class="mt-4 flex flex-wrap items-center justify-between gap-2"><span class="max-w-sm text-xs text-gray-500">{{ t('tickets.safety') }}</span><div class="flex flex-wrap items-center gap-2"><Select v-if="admin && visibility === 'public'" v-model="replyStatus" :disabled="busy || loading" :options="replyStatuses" :aria-label="t('tickets.replyStatus')" /><button type="submit" class="btn btn-primary" :disabled="busy || loading || !replyBody.trim()">{{ t(visibility === 'internal' ? 'tickets.addNote' : 'tickets.send') }}<Icon name="arrowRight" size="sm" /></button></div></div>
            </form>
          </section>
          <aside class="order-1 space-y-4 lg:order-2">
            <details class="card" :open="wideScreen"><summary class="cursor-pointer border-b px-5 py-4 font-medium">{{ t('tickets.info') }}</summary>
              <div class="space-y-4 p-5 text-sm">
                <template v-if="admin"><div><label class="input-label" for="ticket-status">{{ t('tickets.status') }}</label><Select id="ticket-status" v-model="attributes.status" :options="propertyStatuses" /></div><div><label class="input-label" for="ticket-priority">{{ t('tickets.priority') }}</label><Select id="ticket-priority" v-model="attributes.priority" :options="priorityOptions" /></div><div><label class="input-label" for="ticket-category">{{ t('tickets.category') }}</label><Select id="ticket-category" v-model="attributes.category_id" :options="propertyCategories" /></div><div><label class="input-label" for="ticket-assignee">{{ t('tickets.assignee') }}</label><Select id="ticket-assignee" v-model="attributes.assignee_id" :options="assigneeOptions" /></div><button class="btn btn-secondary w-full" :disabled="busy || loading || !propertiesChanged" type="button" @click="saveProperties">{{ t('tickets.saveProperties') }}</button><div class="border-t pt-4"><p class="mb-2 text-xs text-gray-500">{{ t('tickets.user') }}</p><p class="font-medium">{{ detail.user.name }}</p><p class="break-all text-xs text-gray-500">{{ detail.user.email }}</p></div></template>
                <div v-else class="flex items-center justify-between gap-2"><span class="text-gray-500">{{ t('tickets.category') }}</span><span>{{ detail.category.name }}</span></div>
                <div v-if="!admin && detail.priority" class="flex items-center justify-between gap-2"><span class="text-gray-500">{{ t('tickets.priority') }}</span><span :class="priorityTone(detail.priority)" class="font-medium">{{ t('tickets.priorities.' + detail.priority) }}</span></div>
                <div class="flex items-start justify-between gap-2"><span class="text-gray-500">{{ t('tickets.created') }}</span><span class="text-right">{{ formatDate(detail.created_at) }}</span></div><div class="flex items-start justify-between gap-2"><span class="text-gray-500">{{ t('tickets.updated') }}</span><span class="text-right">{{ formatDate(detail.updated_at) }}</span></div>
              </div>
            </details>
            <details class="card" :open="wideScreen"><summary class="cursor-pointer border-b px-5 py-4 font-medium">{{ t('tickets.related') }}</summary><div class="space-y-3 p-5 text-sm"><p v-if="!detail.references.length" class="text-gray-500">{{ t('tickets.noRelated') }}</p><div v-for="record in detail.references" :key="record.type + record.id" class="space-y-1 rounded-lg border p-3"><div class="flex items-center gap-2 text-xs text-gray-500"><Icon name="link" size="xs" />{{ t('tickets.references.' + record.type) }}</div><p class="break-all font-medium">{{ record.label }}</p><p class="break-words text-xs text-gray-500">{{ record.summary }}</p></div></div></details>
            <details v-if="admin && detail.events?.length" class="card"><summary class="cursor-pointer px-5 py-4 font-medium">{{ t('tickets.history') }}</summary><div class="space-y-3 px-5 pb-5"><div v-for="event in detail.events" :key="event.id" class="border-l-2 pl-3 text-xs"><p class="break-words whitespace-pre-wrap">{{ formatEvent(event.type, event.label) }}</p><p class="mt-1 text-gray-500">{{ event.actor?.name === 'System' ? t('tickets.system') : event.actor?.name }} · {{ formatDate(event.created_at) }}</p></div></div></details>
          </aside>
        </div>
      </template>

      <BaseDialog :show="creating" :title="t('tickets.new')" width="wide" @close="creating = false">
        <form id="ticket-create-form" class="space-y-4" @submit.prevent="submitCreate">
          <p class="text-sm text-gray-500">{{ t('tickets.newDescription') }}</p>
          <div v-if="admin"><label class="input-label" for="ticket-user">{{ t('tickets.createFor') }}</label><Select id="ticket-user" v-model="draft.user_id" :disabled="busy || loading" searchable remote :options="userOptions" :search-placeholder="t('tickets.findUser')" @search="searchUsers" /></div>
          <div><label class="input-label" for="ticket-create-category">{{ t('tickets.category') }}</label><Select id="ticket-create-category" v-model="draft.category_id" :options="activeCategories" :placeholder="t('tickets.selectCategory')" /><p v-if="categoryDescription" class="mt-2 text-xs text-gray-500">{{ categoryDescription }}</p></div>
          <div><label class="input-label" for="ticket-create-priority">{{ t('tickets.priority') }}</label><Select id="ticket-create-priority" v-model="draft.priority" :options="createPriorityOptions" /></div>
          <div><label class="input-label" for="ticket-subject">{{ t('tickets.subject') }}</label><input id="ticket-subject" v-model="draft.subject" class="input w-full" maxlength="180" required :placeholder="t('tickets.subjectPlaceholder')" /></div>
          <div><label class="input-label" for="ticket-body">{{ t('tickets.body') }}</label><textarea id="ticket-body" v-model="draft.body" class="input min-h-36 w-full resize-y" required :placeholder="t('tickets.bodyPlaceholder')" /></div>
          <div><label class="input-label">{{ t('tickets.related') }}</label><div class="grid gap-2 sm:grid-cols-2"><Select v-model="referenceType" :disabled="admin && !draft.user_id || busy" :options="referenceOptions" :aria-label="t('tickets.related')" @change="changeReference" /><Select v-if="referenceType && (!admin || draft.user_id)" v-model="referenceId" :disabled="busy || loading" :options="recordOptions" searchable remote :search-placeholder="t('tickets.recordSearch')" :placeholder="t('tickets.selectRecord')" :aria-label="t('tickets.selectRecord')" @search="searchRecords" /></div><p v-if="referenceUnavailable" role="alert" class="mt-1 text-sm text-amber-700 dark:text-amber-400">{{ t('tickets.referenceUnavailable') }}</p></div>
          <div><label class="input-label">{{ t('tickets.attachments') }}</label><label class="flex cursor-pointer items-center justify-center gap-2 rounded-xl border border-dashed p-4 text-sm text-gray-500 hover:border-primary-500"><Icon name="document" size="md" />{{ t('tickets.attach') }}<input type="file" multiple accept=".png,.jpg,.jpeg,.webp,.txt,.log" class="sr-only" @change="selectFiles($event,true)" /></label><div class="mt-2 flex flex-wrap gap-2"><span v-for="(file,index) in createFiles" :key="file.name + index" class="flex items-center gap-2 rounded border px-2 py-1 text-xs">{{ file.name }}<button type="button" :aria-label="t('common.remove')" @click="createFiles.splice(index,1)"><Icon name="x" size="xs" /></button></span></div><p class="mt-1 text-xs text-gray-500">{{ t('tickets.attachmentHint') }}</p></div>
          <p class="flex items-start gap-2 rounded-lg border border-amber-200 bg-amber-50 p-3 text-xs text-amber-800 dark:border-amber-900 dark:bg-amber-900/20 dark:text-amber-200"><Icon name="exclamationTriangle" size="sm" class="shrink-0" />{{ t('tickets.safety') }}</p><p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
        </form>
        <template #footer><div class="flex justify-end gap-2"><button type="button" class="btn btn-secondary" :disabled="busy || loading" @click="creating = false">{{ t('common.cancel') }}</button><button form="ticket-create-form" type="submit" class="btn btn-primary" :disabled="busy || loading || !draft.category_id || !draft.subject.trim() || !draft.body.trim() || (admin && !draft.user_id)">{{ t('tickets.new') }}</button></div></template>
      </BaseDialog>
      <BaseDialog :show="editing" :title="t(editMessageId ? 'tickets.editMessage' : 'tickets.editSubject')" width="wide" @close="editing = false">
        <form class="space-y-3" @submit.prevent="submitEdit">
          <label class="input-label" for="ticket-edit-text">{{ t(editMessageId ? 'tickets.body' : 'tickets.subject') }}</label>
          <textarea v-if="editMessageId" id="ticket-edit-text" v-model="editText" class="input min-h-36 w-full resize-y" maxlength="20000" :disabled="busy || loading" required />
          <input v-else id="ticket-edit-text" v-model="editText" class="input w-full" maxlength="200" :disabled="busy || loading" required />
          <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
        </form>
        <template #footer><div class="flex justify-end gap-2"><button type="button" class="btn btn-secondary" :disabled="busy || loading" @click="editing = false">{{ t('common.cancel') }}</button><button type="button" class="btn btn-primary" :disabled="busy || loading || !editText.trim()" @click="submitEdit">{{ t('common.save') }}</button></div></template>
      </BaseDialog>
      <BaseDialog :show="!!statusTarget" :title="t('tickets.status')" width="narrow" @close="statusTarget = null"><div class="space-y-2"><p class="text-sm">{{ t('tickets.status') }} <TicketStatusBadge v-if="statusTarget" :status="statusTarget" /></p><label class="input-label" for="ticket-reason">{{ t('tickets.reason') }}</label><textarea id="ticket-reason" v-model="reason" rows="3" class="input w-full" :placeholder="t('tickets.reasonPlaceholder')" /><p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p></div><template #footer><div class="flex justify-end gap-2"><button class="btn btn-secondary" type="button" @click="statusTarget = null">{{ t('common.cancel') }}</button><button class="btn btn-primary" :disabled="busy || loading || !reason.trim()" type="button" @click="confirmStatus">{{ t('common.confirm') }}</button></div></template></BaseDialog>
    </template>
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useMediaQuery } from '@vueuse/core'
import { marked, Renderer } from 'marked'
import DOMPurify from 'dompurify'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import TicketStatusBadge from './TicketStatusBadge.vue'
import { useTicketApi, ticketStatuses, ticketPriorities, type TicketCategory, type TicketPerson, type TicketReference, type TicketReferenceType, type TicketStats, type TicketTemplate, type TicketQueue, type TicketStatus, type TicketPriority, type TicketVisibility, type TicketMessage } from '@/api/tickets'
import { useTicketWorkspace } from './useTicketWorkspace'

const props = withDefaults(defineProps<{ admin?: boolean; currentUserId?: number; enabled?: boolean; initialId?: number; initialReference?: { type: TicketReferenceType; id: string } }>(), { admin: false, enabled: true })
const { t, locale } = useI18n()
const wideScreen = useMediaQuery('(min-width: 1024px)')
const api = useTicketApi(props.admin)
const { items, detail, newMessageAfterSequence, counts, total, filters, loading, busy, error, enabled, loadList, open, closeDetail, create, reply, update, editSubject, editMessage, loadOlder } = useTicketWorkspace(api, props.admin)
watch(() => props.enabled, value => { enabled.value = value }, { immediate: true })
const search = ref('')
const selectedIds = ref<number[]>([])
const batchField = ref<'assignee_id'|'priority'|'category_id'>('assignee_id')
const batchValue = ref<number|string|null>()
const batchFields = computed(() => [
  { value: 'assignee_id', label: t('tickets.assignee') },
  { value: 'priority', label: t('tickets.priority') },
  { value: 'category_id', label: t('tickets.category') }
])
const batchOptions = computed(() => batchField.value === 'assignee_id' ? assigneeOptions.value :
  batchField.value === 'priority' ? priorityOptions.value : activeCategories.value)
function togglePage(event: Event) {
  selectedIds.value = (event.target as HTMLInputElement).checked ? items.value.map(item => item.id) : []
}
watch(items, () => { selectedIds.value = selectedIds.value.filter(id => items.value.some(item => item.id === id)) })
async function applyBatch() {
  if (busy.value || loading.value || batchValue.value === undefined) return
  busy.value = true
  const failed: string[] = []
  const field = batchField.value
  const value = batchValue.value
  for (const item of items.value.filter(item => selectedIds.value.includes(item.id))) {
    try {
      const change = field === 'assignee_id' ? { assignee_id: value === null ? null : Number(value) } :
        field === 'priority' ? { priority: value as TicketPriority } : { category_id: Number(value) }
      await api.update(item.id, { version: item.version, ...change })
      selectedIds.value = selectedIds.value.filter(id => id !== item.id)
    } catch { failed.push(item.number) }
  }
  busy.value = false
  await loadList()
  if (failed.length) error.value = t('tickets.batchFailed', { tickets: failed.join(', ') })
}
const categories = ref<TicketCategory[]>([])
const assignees = ref<TicketPerson[]>([])
const templates = ref<TicketTemplate[]>([])
const users = ref<TicketPerson[]>([])
const records = ref<TicketReference[]>([])
const stats = ref<TicketStats>()
const days = ref(30)
const periods = computed(() => [7,30,90].map(value => ({ value, label: t(value === 7 ? 'tickets.last7' : value === 30 ? 'tickets.last30' : 'tickets.last90') })))
const statusOptions = computed(() => ticketStatuses.map(value => ({ value, label: t('tickets.statuses.' + value) })))
const priorityOptions = computed(() => ticketPriorities.map(value => ({ value, label: t('tickets.priorities.' + value) })))
const createPriorityOptions = computed(() => [{ value: '', label: t('tickets.defaultPriority') }, ...priorityOptions.value])
const categoryOptions = computed(() => categories.value.map(item => ({ value: item.id, label: item.name })))
const activeCategories = computed(() => categories.value.filter(item => item.enabled).map(item => ({ value: item.id, label: item.name })))
const statusFilters = computed(() => [{ value: '', label: t('tickets.anyStatus') }, ...statusOptions.value])
const priorityFilters = computed(() => [{ value: '', label: t('tickets.anyPriority') }, ...priorityOptions.value])
const categoryFilters = computed(() => [{ value: null, label: t('tickets.anyCategory') }, ...categoryOptions.value])
const assigneeOptions = computed(() => [{ value: null, label: t('tickets.unassigned') }, ...assignees.value.map(item => ({ value: item.id, label: item.name }))])
const userOptions = computed(() => users.value.map(item => ({ value: item.id, label: item.email || item.name })))
const sortOptions = computed(() => [{ value: 'updated_at_desc', label: t('tickets.sortNewest') }, { value: 'updated_at_asc', label: t('tickets.sortOldest') }])
const queues: TicketQueue[] = ['all','pending','mine','unassigned','waiting_user','resolved','closed']
function queueLabel(queue: TicketQueue) { return t(['all','mine','unassigned'].includes(queue) ? 'tickets.' + queue : 'tickets.statuses.' + queue) }
const metrics = computed(() => [
  { key: 'pending', label: queueLabel('pending'), icon: 'chat', tone: 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300' },
  { key: 'unassigned', label: t('tickets.unassigned'), icon: 'user', tone: 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-300' },
  { key: 'overdue', label: t('tickets.overdue'), icon: 'clock', tone: 'bg-red-50 text-red-600 dark:bg-red-900/30 dark:text-red-300' },
  { key: 'waiting_user', label: queueLabel('waiting_user'), icon: 'document', tone: 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300' }
] as const)
const statisticMetrics = computed(() => [
  { label: t('tickets.totalCreated'), value: stats.value?.total ?? '—' },
  { label: t('tickets.firstResponse'), value: stats.value?.first_response_seconds != null ? formatDuration(stats.value.first_response_seconds) : '—' },
  { label: t('tickets.resolution'), value: stats.value?.resolution_seconds != null ? formatDuration(stats.value.resolution_seconds) : '—' },
  { label: t('tickets.finalClose'), value: stats.value?.final_close_seconds != null ? formatDuration(stats.value.final_close_seconds) : '—' },
  { label: t('tickets.reopenRate'), value: stats.value ? (stats.value.reopen_rate * 100).toFixed(1) + '%' : '—' }
])
function formatDate(value: string) { return new Date(value).toLocaleString(locale.value, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) }
function formatDuration(seconds: number) { if (seconds < 3600) return Math.round(seconds / 60) + ' ' + t('tickets.minute'); if (seconds < 86400) return Math.round(seconds / 3600) + ' ' + t('tickets.hour'); return (seconds / 86400).toFixed(1) + ' ' + t('tickets.day') }
function priorityTone(value: TicketPriority = 'normal') { return {low: 'text-gray-500', normal: 'text-blue-600 dark:text-blue-400', high: 'text-amber-600 dark:text-amber-400', urgent: 'text-red-600 dark:text-red-400'}[value] }
const messageRenderer = new Renderer()
messageRenderer.html = ({ text }) => text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
function parseTransition(label: string) {
  try {
    const value: unknown = JSON.parse(label)
    if (value && typeof value === 'object' && 'from' in value && 'to' in value) return value as { from: unknown; to: unknown }
  } catch { /* Older events use plain text. */ }
  return null
}
function formatStatusChange(label: string, type = 'status_changed') {
  const match = /^([a-z_]+)\s*→\s*([a-z_]+)(?:\s*:\s*([\s\S]*))?(?:\s*\(message #\d+\))?$/.exec(label)
  if (!match || !ticketStatuses.includes(match[1] as TicketStatus) || !ticketStatuses.includes(match[2] as TicketStatus)) return t('tickets.events.' + type)
  const transition = t('tickets.eventTransition', { from: t('tickets.statuses.' + match[1]), to: t('tickets.statuses.' + match[2]) })
  const reason = match[3] === 'Resolution confirmation period elapsed' ? t('tickets.autoCloseReason') : match[3]
  return reason ? t('tickets.eventReason', { transition, reason }) : transition
}
function formatSubjectChange(label: string) {
  const values = parseTransition(label)
  if (!values || typeof values.from !== 'string' || typeof values.to !== 'string') return t('tickets.events.subject_changed')
  return t('tickets.subjectChanged', { from: values.from, to: values.to })
}
function assigneeLabel(value: unknown) {
  if (value && typeof value === 'object' && 'kind' in value) {
    if (value.kind === 'unassigned') return t('tickets.unassigned')
    if (value.kind === 'person' && 'name' in value && typeof value.name === 'string') return value.name
  }
  return t('tickets.assigneeUnavailable')
}
function formatPriorityChange(label: string) {
  const [from, to] = label.split(' → ')
  if (ticketPriorities.includes(from as TicketPriority) && ticketPriorities.includes(to as TicketPriority)) {
    return t('tickets.priorityChanged', { from: t('tickets.priorities.' + from), to: t('tickets.priorities.' + to) })
  }
  return null
}
function formatSystemMessage(body: string) {
  if (body.startsWith('subject_changed:')) return formatSubjectChange(body.slice('subject_changed:'.length))
  return formatPriorityChange(body) ?? formatStatusChange(body)
}
function formatEvent(type: string, label: string) {
  if (['status_changed', 'resolved', 'closed', 'reopened'].includes(type)) return formatStatusChange(label, type)
  if (type === 'subject_changed') return formatSubjectChange(label)
  if (type === 'assigned') {
    const values = parseTransition(label)
    if (values) return t('tickets.assignmentChanged', { from: assigneeLabel(values.from), to: assigneeLabel(values.to) })
    return t('tickets.events.assigned')
  }
  if (type === 'priority_changed') return formatPriorityChange(label) ?? t('tickets.events.priority_changed')
  if (type === 'category_changed') return t('tickets.categoryChanged', { change: label })
  const types = ['created', 'replied', 'noted', 'overdue', 'message_edited', 'priority_changed']
  return t(types.includes(type) ? 'tickets.events.' + type : 'tickets.eventRecorded')
}
function renderMessage(value: string) {
  return DOMPurify.sanitize(marked.parse(value, { async: false, breaks: true, renderer: messageRenderer }), { ALLOWED_TAGS: ['p','br','strong','em','s','ul','ol','li','blockquote','pre','code','a','h1','h2','h3'], ALLOWED_ATTR: ['href'], FORBID_TAGS: ['img'] })
}
async function loadStats() { try { stats.value = await api.stats(days.value) } catch { stats.value = undefined } }
function applyFilters() { filters.search = search.value; filters.page = 1; void loadList() }
function selectQueue(queue: TicketQueue) { filters.queue = queue; filters.overdue = false; filters.status = ''; applyFilters() }
function chooseMetric(key: 'pending' | 'unassigned' | 'overdue' | 'waiting_user') { if (key === 'overdue') { filters.queue = 'all'; filters.overdue = true; applyFilters() } else selectQueue(key) }
function changePage(page: number) { filters.page = page; void loadList() }
function changeSize(size: number) { filters.page_size = size; filters.page = 1; void loadList() }
function returnList() { if (closeDetail()) { void loadList(); if (props.admin) void loadStats() } }
const attributes = reactive({ status: 'pending' as TicketStatus, priority: 'normal' as TicketPriority, category_id: 0, assignee_id: null as number | null })
watch(detail, value => { if (value) Object.assign(attributes, { status: value.status, priority: value.priority ?? 'normal', category_id: value.category.id, assignee_id: value.assignee?.id ?? null }) })
const propertyCategories = computed(() => categoryOptions.value.filter(option => option.value === detail.value?.category.id || categories.value.some(category => category.id === option.value && category.enabled)))
const propertiesChanged = computed(() => props.admin && !!detail.value && (attributes.status !== detail.value.status || attributes.priority !== (detail.value.priority ?? 'normal') || attributes.category_id !== detail.value.category.id || attributes.assignee_id !== (detail.value.assignee?.id ?? null)))
async function saveProperties() { if (!detail.value) return; if (attributes.status !== detail.value.status && (attributes.status === 'closed' || detail.value.status === 'closed' || detail.value.status === 'resolved')) { beginStatus(attributes.status, { ...attributes }); return } await update({ ...attributes }) }
const statusTarget = ref<TicketStatus | null>(null)
const pendingAttributes = ref<typeof attributes | null>(null)
const reason = ref('')
function beginStatus(status: TicketStatus, change?: typeof attributes) { reason.value = ''; pendingAttributes.value = change || null; statusTarget.value = status }
async function confirmStatus() { if (statusTarget.value && await update({ ...pendingAttributes.value, status: statusTarget.value, reason: reason.value.trim() })) statusTarget.value = null }
const modes: TicketVisibility[] = ['public','internal']
const visibility = ref<TicketVisibility>('public')
const replyDrafts = reactive({ public: { body: '', files: [] as File[] }, internal: { body: '', files: [] as File[] } })
const replyBody = computed({
  get: () => replyDrafts[visibility.value].body,
  set: value => { replyDrafts[visibility.value].body = value }
})
const replyStatus = ref<TicketStatus | ''>('')
const replyFiles = computed({
  get: () => replyDrafts[visibility.value].files,
  set: value => { replyDrafts[visibility.value].files = value }
})
const propertyStatuses = computed(() => statusOptions.value.filter(option =>
  detail.value?.status === 'closed' ? ['closed','pending'].includes(option.value) :
  detail.value?.status === 'resolved' ? ['resolved','pending','closed'].includes(option.value) :
  true))
const replyStatuses = computed(() => [{ value: '', label: t('tickets.keepStatus') }, ...propertyStatuses.value.filter(option => option.value !== 'closed')])
const templateId = ref<number | null>(null)
const templateOptions = computed(() => [{ value: null, label: t('tickets.chooseTemplate') }, ...templates.value.filter(item => item.enabled && (!item.category_id || item.category_id === detail.value?.category.id)).map(item => ({ value: item.id, label: item.name }))])
function useTemplate(value: unknown) { templateId.value = Number(value) || null; const template = templates.value.find(item => item.id === value); if (template) replyBody.value += (replyBody.value ? '\n\n' : '') + template.body }
watch(() => detail.value?.id, () => {
  replyDrafts.public = { body: '', files: [] }
  replyDrafts.internal = { body: '', files: [] }
  visibility.value = 'public'
  replyStatus.value = ''
  templateId.value = null
})
async function sendReply() { if (await reply(replyBody.value, replyFiles.value, visibility.value, visibility.value === 'public' ? replyStatus.value || undefined : undefined)) { replyBody.value = ''; replyFiles.value = []; replyStatus.value = ''; templateId.value = null } }
const editing = ref(false)
const editMessageId = ref<number | null>(null)
const editText = ref('')
function beginEdit(message?: TicketMessage) {
  editMessageId.value = message?.id ?? null
  editText.value = message?.body ?? detail.value?.subject ?? ''
  editing.value = true
}
async function submitEdit() {
  const saved = editMessageId.value
    ? await editMessage(editMessageId.value, editText.value)
    : await editSubject(editText.value.trim())
  if (saved) editing.value = false
}
const creating = ref(false)
const draft = reactive({ user_id: undefined as number | undefined, category_id: 0, priority: '' as TicketPriority | '', subject: '', body: '' })
const createFiles = ref<File[]>([])
const referenceType = ref<TicketReferenceType | ''>('')
const referenceId = ref<string | null>(null)
const referenceUnavailable = ref(false)
watch(referenceId, value => { if (value) referenceUnavailable.value = false })
const referenceOptions = computed(() => [{ value: '', label: t('tickets.noRecord') }, ...(['usage','order','group','api_key','ticket'] as TicketReferenceType[]).map(value => ({ value, label: t('tickets.references.' + value) }))])
const recordOptions = computed(() => records.value.map(item => ({ value: item.id, label: item.label })))
const categoryDescription = computed(() => categories.value.find(item => item.id === draft.category_id)?.description)
function startCreate() {
  referenceUnavailable.value = false
  referenceGeneration++
  Object.assign(draft, { user_id: undefined, category_id: 0, priority: '', subject: '', body: '' })
  createFiles.value = []; records.value = []; referenceType.value = ''; referenceId.value = null
  creating.value = true
  if (props.admin) void searchUsers('')
}
function selectFiles(event: Event, initial: boolean) { const input = event.target as HTMLInputElement; (initial ? createFiles : replyFiles).value.push(...Array.from(input.files || [])); input.value = '' }
async function searchUsers(query: string) { try { users.value = await api.users(query) } catch { users.value = [] } }
let referenceGeneration = 0
async function searchRecords(query: string) {
  const generation = ++referenceGeneration
  const type = referenceType.value
  const userId = draft.user_id
  if (!type || (props.admin && !userId)) return
  try {
    const result = await api.references(type, query, userId)
    if (generation === referenceGeneration && type === referenceType.value && userId === draft.user_id) records.value = result
  } catch {
    if (generation === referenceGeneration) records.value = []
  }
}
function changeReference() {
  referenceUnavailable.value = false
  referenceGeneration++
  referenceId.value = null
  records.value = []
  void searchRecords('')
}
watch(() => draft.user_id, () => { referenceType.value = ''; changeReference() }, { flush: 'sync' })
async function submitCreate() {
  if (await create({ ...draft, priority: draft.priority || undefined, body: draft.body.trim(), subject: draft.subject.trim(), references: referenceType.value && referenceId.value ? [{ type: referenceType.value, id: referenceId.value }] : [], files: createFiles.value })) creating.value = false
}
async function download(id: number, filename: string) {
  if (!detail.value) return
  try { const blob = await api.download(detail.value.id, id); const url = URL.createObjectURL(blob); const anchor = document.createElement('a'); anchor.href = url; anchor.download = filename; anchor.click(); setTimeout(() => URL.revokeObjectURL(url), 1000) } catch (err) { error.value = (err as Error).message || t('tickets.operationFailed') }
}
let refreshTimer: ReturnType<typeof setInterval> | undefined
async function refreshVisible() {
  if (document.visibilityState !== 'visible' || busy.value || loading.value || creating.value || editing.value || statusTarget.value || !enabled.value) return
  if (detail.value) {
    if (!replyBody.value.trim() && replyFiles.value.length === 0 && !propertiesChanged.value) await open(detail.value.id)
  } else await loadList()
}
onBeforeUnmount(() => { if (refreshTimer) clearInterval(refreshTimer) })
onMounted(async () => {
  refreshTimer = setInterval(() => void refreshVisible(), 30000)
  if (!enabled.value && !props.admin) return
  void loadList()
  try {
    categories.value = await api.categories()
    if (props.admin) {
      [assignees.value, templates.value] = await Promise.all([api.assignees(), api.templates()])
      void loadStats()
    }
    if (props.initialId) {
      await open(props.initialId)
    } else if (props.initialReference && !props.admin) {
      const shortcut = props.initialReference
      startCreate()
      referenceType.value = shortcut.type
      const search = searchRecords(shortcut.id)
      const generation = referenceGeneration
      await search
      if (generation !== referenceGeneration || !creating.value) return
      const record = records.value.find(value => value.id === shortcut.id)
      if (record) referenceId.value = record.id
      else referenceUnavailable.value = true
    }
  } catch (err) {
    error.value = (err as Error).message || t('tickets.operationFailed')
  }
})
</script>
<style scoped>
.ticket-markdown :deep(pre) { overflow: auto; border-radius: 8px; padding: 12px; background: rgb(0 0 0 / 6%); font-size: 12px; }
.ticket-markdown :deep(code) { font-family: monospace; font-size: .93em; }
.ticket-markdown :deep(a) { text-decoration: underline; overflow-wrap: anywhere; }
.ticket-markdown :deep(p + p) { margin-top: 0.65rem; }
.ticket-markdown :deep(ul), .ticket-markdown :deep(ol) { padding-left: 1.5rem; list-style: revert; }
</style>
