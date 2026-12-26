<template>
  <component :is="inShell ? Passthrough : AuthShell">
    <div class="auth-panel flex min-h-0 flex-col" :class="{ 'auth-form': formPage }">
      <slot />

      <!-- Footer Links -->
      <div v-if="$slots.footer" class="mt-6 flex-none text-center text-sm">
        <slot name="footer" />
      </div>
    </div>
  </component>
</template>

<script setup lang="ts">
import { inject, type FunctionalComponent } from 'vue'
import AuthShell from './AuthShell.vue'
import { AUTH_SHELL_KEY } from './authShellKey'

defineProps<{ formPage?: boolean }>()

// 路由带 meta.authShell 时外壳由 App 常驻提供，否则自带外壳独立成页。
const inShell = inject(AUTH_SHELL_KEY, false)
const Passthrough: FunctionalComponent = (_, { slots }) => slots.default?.()
</script>

<style scoped>
.auth-panel {
  animation: auth-panel-in 0.36s cubic-bezier(0.22, 1, 0.36, 1) both;
}
.auth-form {
  --accent: #aa4d2c;
  --hover: #913d20;
  --on-accent: white;
  --edge: #d1cdc3;
  --field: #fff;
}
.auth-form:where(.dark *) {
  --accent: #e7ac93;
  --hover: #f4bea8;
  --on-accent: #211f1c;
  --edge: #605d55;
  --field: #30302e;
}
.auth-form :deep(.auth-title) {
  color: inherit;
  font-size: clamp(30px, 4vw, 32px);
  line-height: 40px;
  text-align: center;
  letter-spacing: -0.02em;
}
.auth-form :deep(.input) {
  min-height: 48px;
  border-radius: 10px;
}
.auth-form :deep(.input:not(.font-mono)) { font-size: 16px; }
.auth-form :deep(.input:enabled:not([readonly])) { background: var(--field); }
.auth-form :deep(.input:not(.input-error, .border-green-500, .border-red-500)) {
  border-color: var(--edge);
}
.auth-form :deep(.input:not(.input-error, .border-green-500, .border-red-500):focus) {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 18%, transparent);
}
.auth-form :deep(.btn) {
  min-height: 46px;
  height: auto;
  border-radius: 10px;
}
.auth-form :deep(.btn-primary) {
  min-height: 48px;
  font-size: 16px;
  color: var(--on-accent);
  background: var(--accent);
}
.auth-form :deep(.btn-primary:enabled:hover) { background: var(--hover); }
.auth-form :deep(.btn-secondary:not(:hover)) {
  border-color: var(--edge);
  background: transparent;
}
.auth-form :deep(a:not(.btn)) { color: var(--accent); }
.auth-form :deep(a:not(.btn):hover) { text-decoration: underline; }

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
