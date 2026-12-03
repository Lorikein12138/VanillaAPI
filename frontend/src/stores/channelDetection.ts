import { defineStore } from 'pinia'
import { ref, watch } from 'vue'
import { useAuthStore } from './auth'
import { channelDetectionAPI } from '@/api/channelDetection'

export const useChannelDetectionStore = defineStore('channelDetection', () => {
  const publicEnabled = ref(false)
  const ready = ref(false)
  const failed = ref(false)
  let pending: Promise<void> | undefined
  let revision = 0
  const auth = useAuthStore()
  watch(() => auth.sessionIdentity, () => {
    if (pending || failed.value) void refresh(true)
  })

  function setPublicEnabled(enabled: boolean) {
    failed.value = false
    ready.value = true
    revision++
    publicEnabled.value = enabled === true
  }

  function refresh(force = false) {
    if (pending && !force) return pending
    if (failed.value) ready.value = false
    failed.value = false
    const requested = ++revision
    const request = channelDetectionAPI.publicEnabled()
      .then(enabled => {
        if (requested === revision) publicEnabled.value = enabled === true
      })
      .catch(() => {
        if (requested === revision) {
          failed.value = true
          publicEnabled.value = false
        }
      })
      .finally(() => {
        if (requested === revision) ready.value = true
        if (pending === request) pending = undefined
      })
    pending = request
    return request
  }

  return { failed, ready, publicEnabled, refresh, setPublicEnabled }
})
