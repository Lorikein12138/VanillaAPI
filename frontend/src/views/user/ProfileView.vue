<template>
  <AppLayout>
    <div
      data-testid="profile-shell"
      class="mx-auto max-w-[950px] space-y-6"
    >
      <ProfileInfoCard
        :user="user"
        :linuxdo-enabled="linuxdoOAuthEnabled"
        :dingtalk-enabled="dingtalkOAuthEnabled"
        :oidc-enabled="oidcOAuthEnabled"
        :oidc-provider-name="oidcOAuthProviderName"
        :wechat-enabled="wechatOAuthEnabled"
        :wechat-open-enabled="wechatOAuthOpenEnabled"
        :wechat-mp-enabled="wechatOAuthMPEnabled"
      />

      <div
        v-if="contactInfo"
        class="card p-6"
      >
        <div class="flex items-center gap-4">
          <div class="rounded-lg bg-gray-500/10 p-3 text-primary-600 dark:bg-white/5 dark:text-primary-400">
            <Icon name="chat" size="lg" />
          </div>
          <div>
            <h3 class="font-serif text-lg font-normal text-gray-950 dark:text-dark-50">
              {{ t('common.contactSupport') }}
            </h3>
            <p class="text-sm text-gray-600 dark:text-dark-300">{{ contactInfo }}</p>
          </div>
        </div>
      </div>

      <RouterLink
        v-if="user && showCreations"
        to="/profile/creations"
        class="card flex items-center gap-4 p-5 transition-colors hover:border-primary-300 dark:hover:border-primary-700"
      >
        <span class="rounded-xl bg-primary-100 p-3 text-primary-700 dark:bg-primary-950 dark:text-primary-300">
          <Icon name="sparkles" size="lg" />
        </span>
        <span class="flex-1">
          <span class="block font-serif text-lg text-gray-950 dark:text-dark-50">{{ t('workbench.history') }}</span>
          <span class="text-sm text-gray-600 dark:text-dark-300">{{ t('workbench.manage') }}</span>
        </span>
        <Icon name="chevronRight" class="text-gray-400" />
      </RouterLink>
      <ProfilePasswordForm />

      <ProfileBalanceNotifyCard
        v-if="user && balanceLowNotifyEnabled"
        :enabled="user.balance_notify_enabled ?? true"
        :threshold="user.balance_notify_threshold"
        :extra-emails="user.balance_notify_extra_emails ?? []"
        :system-default-threshold="systemDefaultThreshold"
        :user-email="user.email"
      />

      <ProfileTotpCard />
      <ProfilePasskeyCard :enabled="passkeyEnabled" />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Icon } from '@/components/icons'
import AppLayout from '@/components/layout/AppLayout.vue'
import ProfileBalanceNotifyCard from '@/components/user/profile/ProfileBalanceNotifyCard.vue'
import ProfileInfoCard from '@/components/user/profile/ProfileInfoCard.vue'
import ProfilePasswordForm from '@/components/user/profile/ProfilePasswordForm.vue'
import ProfileTotpCard from '@/components/user/profile/ProfileTotpCard.vue'
import ProfilePasskeyCard from '@/components/user/profile/ProfilePasskeyCard.vue'
import { isWeChatWebOAuthEnabled } from '@/api/auth'
import { workbenchAPI } from '@/api/workbench'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'

const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const user = computed(() => authStore.user)
const showCreations = ref(false)
const workbenchEnabled = ref<boolean>()
watch([() => authStore.sessionIdentity, workbenchEnabled], async (_, __, onCleanup) => {
  showCreations.value = false
  if (!user.value || workbenchEnabled.value === undefined) return
  if (workbenchEnabled.value) {
    showCreations.value = true
    return
  }
  let current = true
  onCleanup(() => { current = false })
  try {
    const status = await workbenchAPI(authStore.sessionSignal()).status()
    if (current) showCreations.value = status.has_content
  } catch {
    // The optional history link must not interfere with account settings.
  }
})

const contactInfo = ref('')
const balanceLowNotifyEnabled = ref(false)
const systemDefaultThreshold = ref(0)
const linuxdoOAuthEnabled = ref(false)
const dingtalkOAuthEnabled = ref(false)
const wechatOAuthEnabled = ref(false)
const wechatOAuthOpenEnabled = ref<boolean | undefined>(undefined)
const wechatOAuthMPEnabled = ref<boolean | undefined>(undefined)
const oidcOAuthEnabled = ref(false)
const oidcOAuthProviderName = ref('OIDC')
const passkeyEnabled = ref(false)

onMounted(async () => {
  const profileRefresh = authStore.refreshUser().catch((error) => {
    console.error('Failed to refresh profile:', error)
  })

  const settingsLoad = appStore.fetchPublicSettings()
    .then((settings) => {
      if (!settings) {
        return
      }
      workbenchEnabled.value = settings.creation_workbench_enabled === true
      contactInfo.value = settings.contact_info || ''
      balanceLowNotifyEnabled.value = settings.balance_low_notify_enabled ?? false
      systemDefaultThreshold.value = settings.balance_low_notify_threshold ?? 0
      linuxdoOAuthEnabled.value = settings.linuxdo_oauth_enabled ?? false
      dingtalkOAuthEnabled.value = settings.dingtalk_oauth_enabled ?? false
      wechatOAuthEnabled.value = isWeChatWebOAuthEnabled(settings)
      wechatOAuthOpenEnabled.value = typeof settings.wechat_oauth_open_enabled === 'boolean'
        ? settings.wechat_oauth_open_enabled
        : undefined
      wechatOAuthMPEnabled.value = typeof settings.wechat_oauth_mp_enabled === 'boolean'
        ? settings.wechat_oauth_mp_enabled
        : undefined
      oidcOAuthEnabled.value = settings.oidc_oauth_enabled ?? false
      oidcOAuthProviderName.value = settings.oidc_oauth_provider_name || 'OIDC'
      passkeyEnabled.value = settings.passkey_enabled === true
    })
    .catch((error) => {
      console.error('Failed to load settings:', error)
    })

  await Promise.all([profileRefresh, settingsLoad])
})
</script>
