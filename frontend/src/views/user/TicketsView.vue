<template><AppLayout><TicketWorkspace :enabled="enabled" :initial-id="ticketId" :initial-reference="reference" /></AppLayout></template>
<script setup lang="ts">
import AppLayout from '@/components/layout/AppLayout.vue'
import TicketWorkspace from '@/components/tickets/TicketWorkspace.vue'
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import type { TicketReferenceType } from '@/api/tickets'
import { useAppStore } from '@/stores/app'
const app = useAppStore()
const route = useRoute()
const ticketId = computed(() => Number(route.query.id) || undefined)
const reference = computed<{ type: TicketReferenceType; id: string } | undefined>(() => {
  const type = route.query.reference_type
  const id = route.query.reference_id
  return (type === 'usage' || type === 'order') && typeof id === 'string' ? { type, id } : undefined
})
const enabled = computed(() => app.cachedPublicSettings?.support_tickets_enabled === true)
</script>
