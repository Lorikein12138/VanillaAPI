<template><AppLayout><TicketWorkspace admin :current-user-id="auth.user?.id" :initial-id="ticketId" /></AppLayout></template>
<script setup lang="ts">
import AppLayout from '@/components/layout/AppLayout.vue'
import TicketWorkspace from '@/components/tickets/TicketWorkspace.vue'
import { useAuthStore } from '@/stores/auth'
import { computed } from 'vue'
import { useRoute } from 'vue-router'
const auth = useAuthStore()
const route = useRoute()
const ticketId = computed(() => Number(route.query.id) || undefined)
</script>
