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

  <div v-else class="entry-home min-h-screen bg-[#faf9f5] text-[#141413] dark:bg-[#1f1e1b] dark:text-[#faf9f5]">
    <EntryHeader :name="siteName" floating>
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
          <Icon name="login" size="md" aria-hidden="true" />
          <span>{{ t('home.login') }}</span>
        </router-link>
        <router-link v-if="canRegister" to="/register" class="dock-link dock-primary" :title="t('home.entry.register')">
          <Icon name="userPlus" size="md" aria-hidden="true" />
          <span>{{ t('home.entry.register') }}</span>
        </router-link>
      </template>
    </EntryHeader>
    <main>
      <section class="intro">
        <EntryScene>
          <h1><ClubSignature :logo="siteLogo || '/logo.svg'" /></h1>
        </EntryScene>
      </section>
      <ModelShelf v-if="showModelPlazaEntry" :key="String(isAuthenticated)" />
      <section v-for="(kind,index) in features" :key="kind" class="chapter" :class="{reverse:index%2}">
        <div>
          <h2>{{ t('home.entry.' + kind + 'Title') }}</h2>
          <p>{{ t('home.entry.' + kind + 'Body') }}</p>
          <router-link v-if="kind === 'routing' && showModelPlazaEntry" to="/model-plaza" class="more">{{ t('home.entry.prices') }} →</router-link>
          <router-link v-if="kind === 'failover' && detectionStore.publicEnabled" to="/group-detection" class="more">{{ t('home.entry.samples') }} →</router-link>
          <router-link v-if="kind === 'usage'" :to="isAuthenticated ? '/usage' : '/key-usage'" class="more">{{ t(isAuthenticated ? 'home.entry.records' : 'home.entry.lookup') }} →</router-link>
          <router-link v-if="kind === 'policy' && isAuthenticated" to="/keys" class="more">{{ t('home.entry.manage') }} →</router-link>
          <a v-else-if="kind === 'policy' && docUrl" :href="guide('quick-start/create-key')" class="more">{{ t('home.entry.howKey') }} →</a>
        </div>
        <GatewayDemo :logo="siteLogo || '/logo.svg'" :kind="kind" :name="siteName" />
      </section>
      <section v-if="hasGuides" class="clients">
        <h2>{{ t('home.entry.tools') }}</h2>
        <p>{{ t('home.entry.toolsBody') }}</p>
        <div class="covers">
          <a v-for="tool in clients" :key="tool.key" :href="guide(tool.path)" target="_blank" rel="noopener noreferrer">
            <div :class="tool.key">
              <PlatformIcon :platform="tool.platform" size="lg" />
              {{ tool.name }}
            </div>
            <span>{{ t('home.entry.'+tool.key) }} <b>↗</b></span>
          </a>
        </div>
      </section>
      <section class="closing">
        <div>
          <h2>{{ t('home.entry.start') }}</h2>
          <p>{{ t('home.entry.startBody') }}</p>
          <div class="actions">
            <router-link class="primary" :to="isAuthenticated ? '/keys' : canRegister ? '/register' : '/login'">
              {{ t(isAuthenticated ? 'home.entry.manage' : canRegister ? 'auth.createAccount' : 'home.login') }}
            </router-link>
            <a v-if="docUrl" :href="docUrl">{{ t('home.entry.guide') }} →</a>
          </div>
        </div>
        <ModelOrbit :logo="siteLogo || '/logo.svg'" />
      </section>
    </main>
    <footer>
      <div>
        <strong class="wordmark">{{ siteName }}</strong>
        <span>© {{ currentYear }} {{ siteName }}</span>
        <div class="tools">
          <LocaleSwitcher upward />
          <button type="button" :aria-label="t(isDark ? 'home.switchToLight' : 'home.switchToDark')" @click="toggleTheme">
            <Icon :name="isDark ? 'sun' : 'moon'" size="md" />
          </button>
        </div>
      </div>
      <div v-for="column in footerColumns" :key="column.title" class="footer-column">
        <strong>{{ column.title }}</strong>
        <template v-for="link in column.links" :key="link.url">
          <router-link v-if="link.internal" :to="link.url">{{ link.label }}</router-link>
          <a v-else :href="link.url">{{ link.label }}</a>
        </template>
      </div>
    </footer>
  </div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useChannelDetectionStore } from '@/stores/channelDetection'
import { useI18n } from 'vue-i18n'
import { useAuthStore, useAppStore } from '@/stores'
import ClubSignature from '@/components/home/ClubSignature.vue'
import EntryScene from '@/components/home/EntryScene.vue'
import ModelOrbit from '@/components/home/ModelOrbit.vue'
import GatewayDemo from '@/components/home/GatewayDemo.vue'
import ModelShelf from '@/components/home/ModelShelf.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import EntryHeader from '@/components/layout/EntryHeader.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { detectTheme } from '@/utils/embedded-url'
import { useThemeToggle } from '@/composables/useThemeToggle'

const { t } = useI18n()

const authStore = useAuthStore()
const appStore = useAppStore()

// Site settings - directly from appStore (already initialized from injected config)
const siteName = computed(() => appStore.cachedPublicSettings?.site_name || appStore.siteName || 'Sub2API')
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
const features = ['routing', 'failover', 'usage', 'policy'] as const
const clients = [
  {key:'claude', name:'Claude Code', platform:'anthropic', path:'manual/claude-code-manual'},
  {key:'codex', name:'Codex', platform:'openai', path:'manual/codex-manual'},
  {key:'opencode', name:'OpenCode', platform:'opencode_go', path:'manual/opencode-manual'}
] as const
const hasGuides = computed(() => docUrl.value.replace(/\/$/, '') === 'https://blog.lorikein.com/docs/vanilla-api')
const guide = (path:string) => hasGuides.value ? docUrl.value.replace(/\/$/, '') + '/' + path : docUrl.value
const canRegister = computed(() => !isAuthenticated.value && appStore.cachedPublicSettings?.registration_enabled === true && !appStore.cachedPublicSettings.backend_mode_enabled)

const footerColumns = computed(() => {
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
  container-type: inline-size;
  --clay: #d97757;
  --paper: #faf9f5;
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
  padding-inline: max(7%, calc(50% - 620px));
  margin: auto;
}

.chapter {
  display: grid;
  grid-template-columns: 1fr 1fr;
  align-items: center;
  gap: 7%;
  padding: clamp(48px, 6vw, 92px) 0;
}

.intro {
  margin-inline: min(-7cqw, calc(620px - 50cqw));
}

.intro .entry-scene {
  width: 100%;
  height: max(360px, 100svh);
  border-radius: 0;
}
.intro :deep(video), .intro :deep(.fallback) {
  filter: sepia(.34) saturate(.86);
}

.intro .entry-scene::before {
  content: '';
  position: absolute;
  inset: 0;
  z-index: 1;
  pointer-events: none;
  background: linear-gradient(160deg, #d9775733, #faf9f51a 55%, #ad64382e);
}

.intro h1 {
  z-index: 2;
  position: absolute;
  top: 52%;
  left: 50%;
  transform: translate(-50%, -50%);
  width: min(45%, 86svh, 860px);
  color: #28251e;
}

.entry-home main :deep(h2) {
  font-weight: 650;
  letter-spacing: -.045em;
  text-wrap: balance;
  line-height: 1.2;
}


.entry-home main :deep(h2) {
  font-size: clamp(30px, 3vw, 46px);
}

.entry-home em, .entry-home a:hover, .more {
  color: var(--accent);
  font-style: normal;
}

.entry-home main :deep(p) {
  font-size: clamp(16px, 1.32vw, 20px);
  line-height: 1.76;
  margin-top: 18px;
  color: var(--muted);
  text-wrap: pretty;
}

.actions, .tools {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 22px;
}

.actions {
  margin-top: 30px;
}

.dock-primary, .primary {
  background: var(--clay);
  color: #141413;
  font-weight: 600;
  padding: 14px 24px;
  border-radius: 10px;
}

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

.chapter {
  grid-template-columns: minmax(0, 42fr) minmax(0, 54fr);
}

.chapter.reverse {
  grid-template-columns: minmax(0, 54fr) minmax(0, 42fr);
}

.reverse figure {
  order: -1;
}

.chapter .more {
  display: inline-block;
  margin-top: 30px;
}

.clients {
  padding: 60px 0;
}

.covers {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 20px;
  margin-top: 32px;
}

.covers a, .closing {
  border: 1px solid var(--rule);
  border-radius: 15px;
  overflow: hidden;
  background: var(--sheet);
}

.covers a {
  transition: transform .25s;
}

.covers a:hover {
  transform: translateY(-5px);
}

.covers div {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  aspect-ratio: 2;
  font-size: clamp(20px, 2.1vw, 34px);
  letter-spacing: -.04em;
  font-weight: 600;
}

.covers :deep(svg) {
  width: 1.25em;
  height: 1.25em;
  transition: transform .4s;
}

.covers a:hover :deep(svg) {
  transform: rotate(-12deg) scale(1.18);
}

.claude {
  color: #231810;
  background: var(--clay);
  font-family: Georgia, serif;
}

.codex {
  background: #141413;
  color: #faf9f5;
}

.opencode {
  background: #c3c8ad;
  color: #292d21;
}

.covers span {
  display: flex;
  justify-content: space-between;
  gap: 6px;
  padding: 20px;
  font-size: 15px;
}

.closing {
  display: grid;
  grid-template-columns: 1.1fr 1fr;
  align-items: center;
  position: relative;
  margin: 20px 0 100px;
  padding: clamp(26px, 4vw, 62px);
}

.closing>div:first-child {
  position: relative;
  z-index: 1;
}

.entry-home footer {
  display: grid;
  grid-template-columns: 1.4fr 1fr 1fr minmax(178px, 1fr);
  gap: 38px;
  background: var(--shade);
  padding: 64px max(7%, calc((100% - 1240px)/2));
  font-size: 15px;
}

.entry-home footer>div {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 14px;
  color: var(--muted);
}

.footer-column { overflow-wrap: anywhere; }
.entry-home footer strong {
  color: var(--ink);
}

.wordmark {
  font: bold 24px Arial;
  letter-spacing: -.06em;
}

.tools button {
  padding: 10px;
}

@media (max-width:950px) {
  .covers {
    gap: 12px;
  }

  .covers span {
    padding: 14px;
  }

  .entry-home footer {
    grid-template-columns: repeat(2, 1fr);
  }

}

@media (max-width:760px) {
  .entry-home main {
    padding-inline: 6%;
  }

  .chapter, .chapter.reverse, .covers, .closing {
    grid-template-columns: minmax(0, 1fr);
    gap: 26px;
  }

  .intro { margin-inline: -6cqw; }
  .intro h1 { width: min(82%, 86svh); }

  .chapter, .clients {
    padding: 38px 0;
  }

  .reverse figure {
    order: 0;
  }

  .actions {
    gap: 16px;
    font-size: 15px;
  }

  .primary {
    padding: 13px 18px;
  }


  .covers div {
    font-size: 27px;
    aspect-ratio: 2.6;
  }

  .closing {
    margin: 10px 0 54px;
  }

  .entry-home footer {
    padding: 40px 6%;
    gap: 32px 12px;
    font-size: 14px;
  }

  .wordmark {
    font-size: 20px;
  }

  .tools {
    gap: 4px;
  }

}

@media (max-width:620px) {
  .dock-link { width: 40px; height: 40px; padding: 0; }
  .dock-logout { width: auto; padding-inline: 12px; }
  .dock-link :deep(svg) { display: block; }
  .dock-link span { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  .entry-home footer { grid-template-columns: minmax(0,1fr) minmax(0,1fr); }
  .entry-home footer > div:first-child, .entry-home footer > div:last-child { grid-column: 1 / -1; }
}

@media (prefers-reduced-motion:reduce) {
  .covers a, .covers :deep(svg) {
    transition: none;
  }

}
</style>
