<template>
  <!-- Custom Home Content: Full Page Mode -->
  <div v-if="hasHomeContent" class="min-h-screen">
    <!-- iframe mode -->
    <iframe
      v-if="isHomeContentUrl"
      :src="homeIframeSrc"
      class="h-screen w-full border-0"
      allowfullscreen
    ></iframe>
    <!-- HTML mode - SECURITY: homeContent is admin-only setting, XSS risk is acceptable -->
    <div v-else v-html="homeContent"></div>
  </div>

  <!-- Compact Home Page -->
  <div
    v-else-if="compactHomeEnabled"
    data-testid="compact-home"
    class="flex min-h-screen flex-col bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white"
  >
    <header class="border-b border-gray-200 px-4 py-4 sm:px-6 dark:border-dark-800">
      <nav class="mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-3 sm:gap-4">
        <div class="flex min-w-0 flex-1 items-center gap-3">
          <img
            :src="siteLogo || '/logo.svg'"
            alt="Logo"
            class="h-9 w-9 shrink-0 rounded-lg object-contain"
          />
          <span class="min-w-0 truncate font-serif text-lg">{{ siteName }}</span>
        </div>
        <div class="flex max-w-full shrink-0 flex-wrap items-center justify-end gap-2">
          <LocaleSwitcher />
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-gray-500 hover:bg-gray-100 dark:text-dark-400 dark:hover:bg-dark-800"
            :title="t('home.viewDocs')"
          >
            <Icon name="book" size="md" />
          </a>
          <router-link
            v-if="showModelPlazaEntry"
            to="/model-plaza"
            class="flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-sm font-medium text-gray-500 hover:bg-gray-100 hover:text-gray-700 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white"
            :title="t('nav.modelPlaza')"
          >
            <Icon name="grid" size="md" />
            <span class="hidden sm:inline">{{ t('nav.modelPlaza') }}</span>
          </router-link>
          <router-link
            v-if="detectionStore.publicEnabled"
            to="/group-detection"
            class="flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-sm font-medium text-gray-500 hover:bg-gray-100 hover:text-gray-700 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white"
            :title="t('channelDetection.publicTitle')"
          >
            <Icon name="chart" size="md" />
            <span class="hidden sm:inline">{{ t('channelDetection.publicTitle') }}</span>
          </router-link>
          <button
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-gray-500 hover:bg-gray-100 dark:text-dark-400 dark:hover:bg-dark-800"
            :title="isDark ? t('home.switchToLight') : t('home.switchToDark')"
            @click="toggleTheme"
          >
            <Icon v-if="isDark" name="sun" size="md" />
            <Icon v-else name="moon" size="md" />
          </button>
          <router-link
            :to="isAuthenticated ? dashboardPath : '/login'"
            class="inline-flex min-h-10 shrink-0 items-center justify-center rounded-lg bg-gray-950 px-4 py-2 text-sm font-medium text-gray-50 hover:bg-gray-800 dark:bg-dark-50 dark:text-gray-950 dark:hover:bg-dark-200"
          >
            {{ isAuthenticated ? t('home.dashboard') : t('home.login') }}
          </router-link>
        </div>
      </nav>
    </header>

    <main class="flex min-w-0 flex-1 items-center justify-center px-4 py-16 sm:px-6">
      <div class="min-w-0 max-w-2xl text-center">
        <img
          :src="siteLogo || '/logo.svg'"
          alt="Logo"
          class="mx-auto mb-6 h-20 w-20 rounded-2xl object-contain"
        />
        <h1 class="[overflow-wrap:anywhere] text-3xl font-serif font-normal md:text-4xl">{{ siteName }}</h1>
        <p class="mt-4 whitespace-pre-wrap [overflow-wrap:anywhere] text-base text-gray-600 dark:text-dark-300">{{ siteSubtitle }}</p>
        <router-link
          :to="isAuthenticated ? dashboardPath : '/login'"
          class="mt-8 inline-flex min-h-10 items-center justify-center rounded-lg bg-gray-950 px-5 py-2.5 text-sm font-medium text-gray-50 hover:bg-gray-800 dark:bg-dark-50 dark:text-gray-950 dark:hover:bg-dark-200"
        >
          {{ isAuthenticated ? t('home.goToDashboard') : t('home.login') }}
        </router-link>
      </div>
    </main>

    <footer class="min-w-0 border-t border-gray-200 px-4 py-5 text-center text-sm text-gray-500 [overflow-wrap:anywhere] sm:px-6 dark:border-dark-800 dark:text-dark-400">
      &copy; {{ currentYear }} {{ siteName }}
    </footer>
  </div>

  <div v-else class="entry-home bg-[#faf9f5] text-[#141413] dark:bg-[#1f1e1b] dark:text-[#faf9f5]">
    <EntryHeader :name="siteName" floating :travel="travel">
      <template #left>
        <a v-if="docUrl" :href="docUrl" class="dock-link" :title="t('home.docs')">
          <Icon name="book" size="md" aria-hidden="true" />
          <span>{{ t('home.docs') }}</span>
        </a>
        <router-link v-if="isAuthenticated" :to="dashboardPath" class="dock-link" :title="t('home.dashboard')">
          <Icon name="grid" size="md" aria-hidden="true" />
          <span>{{ t('home.dashboard') }}</span>
        </router-link>
      </template>
      <button v-if="isAuthenticated" type="button" class="dock-link dock-logout" :disabled="loggingOut" @click="logout">
        {{ t('nav.logout') }}
      </button>
      <template v-else>
        <router-link to="/login" class="dock-link" :title="t('home.login')">
          {{ t('home.login') }}
        </router-link>
        <router-link v-if="canRegister" to="/register" class="dock-link dock-primary" :title="t('home.entry.register')">
          <Icon name="userPlus" size="md" aria-hidden="true" />
          <span>{{ t('home.entry.register') }}</span>
        </router-link>
      </template>
    </EntryHeader>
    <main ref="viewport">
      <GlassStory :position="position" :name="siteName" :models="showModelPlazaEntry ? modelNames : []">
        <template #default>
          <router-link class="primary" :to="isAuthenticated ? '/keys' : canRegister ? '/register' : '/login'">
            {{ t(isAuthenticated ? 'home.entry.manage' : 'home.entry.story.begin') }}
          </router-link>
          <a v-if="docUrl" :href="docUrl">{{ t('home.docs') }} ↗</a>
          <router-link v-if="showModelPlazaEntry" to="/model-plaza">{{ t('nav.modelPlaza') }} ↗</router-link>
        </template>
        <template #finale>
          <section ref="resources" class="resources" :inert="!atEnd" :class="{ shown: atEnd }">
            <div class="directory">
              <h2>{{ siteName }}</h2>
              <nav class="link-grid">
                <div v-for="column in directoryGroups" :key="column.title" class="link-group">
                  <strong>{{ column.title }}</strong>
                  <template v-for="link in column.links" :key="link.url">
                    <router-link v-if="link.internal" :to="link.url">{{ link.label }}</router-link>
                    <a v-else :href="link.url">{{ link.label }}</a>
                  </template>
                </div>
              </nav>
              <details v-if="showModelPlazaEntry" :key="String(isAuthenticated)" ref="catalog" class="browse">
                <summary>{{ t('home.entry.story.pick') }} <span aria-hidden="true">+</span></summary>
                <ModelShelf @loaded="modelNames = $event" />
                <router-link v-if="!modelNames.length" to="/model-plaza">{{ t('nav.modelPlaza') }} ↗</router-link>
              </details>
              <div class="credits">
                <span>© {{ currentYear }} {{ siteName }}</span>
                <div class="preferences">
                  <LocaleSwitcher upward />
                  <button type="button" :aria-label="t(isDark ? 'home.switchToLight' : 'home.switchToDark')" @click="toggleTheme">
                    <Icon :name="isDark ? 'sun' : 'moon'" size="md" />
                  </button>
                </div>
                <button type="button" @click="restart">{{ t('home.entry.story.restart') }} ↑</button>
              </div>
            </div>
          </section>
        </template>
      </GlassStory>
    </main>
  </div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useChannelDetectionStore } from '@/stores/channelDetection'
import { useI18n } from 'vue-i18n'
import { useAuthStore, useAppStore } from '@/stores'
import { useStoryNavigation } from '@/components/home/useStoryNavigation'
import GlassStory from '@/components/home/GlassStory.vue'
import ModelShelf from '@/components/home/ModelShelf.vue'
import EntryHeader from '@/components/layout/EntryHeader.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { detectTheme } from '@/utils/embedded-url'
import { useThemeToggle } from '@/composables/useThemeToggle'

const { t } = useI18n()

const { viewport, resources, position, travel, atEnd, restart } = useStoryNavigation()
const catalog = ref<HTMLDetailsElement>()
watch(atEnd, active => {
  if (!active && catalog.value) catalog.value.open = false
})
const authStore = useAuthStore()
const appStore = useAppStore()

// Site settings - directly from appStore (already initialized from injected config)
const siteName = computed(() => appStore.cachedPublicSettings?.site_name ||
  (appStore.publicSettingsLoaded && appStore.siteName) || 'VanillaAPI')
const siteLogo = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const siteSubtitle = computed(() => appStore.cachedPublicSettings?.site_subtitle || 'AI API Gateway Platform')
const docUrl = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.doc_url || appStore.docUrl || ''))
const homeContent = computed(() => appStore.cachedPublicSettings?.home_content || '')
const hasHomeContent = computed(() => homeContent.value.trim().length > 0)
const compactHomeEnabled = computed(() => appStore.cachedPublicSettings?.compact_home_enabled === true)
const modelPlazaEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.modelPlaza))
const detectionStore = useChannelDetectionStore()

// Check if homeContent is a URL (for iframe display)
const isHomeContentUrl = computed(() => {
  const content = homeContent.value.trim()
  return content.startsWith('http://') || content.startsWith('https://')
})

// Theme
const { isDark, setTheme, toggleTheme } = useThemeToggle()

// The embedded home page gets the theme once through ?theme= (changing src would
// reload it) and reports its own toggle back through postMessage.
const HOME_THEME_MESSAGE_TYPE = 'vanilla-theme'
const initialHomeTheme = detectTheme()
const homeContentOrigin = computed(() => {
  try {
    return new URL(homeContent.value.trim()).origin
  } catch {
    return ''
  }
})
const homeIframeSrc = computed(() => {
  const content = homeContent.value.trim()
  try {
    const url = new URL(content)
    url.searchParams.set('theme', initialHomeTheme)
    return url.toString()
  } catch {
    return content
  }
})

function handleHomeThemeMessage(event: MessageEvent) {
  if (!isHomeContentUrl.value || !homeContentOrigin.value || event.origin !== homeContentOrigin.value) return
  const data = event.data as { type?: unknown; theme?: unknown } | null
  if (!data || data.type !== HOME_THEME_MESSAGE_TYPE) return
  if (data.theme !== 'light' && data.theme !== 'dark') return
  setTheme(data.theme === 'dark')
}

// Auth state
const isAuthenticated = computed(() => authStore.isAuthenticated)
const loggingOut = ref(false)
async function logout() {
  if (loggingOut.value) return
  loggingOut.value = true
  try {
    await authStore.logout()
  } finally {
    loggingOut.value = false
  }
}
const modelPlazaRequiresAuth = computed(
  () => appStore.cachedPublicSettings?.model_plaza_require_auth === true,
)
const showModelPlazaEntry = computed(
  () => modelPlazaEnabled.value && (isAuthenticated.value || !modelPlazaRequiresAuth.value),
)
const isAdmin = computed(() => authStore.isAdmin)
const dashboardPath = computed(() => isAdmin.value ? '/admin/dashboard' : '/dashboard')
const modelNames = ref<string[]>([])
const hasGuides = computed(() => docUrl.value.replace(/\/$/, '') === 'https://blog.lorikein.com/docs/vanilla-api')
const guide = (path:string) => hasGuides.value ? docUrl.value.replace(/\/$/, '') + '/' + path : docUrl.value
const canRegister = computed(() => !isAuthenticated.value && appStore.cachedPublicSettings?.registration_enabled === true && !appStore.cachedPublicSettings.backend_mode_enabled)

const directoryGroups = computed(() => {
  const column = (title: string, links: { label: string; url: string; internal?: boolean }[]) => ({
    title,
    links: links.filter(link => link.url).sort((a, b) => a.label.length - b.label.length),
  })
  return [
    column(t('home.entry.product'), [
      { label: t('nav.modelPlaza'), url: showModelPlazaEntry.value ? '/model-plaza' : '', internal: true },
      { label: t('channelDetection.publicTitle'), url: detectionStore.publicEnabled ? '/group-detection' : '', internal: true },
      { label: t('home.entry.lookup'), url: '/key-usage', internal: true },
    ]),
    column(t('home.entry.developer'), [
      { label: t('home.docs'), url: docUrl.value },
      { label: t('home.entry.quick'), url: hasGuides.value ? guide('quick-start') : '' },
      { label: t('home.entry.api'), url: hasGuides.value ? guide('manual/request') : '' },
    ]),
    ...(hasGuides.value ? [column(t('home.entry.story.tools'), [
      { label: 'Claude Code', url: guide('manual/claude-code-manual') },
      { label: 'Codex', url: guide('manual/codex-manual') },
      { label: 'OpenCode', url: guide('manual/opencode-manual') },
    ])] : []),
    column(t('home.entry.support'), [
      { label: t('home.entry.help'), url: hasGuides.value ? guide('troubleshooting/overview') : '' },
      { label: 'support@lorikein.com', url: 'mailto:support@lorikein.com' },
    ]),
  ].filter(group => group.links.length)
})

// Current year for footer
const currentYear = computed(() => new Date().getFullYear())

// Initialize theme
function initTheme() {
  const savedTheme = localStorage.getItem('theme')
  if (
    savedTheme === 'dark' ||
    (!savedTheme && window.matchMedia('(prefers-color-scheme: dark)').matches)
  ) {
    isDark.value = true
    document.documentElement.classList.add('dark')
  }
}

onMounted(() => {
  void detectionStore.refresh()
  initTheme()
  window.addEventListener('message', handleHomeThemeMessage)

  // Check auth state
  authStore.checkAuth()

  // Ensure public settings are loaded (will use cache if already loaded from injected config)
  if (!appStore.publicSettingsLoaded) {
    appStore.fetchPublicSettings()
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('message', handleHomeThemeMessage)
})
</script>

<style scoped>
.entry-home {
  position: fixed;
  inset: 0;
  overflow: clip;
  overscroll-behavior: none;
  container-type: inline-size;
  --clay: #d97757;
  --paper: #e5e3dd;
  background: var(--paper);
  color: var(--ink);
  --sheet: #f5f4ed;
  --ink: #141413;
  --accent: #984124;
  --muted: #58574f;
  --rule: #d9d7cb;
  --shade: #e8e6dc;
}

.entry-home:where(.dark *) {
  --paper: #1c1b19;
  --sheet: #292824;
  --ink: #faf9f5;
  --accent: #efa689;
  --muted: #c8c3b6;
  --rule: #494741;
  --shade: #272622;
}

.entry-home main {
  height:100%;
  overflow:auto;
  overscroll-behavior:none;
  scrollbar-width:none;
  overflow-anchor:none;
}
.entry-home main::-webkit-scrollbar {display:none}
.entry-home main::after {content:'';display:block;height:var(--story-range)}
.resources {
  position:absolute;
  inset:0;
  z-index:4;
  overflow:auto;
  overscroll-behavior-x:contain;
  scrollbar-width:none;
  color:#f7f5ef;
  --ink:#f7f5ef;
  --sheet:#262625;
  --rule:#ffffff30;
  --accent:#ffb9a0;
  opacity:0;
  visibility:hidden;
  transition:opacity .22s,visibility 0s .22s;
}
.resources::-webkit-scrollbar,.browse :deep(.filters)::-webkit-scrollbar {display:none}
.resources.shown {opacity:1;visibility:visible;transition:opacity .46s .2s}
.directory {
  position:relative;
  width:min(88%,1480px);
  margin:auto;
  min-height:100%;
  display:grid;
  grid-template-columns:1fr 1fr;
  grid-template-rows:1fr auto;
  align-items:center;
  padding-block:clamp(76px,11svh,130px) max(4svh,env(safe-area-inset-bottom));
  gap:4svh 6%;
}
.directory > h2 {
  text-align:center;
  overflow-wrap:anywhere;
  font:600 min(7.2vw,120px)/1 Arial,sans-serif;
  letter-spacing:-.085em;
}
.link-grid {
  display:grid;
  grid-template-columns:repeat(2,minmax(0,1fr));
  gap:clamp(26px,8svh,96px) 6%;
}
.link-group {display:flex;flex-direction:column;align-items:flex-start;gap:.6em;font-size:clamp(15px,1.36vw,24px);overflow-wrap:anywhere}
.link-group strong {font-size:.75em;font-weight:500;color:#afaea8;letter-spacing:.05em;margin-bottom:.6em}
.link-group strong::before {content:'';display:inline-block;width:6px;height:6px;margin:0 .7em .16em 0;border-radius:50%;background:#ed9471}
.link-group a {transition:color .25s,translate .25s}
.link-group a:hover {color:var(--accent);translate:4px}
.link-group a[href^="mailto"] {font-size:.9em;letter-spacing:-.03em}
.credits {grid-column:1/-1;display:flex;align-items:center;justify-content:space-between;border-top:1px solid var(--rule);padding-top:2.5svh;font-size:14px;color:#cccac6}
.preferences {display:flex;align-items:center;gap:10px}
.preferences :deep(button) {color:inherit;padding:9px}
.preferences :deep(button:hover) {background:#ffffff17}
.preferences :deep(.absolute) {background:var(--sheet);border-color:var(--rule)}
.credits>button:hover {color:white}
.browse {position:absolute;top:calc(50% + min(19svh,12vw));width:47%;text-align:center}
.browse summary {cursor:pointer;display:inline-flex;align-items:center;gap:1em;color:var(--ink);padding:10px 17px;border:1px solid var(--rule);border-radius:99px;font-size:14px;list-style:none}
.browse summary::-webkit-details-marker {display:none}
.browse summary:hover {background:#ffffff16}
.browse summary span {font:20px/1 Arial}
.browse[open] {position:static;min-width:0;grid-column:1/-1;grid-row:1;width:100%;text-align:left}
.browse[open] summary span {transform:rotate(45deg)}
.directory:has(.browse[open]) > :is(h2,.link-grid) {display:none}
.resources:has(.browse[open]) {background:#141413}
.browse :deep(.filters) {scrollbar-width:none}
.browse :deep(.catalog h2) {font-size:clamp(24px,3vw,50px);letter-spacing:-.04em}
@media (max-width:850px) {
  .directory {grid-template-columns:minmax(0,1fr);grid-template-rows:auto auto 1fr auto;gap:3svh;padding-top:11svh;width:87%}
  .directory > h2 {font-size:min(14vw,9svh);line-height:1.12;align-self:center;margin-block:5svh 1svh}
  .browse {position:static;grid-row:2;width:auto}
  .link-grid {grid-row:3;gap:4svh 5%;grid-template-columns:45% 50%}
  .link-group {font-size:clamp(14px,3.6vw,19px);gap:.55em}
  .link-group strong {margin-bottom:.2em;font-size:.82em}
  .credits {font-size:12px;padding:1.6svh 0}
  .preferences {gap:0}
  .preferences :deep(button) {padding:7px}
  .directory:has(.browse[open]) {grid-template-rows:1fr auto}
}
@media(prefers-reduced-motion:reduce){.resources,.resources.shown,.link-group a{transition:none}}
.dock-primary,.primary {background:var(--ink);color:var(--paper);padding:12px 20px;border-radius:99px}
.entry-home:has(.curtain) :deep(.entry-header.floating) {opacity:0;pointer-events:none}
.dock-link {
  display: inline-flex;
  justify-content: center;
  align-items: center;
  height: 42px;
  padding: 0 clamp(10px, 1.4vw, 20px);
  border-radius: 999px;
  transition: background-color .2s, color .2s;
}
.dock-link:not(.dock-primary):hover {
  background: color-mix(in srgb, var(--paper) 55%, transparent);
}
.dock-primary { box-shadow: inset 0 1px 1px #ffffff70, 0 2px 6px #50200c1c; }
.dock-logout { background: color-mix(in srgb, var(--paper) 42%, transparent); }
.dock-link :deep(svg) { display: none; }
.entry-home .dock-primary:hover, .entry-home .primary:hover {
  background: #a04428;
  color: #fff;
}

@media (max-width:620px) {
  .dock-link { width: 40px; height: 40px; padding: 0; }
  .dock-logout { width: auto; padding-inline: 12px; }
  .dock-link :deep(svg) { display: block; }
  .dock-link span { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
}

</style>
