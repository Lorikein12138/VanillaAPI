import { defineStore } from 'pinia'
import { ref, watch } from 'vue'
import { useAuthStore } from './auth'
import { adminAPI } from '@/api'
import type { CustomMenuItem } from '@/types'

export const useAdminSettingsStore = defineStore('adminSettings', () => {
  const loaded = ref(false)
  const loading = ref(false)

  const auth = useAuthStore()
  const generation = ref(0)
  const ready = ref(false)
  const opsMonitoringEnabled = ref(false)
  const opsRealtimeMonitoringEnabled = ref(false)
  const opsQueryModeDefault = ref('auto')
  const paymentEnabled = ref(false)
  const gatewayAdaptiveSchedulingEnabled = ref<boolean | null>(null)
  const channelDetectionEnabled = ref(false)
  const customMenuItems = ref<CustomMenuItem[]>([])

  let inFlight: Promise<void> | null = null
  let adaptiveRevision = 0
  let channelDetectionRevision = 0

  watch(() => auth.sessionIdentity, () => {
    adaptiveRevision++
    channelDetectionRevision++
    inFlight = null
    ready.value = loaded.value = loading.value = false
    gatewayAdaptiveSchedulingEnabled.value = null
    channelDetectionEnabled.value = paymentEnabled.value = false
    opsMonitoringEnabled.value = opsRealtimeMonitoringEnabled.value = false
    opsQueryModeDefault.value = 'auto'
    customMenuItems.value = []
    generation.value++
  }, { flush: 'sync' })

  function fetch(force = false): Promise<void> {
    if (inFlight) return inFlight
    if (ready.value && loaded.value && gatewayAdaptiveSchedulingEnabled.value !== null && !force) return Promise.resolve()

    loading.value = true
    const revision = adaptiveRevision
    const owner = generation.value
    inFlight = load(revision, owner).finally(() => {
      if (owner !== generation.value) return
      ready.value = true
      loading.value = false
      inFlight = null
    })
    return inFlight
  }

  async function load(revision: number, owner: number): Promise<void> {
    const detectionRevision = channelDetectionRevision
    try {
      const [settingsResult, paymentResult] = await Promise.allSettled([
        adminAPI.settings.getSettings(auth.sessionSignal()).then((settings) => {
          if (revision === adaptiveRevision) {
            gatewayAdaptiveSchedulingEnabled.value = settings.gateway_adaptive_scheduling_enabled === true
          }
          if (detectionRevision === channelDetectionRevision) {
            channelDetectionEnabled.value = settings.channel_detection_enabled === true
          }
          return settings
        }),
        adminAPI.payment.getConfig(auth.sessionSignal())
      ])
      if (owner !== generation.value) return
      if (settingsResult.status === 'rejected') throw settingsResult.reason
      const settings = settingsResult.value
      const paymentConfigResp = paymentResult.status === 'fulfilled' ? paymentResult.value : null
      opsMonitoringEnabled.value = settings.ops_monitoring_enabled === true

      opsRealtimeMonitoringEnabled.value = settings.ops_realtime_monitoring_enabled ?? true

      opsQueryModeDefault.value = settings.ops_query_mode_default || 'auto'

      customMenuItems.value = Array.isArray(settings.custom_menu_items) ? settings.custom_menu_items : []

      paymentEnabled.value = paymentConfigResp?.data?.enabled ?? false

      loaded.value = paymentResult.status === 'fulfilled'
    } catch (err) {
      // Only values confirmed for this identity may survive a failed refresh.
      console.error('[adminSettings] Failed to fetch settings:', err)
    }
  }

  function setGatewayAdaptiveSchedulingEnabled(value: boolean) {
    adaptiveRevision++
    gatewayAdaptiveSchedulingEnabled.value = value
  }

  function setChannelDetectionEnabled(value: boolean) {
    channelDetectionRevision++
    channelDetectionEnabled.value = value
  }

  async function refreshGatewayAdaptiveScheduling(): Promise<void> {
    // Use the same settings snapshot as the sidebar during its initial load.
    if (inFlight && !ready.value) return inFlight

    const revision = ++adaptiveRevision
    try {
      const settings = await adminAPI.settings.getSettings(auth.sessionSignal())
      if (revision === adaptiveRevision) {
        setGatewayAdaptiveSchedulingEnabled(settings.gateway_adaptive_scheduling_enabled === true)
      }
    } catch (err) {
      console.error('[adminSettings] Failed to confirm adaptive scheduling:', err)
    }
  }

  function setOpsMonitoringEnabledLocal(value: boolean) {
    opsMonitoringEnabled.value = value
    loaded.value = true
  }

  function setOpsRealtimeMonitoringEnabledLocal(value: boolean) {
    opsRealtimeMonitoringEnabled.value = value
    loaded.value = true
  }

  function setPaymentEnabledLocal(value: boolean) {
    paymentEnabled.value = value
    loaded.value = true
  }

  function setOpsQueryModeDefaultLocal(value: string) {
    opsQueryModeDefault.value = value || 'auto'
    loaded.value = true
  }

  // Keep UI consistent if we learn that ops is disabled via feature-gated 404s.
  // (event is dispatched from the axios interceptor)
  let eventHandlerCleanup: (() => void) | null = null

  function initializeEventListeners() {
    if (eventHandlerCleanup) return

    try {
      const handler = () => {
        setOpsMonitoringEnabledLocal(false)
      }
      window.addEventListener('ops-monitoring-disabled', handler)
      eventHandlerCleanup = () => {
        window.removeEventListener('ops-monitoring-disabled', handler)
      }
    } catch {
      // ignore window access failures (SSR)
    }
  }

  if (typeof window !== 'undefined') {
    initializeEventListeners()
  }

  return {
    loaded, ready, generation,
    loading,
    opsMonitoringEnabled,
    opsRealtimeMonitoringEnabled,
    opsQueryModeDefault,
    paymentEnabled,
    gatewayAdaptiveSchedulingEnabled,
    channelDetectionEnabled,
    setChannelDetectionEnabled,
    customMenuItems,
    fetch,
    setOpsMonitoringEnabledLocal,
    setOpsRealtimeMonitoringEnabledLocal,
    setPaymentEnabledLocal,
    setGatewayAdaptiveSchedulingEnabled,
    refreshGatewayAdaptiveScheduling,
    setOpsQueryModeDefaultLocal
  }
})
