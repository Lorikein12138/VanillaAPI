<template>
  <div class="wb-stack">
    <div class="wb-card wb-stack">
      <div class="wb-between">
        <h3>{{ t('workbench.connections') }}</h3>
        <RouterLink class="wb-btn wb-choice" to="/keys"><Icon name="key" size="sm" />{{ t('nav.apiKeys') }}</RouterLink>
      </div>
      <p>{{ t('workbench.externalHint') }}</p>
      <div class="wb-row">
        <input class="wb-input wb-grow" type="search" id="studio-app-search" v-model.trim="query"
          :placeholder="t('workbench.findApp')" :aria-label="t('workbench.findApp')" />
        <Select v-model="protocol" class="wb-protocol" :aria-label="t('workbench.protocol')"
          :options="[{ value: '', label: t('workbench.all') }, ...protocols.map(p => ({ value: p, label: p }))]" />
      </div>
    </div>
    <div class="wb-empty" v-if="!visible.length">{{ t('workbench.noTools') }}</div>
    <div class="wb-tool-list">
      <div v-for="app in visible" :key="app.name" class="wb-card wb-stack" :data-connection="app.name">
        <h3 class="wb-break">{{ app.name }}</h3>
        <span class="wb-pill">{{ app.protocol }}</span>
        <code class="wb-break">{{ app.base }}</code>
        <button class="wb-btn wb-choice" @click="copyToClipboard(app.base)"><Icon name="copy" size="sm" />{{ t('workbench.copyEndpoint') }}</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import { buildGatewayUrl } from '@/api/url'

const { t } = useI18n()
const store = useAppStore()
const { copyToClipboard } = useClipboard()
const query = ref('')
const protocol = ref('')
const protocols = ['Messages', 'Responses', 'Gemini', 'Chat Completions']
const base = computed(() => {
  const fallback = buildGatewayUrl('/').replace(/\/$/, '')
  try {
    const url = new URL(store.apiBaseUrl || fallback)
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password) return fallback
    return url.origin + url.pathname.replace(/\/+$/, '').replace(/\/v1$/, '')
  } catch {
    return fallback
  }
})
const visible = computed(() => {
  const root = base.value
  const applications = [
    { name: 'Claude Code', protocol: 'Messages', base: root },
    { name: 'Codex', protocol: 'Responses', base: root + '/v1' },
    { name: 'Gemini CLI', protocol: 'Gemini', base: root },
    ...['Cherry Studio', 'Chatbox', 'Open WebUI', 'LibreChat', 'Dify', 'n8n', 'Flowise', 'Langflow',
      'ChatLuna', 'LobeChat', 'AnythingLLM', 'Cline', 'Roo Code']
      .map(name => ({ name, protocol: 'Chat Completions', base: root + '/v1' }))
  ]
  return applications.filter(app => (!protocol.value || protocol.value === app.protocol) &&
    (app.name + ' ' + app.protocol).toLowerCase().includes(query.value.toLowerCase()))
})
</script>
