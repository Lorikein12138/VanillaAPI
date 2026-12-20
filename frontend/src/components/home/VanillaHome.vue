<template>
  <div class="entry-home bg-[#faf9f5] text-[#141413] dark:bg-[#1f1e1b] dark:text-[#faf9f5]">
    <EntryHeader :name="siteName" floating :travel="travel" :class="{ 'dock-expanded': docUrl && isAuthenticated && showModelPlazaEntry }">
      <template #left>
        <a v-if="docUrl" :href="docUrl" class="dock-link" :title="t('home.docs')">
          <Icon name="book" size="md" aria-hidden="true" />
          <span>{{ t('home.docs') }}</span>
        </a>
        <router-link v-if="isAuthenticated" :to="dashboardPath" class="dock-link" :title="t('home.dashboard')">
          <Icon name="chartBar" size="md" aria-hidden="true" />
          <span>{{ t('home.dashboard') }}</span>
        </router-link>
        <router-link v-if="showModelPlazaEntry" to="/model-plaza" class="dock-link" :title="t('nav.modelPlaza')">
          <Icon name="grid" size="md" aria-hidden="true" />
          <span>{{ t('nav.modelPlaza') }}</span>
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
                  <button type="button" :aria-label="t(isDark ? 'home.switchToLight' : 'home.switchToDark')" @click="emit('toggleTheme')">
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
import { computed, ref, watch } from 'vue'
import { sanitizeUrl } from '@/utils/url'
import { useI18n } from 'vue-i18n'
import { useAuthStore, useAppStore } from '@/stores'
import { useChannelDetectionStore } from '@/stores/channelDetection'
import { useStoryNavigation } from '@/components/home/useStoryNavigation'
import GlassStory from '@/components/home/GlassStory.vue'
import ModelShelf from '@/components/home/ModelShelf.vue'
import EntryHeader from '@/components/layout/EntryHeader.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{
  siteName: string
  docUrl: string
  isAuthenticated: boolean
  dashboardPath: string
  showModelPlazaEntry: boolean
  isDark: boolean
}>()
const emit = defineEmits<{ toggleTheme: [] }>()
const { t } = useI18n()
const authStore = useAuthStore()
const appStore = useAppStore()
const detectionStore = useChannelDetectionStore()
const currentYear = new Date().getFullYear()
const { viewport, resources, position, travel, atEnd, restart } = useStoryNavigation()
const catalog = ref<HTMLDetailsElement>()
watch(atEnd, active => {
  if (!active && catalog.value) catalog.value.open = false
})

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

const modelNames = ref<string[]>([])
const hasGuides = computed(() => props.docUrl.replace(/\/$/, '') === 'https://blog.lorikein.com/docs/vanilla-api')
const guide = (path:string) => hasGuides.value ? props.docUrl.replace(/\/$/, '') + '/' + path : props.docUrl
const canRegister = computed(() => !props.isAuthenticated && appStore.cachedPublicSettings?.registration_enabled === true && !appStore.cachedPublicSettings.backend_mode_enabled)

const supportLink = computed(() => {
  const label = appStore.cachedPublicSettings?.contact_info?.trim() || (hasGuides.value ? 'support@lorikein.com' : '')
  const url = /^[\w.+-]+@[\w.-]+\.[a-z]{2,}$/i.test(label) ? 'mailto:' + label : sanitizeUrl(label)
  return { label, url }
})

const directoryGroups = computed(() => {
  const column = (title: string, links: { label: string; url: string; internal?: boolean }[]) => ({
    title,
    links: links.filter(link => link.url).sort((a, b) => a.label.length - b.label.length),
  })
  return [
    column(t('home.entry.product'), [
      { label: t('nav.modelPlaza'), url: props.showModelPlazaEntry ? '/model-plaza' : '', internal: true },
      { label: t('channelDetection.publicTitle'), url: detectionStore.publicEnabled ? '/group-detection' : '', internal: true },
      { label: t('home.entry.lookup'), url: '/key-usage', internal: true },
    ]),
    column(t('home.entry.developer'), [
      { label: t('home.docs'), url: props.docUrl },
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
      supportLink.value,
    ]),
  ].filter(group => group.links.length)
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

@media (max-width:850px) {
  .dock-expanded nav .dock-link { width: 40px; height: 40px; padding: 0; }
  .dock-expanded nav .dock-link :deep(svg) { display: block; }
  .dock-expanded nav .dock-link span { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
}

@media (max-width:620px) {
  .dock-link { width: 40px; height: 40px; padding: 0; }
  .dock-logout { width: auto; padding-inline: 12px; }
  .dock-link :deep(svg) { display: block; }
  .dock-link span { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
}

@media (max-width:420px) {
  .dock-expanded nav .dock-link { width: 32px; }
  .dock-expanded :deep(.brand) { width: min(34vw, calc(96vw - 224px)); }
}

</style>
