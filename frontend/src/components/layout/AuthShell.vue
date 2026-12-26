<template>
  <div class="auth-shell">
    <div class="auth-column">
      <EntryHeader :name="appStore.siteName" auth>
        <button
          type="button"
          class="theme-toggle flex h-11 w-11 items-center justify-center rounded-full"
          :aria-label="t(isDark ? 'home.switchToLight' : 'home.switchToDark')"
          @click="toggleTheme"
        >
          <Icon :name="isDark ? 'sun' : 'moon'" size="md" />
        </button>
      </EntryHeader>
      <main class="auth-content">
        <slot />
      </main>
    </div>
    <AuthModelShowcase />
  </div>
</template>

<script setup lang="ts">
import { onMounted, provide } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores'
import { useThemeToggle } from '@/composables/useThemeToggle'
import { AUTH_SHELL_KEY } from './authShellKey'
import AuthModelShowcase from '@/components/auth/AuthModelShowcase.vue'
import EntryHeader from './EntryHeader.vue'

provide(AUTH_SHELL_KEY, true)
const { t } = useI18n()
const appStore = useAppStore()
const { isDark, toggleTheme } = useThemeToggle()

onMounted(() => {
  if (!appStore.publicSettingsLoaded) void appStore.fetchPublicSettings()
})
</script>

<style scoped>
.auth-shell {
  --apricot: #f4eee3;
  --wheat: #f0f2e7;
  --center: #fcfbf7;
  --ink: #252d27;
  color: var(--ink);
  background:
    radial-gradient(ellipse 52% 82% at left bottom, var(--apricot), transparent),
    radial-gradient(ellipse 52% 82% at right bottom, var(--wheat), transparent),
    var(--center);
  position: relative;
  isolation: isolate;
  display: grid;
  align-items: center;
}
.auth-column {
  min-width: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 22px;
  min-height: 100svh;
  padding: 56px clamp(10px, (100vw - 300px) / 2, 24px) calc(88px + env(safe-area-inset-bottom, 0px));
}
.auth-shell:where(.dark *) {
  --apricot: #332d26;
  --wheat: #283129;
  --center: #1f201d;
  --ink: #faf9f5;
}
.theme-toggle {
  background: var(--center);
  border: 1px solid color-mix(in srgb, var(--ink) 16%, transparent);
}
.theme-toggle:hover {
  border-color: color-mix(in srgb, var(--ink) 45%, transparent);
}
.auth-content {
  width: min(100%, 396px);
  overflow-wrap: anywhere;
}
@media (min-width: 960px) {
  .auth-shell {
    --apricot: #f5ddca;
    --wheat: #dce9dc;
    grid-template-columns: max(428px, 40%) minmax(0, 1fr);
    padding-inline: max(0px, (100% - 1560px) / 2);
    background:
      radial-gradient(ellipse 42% 55% at 70% 38%, var(--wheat), transparent),
      radial-gradient(ellipse 46% 57% at 84% 68%, var(--apricot), transparent),
      var(--center);
  }
  .auth-shell:where(.dark *) {
    --apricot: #754b3499;
    --wheat: #395447;
    --center: #191d1b;
  }
  .auth-content { max-width: 368px; }
}
@media (max-width: 600px) {
  .auth-column {
    justify-content: flex-start;
    gap: 14px;
    padding-bottom: calc(40px + env(safe-area-inset-bottom, 0px));
  }
}
</style>
