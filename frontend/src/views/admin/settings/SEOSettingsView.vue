<template>
  <div class="space-y-6">
      <div v-if="loading" class="card p-6 text-gray-500" role="status">{{ t('common.loading') }}</div>
      <div v-else-if="!loaded" class="card space-y-4 p-6">
        <p role="alert" class="text-red-600 dark:text-red-400">{{ error }}</p>
        <button type="button" class="btn btn-secondary" @click="load">{{ t('admin.seo.retry') }}</button>
      </div>
      <form v-else id="seo-settings-form" class="grid grid-cols-[minmax(0,1fr)] gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,0.7fr)]" @submit.prevent="save">
        <div class="card min-w-0 space-y-5 p-5 sm:p-6">
          <div class="flex items-center justify-between gap-4">
            <div>
              <label id="seo-index-label" class="text-sm font-medium text-gray-900 dark:text-dark-100">{{ t('admin.seo.indexEnabled') }}</label>
              <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.seo.indexHint') }}</p>
            </div>
            <Toggle v-model="form.index_enabled" aria-labelledby="seo-index-label" :disabled="saving" />
          </div>
          <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.seo.inheritHint') }}</p>
          <div v-for="field in fields" :key="field.key" class="space-y-1.5">
            <label :for="field.key" class="block text-sm font-medium text-gray-900 dark:text-dark-100">{{ t(`admin.seo.${field.key}`) }}</label>
            <textarea v-if="field.key === 'home_description'" :id="field.key" v-model="form[field.key]" class="input w-full" rows="4" :disabled="saving" :placeholder="effective?.[field.key] || ''" />
            <input v-else :id="field.key" v-model="form[field.key]" class="input w-full" :disabled="saving" :placeholder="effective?.[field.key] || ''" />
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t(`admin.seo.${field.key}Hint`) }}</p>
          </div>
          <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
          <button type="submit" class="btn btn-primary" :disabled="saving || refreshing || generalSaving">{{ saving ? t('common.loading') : t('common.save') }}</button>
        </div>
        <div class="card min-w-0 self-start space-y-4 p-5 sm:p-6">
          <h3 class="text-lg font-serif text-gray-950 dark:text-dark-50">{{ t('admin.seo.preview') }}</h3>
          <p class="text-sm text-gray-500 dark:text-gray-400">{{ t(preview?.backend_mode_enabled ? 'admin.seo.backendModePreviewHint' : 'admin.seo.previewHint') }}</p>
          <p v-if="refreshing || generalSaving" role="status" class="text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</p>
          <div v-else-if="!effective" class="space-y-3">
            <p role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('admin.seo.previewUnavailable') }}</p>
            <button type="button" class="btn btn-secondary btn-sm" data-testid="retry-preview" :disabled="saving" @click="refreshPreview">{{ t('admin.seo.retry') }}</button>
          </div>
          <div v-else class="space-y-2 break-words rounded-lg border border-gray-200 p-4 dark:border-dark-600">
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ effective.canonical_origin ? `${effective.canonical_origin}/home` : '—' }}</p>
            <p class="text-lg text-primary-600 dark:text-primary-400">{{ effective.home_title }}</p>
            <p class="text-sm text-gray-600 dark:text-gray-300">{{ effective.home_description }}</p>
            <p class="text-xs font-medium text-gray-600 dark:text-gray-300">{{ t(indexable ? 'admin.seo.indexed' : 'admin.seo.noindex') }}</p>
            <p v-if="effective.social_image_url" class="break-all text-xs text-gray-500 dark:text-gray-400">{{ effective.social_image_url }}</p>
          </div>
        </div>
      </form>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import { getSEOSettings, updateSEOSettings } from '@/api/admin/seo'
import { useAppStore } from '@/stores'
import type { PublicSettings, SEOSettings } from '@/types'

const props = withDefaults(defineProps<{ active?: boolean; generalSaving?: boolean }>(), { active: true, generalSaving: false })
const { t } = useI18n()
const appStore = useAppStore()
const form = reactive<SEOSettings>({ index_enabled: false, home_title: '', home_description: '', canonical_origin: '', social_image_url: '' })
const fields = [{ key: 'home_title' }, { key: 'home_description' }, { key: 'canonical_origin' }, { key: 'social_image_url' }] as const
const loading = ref(true)
const loaded = ref(false)
const saving = ref(false)
const error = ref('')
const preview = ref<PublicSettings | null>(null)
const refreshing = ref(false)
const effective = computed(() => props.generalSaving ? undefined : preview.value?.seo)
const indexable = computed(() => effective.value?.index_enabled && effective.value.canonical_origin && !preview.value?.backend_mode_enabled)

function errorMessage(err: unknown) {
  return err instanceof Error ? err.message : (err as {message?: string})?.message || t('admin.seo.requestError')
}

let previewGeneration = 0
let previewRequest: Promise<PublicSettings | null> | null = null

async function refreshPreview() {
  const generation = ++previewGeneration
  preview.value = null
  if (props.generalSaving) {
    refreshing.value = false
    return
  }
  refreshing.value = true
  try {
    // Wait for an earlier request to settle, so a new forced fetch cannot
    // coalesce with one that began before the general settings were saved.
    if (previewRequest) await previewRequest.catch(() => null)
    if (generation !== previewGeneration) return
    const request = appStore.fetchPublicSettings(true)
    previewRequest = request
    try {
      const data = await request
      if (generation === previewGeneration) preview.value = data
    } finally {
      if (previewRequest === request) previewRequest = null
    }
  } catch {
    // The old preview is already hidden; the retry button remains available.
  } finally {
    if (generation === previewGeneration) refreshing.value = false
  }
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    Object.assign(form, await getSEOSettings())
    loaded.value = true
    void refreshPreview()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function validURL(raw: string, origin: boolean): boolean {
  const value = raw.trim()
  if (!value) return true
  try {
    const decoded = decodeURIComponent(value)
    if (/[\\\p{Cc}]/u.test(raw) || /[\\\p{Cc}]/u.test(decoded) || value.includes('#')) return false
    if (!origin && value.startsWith('/') && !decoded.startsWith('//')) return true
    if (!/^https?:\/\//.test(value)) return false
    const parsed = new URL(value)
    return !parsed.username && !parsed.password && (!origin || (parsed.pathname === '/' && !value.includes('?')))
  } catch {
    return false
  }
}

async function save() {
  error.value = ''
  if ([...form.home_title.trim()].length > 200 || [...form.home_description.trim()].length > 1000) {
    error.value = t('admin.seo.lengthError')
    return
  }
  if (!validURL(form.canonical_origin, true) || !validURL(form.social_image_url, false)) {
    error.value = t('admin.seo.urlError')
    return
  }
  saving.value = true
  try {
    Object.assign(form, await updateSEOSettings({ ...form }))
    await refreshPreview()
    appStore.showSuccess(t('admin.seo.saved'))
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

onMounted(load)
watch([() => props.active, () => props.generalSaving], ([active, generalSaving]) => {
  if (loaded.value && (active || generalSaving)) void refreshPreview()
})
</script>
