<template>
  <div class="auth-shell min-h-screen bg-[#faf9f5] text-[#141413] dark:bg-[#1f1e1b] dark:text-[#faf9f5]">
    <EntryHeader :name="appStore.siteName">
      <button
        type="button"
        class="flex h-10 w-10 items-center justify-center rounded-full hover:bg-gray-500/10"
        :aria-label="t(isDark ? 'home.switchToLight' : 'home.switchToDark')"
        @click="toggleTheme"
      >
        <Icon :name="isDark ? 'sun' : 'moon'" size="md" />
      </button>
    </EntryHeader>
    <main class="mx-auto grid w-[88%] max-w-7xl items-center gap-4 py-4 lg:gap-10 lg:py-8 lg:min-h-[calc(100svh-84px)] lg:grid-cols-2 lg:pb-16">
      <div class="flex flex-col items-center gap-4 max-lg:order-last max-lg:mt-4">
        <VanillaVine class="hidden w-full max-w-[30rem] lg:block" />
        <ClubSignature :logo="logo" class="max-w-44 lg:max-w-60" />
      </div>
      <div class="mx-auto w-full min-w-0 max-w-[26rem]">
        <slot />
      </div>
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, provide } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores'
import { useThemeToggle } from '@/composables/useThemeToggle'
import { AUTH_SHELL_KEY } from './authShellKey'
import ClubSignature from '@/components/home/ClubSignature.vue'
import VanillaVine from '@/components/home/VanillaVine.vue'
import { sanitizeUrl } from '@/utils/url'
import EntryHeader from './EntryHeader.vue'

provide(AUTH_SHELL_KEY, true)
const { t } = useI18n()
const appStore = useAppStore()
const logo = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo || '', {
  allowRelative: true, allowDataUrl: true
}) || '/logo.svg')
const { isDark, toggleTheme } = useThemeToggle()

onMounted(() => {
  if (!appStore.publicSettingsLoaded) void appStore.fetchPublicSettings()
})
</script>
