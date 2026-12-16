<template>
  <dl class="text-xs" :class="aligned ? 'divide-y divide-gray-200/70 dark:divide-dark-700/75' : 'space-y-1'">
    <div v-for="{ key, label, value } in prices" :key="key + label" :class="aligned ? 'grid grid-cols-2 gap-2 py-0.5' : 'flex flex-wrap justify-between gap-x-2'">
      <dt class="text-gray-600 [overflow-wrap:anywhere] dark:text-dark-300">{{ label }}</dt>
      <dd :class="{ 'text-right': aligned }" class="[overflow-wrap:anywhere] font-mono font-semibold tabular-nums text-gray-900 dark:text-gray-50" :data-price-field="key">{{ value }}</dd>
    </div>
  </dl>
</template>

<script setup lang="ts">
defineProps<{ prices: { key: string; label: string; value: string }[]; aligned?: boolean }>()
</script>
