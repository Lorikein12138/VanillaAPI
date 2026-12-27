<template>
  <component :is="standalone ? 'div' : AppLayout">
    <div v-if="loginChanged" class="card mx-auto max-w-xl space-y-5 p-8 text-center" role="alert">
      <p>{{ t('workbench.changedLogin') }}</p>
      <button class="btn btn-primary" @click="reload">{{ t('workbench.refresh') }}</button>
    </div>
    <StudioWorkspace v-else-if="auth.isAuthenticated && (recordsOnly || enabled)"
      :key="auth.sessionIdentity + String(recordsOnly)" :records-only="recordsOnly" @disabled="disable" @prompt="unsent = $event" />
    <div v-else class="card mx-auto mt-10 max-w-xl space-y-5 p-8 text-center">
      <Icon name="lock" size="xl" class="mx-auto text-primary-600 dark:text-primary-400" />
      <h2 class="font-serif text-2xl text-gray-900 dark:text-gray-100">{{ t('workbench.error.disabled') }}</h2>
      <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('workbench.manage') }}</p>
      <label v-if="auth.isAuthenticated && unsent" class="block text-left text-sm">
        {{ t('workbench.copyUnsent') }}
        <textarea class="input mt-2" rows="5" readonly :value="unsent" />
      </label>
      <div class="flex flex-wrap justify-center gap-3">
        <RouterLink class="btn btn-primary" to="/profile/creations">{{ t('workbench.history') }}</RouterLink>
        <button class="btn btn-secondary" @click="refresh">{{ t('workbench.retry') }}</button>
      </div>
    </div>
  </component>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import StudioWorkspace from '@/components/workbench/StudioWorkspace.vue'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import { staleSessionSignal } from '@/api/sessionSignal'

const props = withDefaults(defineProps<{ recordsOnly?: boolean }>(), { recordsOnly: false })
const { t } = useI18n()
const app = useAppStore()
const auth = useAuthStore()
const unavailable = ref(false)
const loginChanged = ref(false)
const unsent = ref('')
let session = auth.sessionSignal()
function checkLogin() {
  if (staleSessionSignal(session)) {
    loginChanged.value = true
    unsent.value = ''
  }
}
const reload = () => window.location.reload()
watch(() => auth.sessionIdentity, () => {
  unsent.value = ''
  session = auth.sessionSignal()
  loginChanged.value = false
}, { flush: 'sync' })
const enabled = computed(() => !auth.isSimpleMode && !unavailable.value &&
  resolveFeatureFlag(app.cachedPublicSettings, FeatureFlags.workbench))
const standalone = computed(() => !props.recordsOnly && !loginChanged.value && auth.isAuthenticated && enabled.value)

function disable() {
  unavailable.value = true
  void app.fetchPublicSettings(true)
}
async function refresh() {
  checkLogin()
  if (loginChanged.value || props.recordsOnly || auth.isSimpleMode) return
  const result = await app.fetchPublicSettings(true)
  unavailable.value = !resolveFeatureFlag(result, FeatureFlags.workbench)
}
onMounted(() => {
  window.addEventListener('focus', refresh)
  window.addEventListener('storage', checkLogin)
})
onUnmounted(() => {
  window.removeEventListener('focus', refresh)
  window.removeEventListener('storage', checkLogin)
})
</script>
