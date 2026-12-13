<template>
  <component :is="inShell ? Passthrough : AuthShell">
    <div class="auth-panel flex min-h-0 flex-col">
      <slot />

      <!-- Footer Links -->
      <div class="mt-6 flex-none text-center text-sm">
        <slot name="footer" />
      </div>
    </div>
  </component>
</template>

<script setup lang="ts">
import { inject, type FunctionalComponent } from 'vue'
import AuthShell from './AuthShell.vue'
import { AUTH_SHELL_KEY } from './authShellKey'

// 路由带 meta.authShell 时外壳由 App 常驻提供，这里只出卡片；否则自带外壳独立成页。
const inShell = inject(AUTH_SHELL_KEY, false)
const Passthrough: FunctionalComponent = (_, { slots }) => slots.default?.()
</script>

<style scoped>
.auth-panel {
  animation: auth-panel-in 0.36s cubic-bezier(0.22, 1, 0.36, 1) both;
}

@keyframes auth-panel-in {
  from {
    opacity: 0;
    transform: translateY(6px);
  }
}

@media (prefers-reduced-motion: reduce) {
  .auth-panel {
    animation: none;
  }
}
</style>
