import axios, { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { apiClient } from '../client'
import { refreshToken, setAuthToken } from '../auth'
import { storedLoginGeneration } from '../sessionSignal'
import { getSettings } from '../admin/settings'
import { channelDetectionAPI } from '../channelDetection'
import { useAuthStore } from '@/stores/auth'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'

const adapter = apiClient.defaults.adapter
beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
})
afterEach(() => {
  apiClient.defaults.adapter = adapter
  localStorage.clear()
  vi.restoreAllMocks()
})

function login(id: number, token: string, storageOnly = false) {
  const auth = useAuthStore()
  const user = { id, role: 'admin' } as NonNullable<typeof auth.user>
  localStorage.setItem('auth_user', JSON.stringify(user))
  localStorage.setItem('auth_token', token)
  localStorage.setItem('refresh_token', 'fixture')
  localStorage.setItem('token_expires_at', String(Date.now() + 60000))
  if (!storageOnly) {
    auth.user = user
    auth.token = token
  }
}

it('requests administrator card IDs only for an administrator session and sends no role override', async () => {
  const sent: InternalAxiosRequestConfig[] = []
  apiClient.defaults.adapter = async config => {
    sent.push(config)
    return { data: [], status: 200, statusText: '', headers: {}, config }
  }
  await channelDetectionAPI.results()
  login(1, 'admin')
  await channelDetectionAPI.results()
  await channelDetectionAPI.triggerPublic(7)
  await channelDetectionAPI.confirm(7, 'sample', 'scope')
  expect(sent.map(request => request.url)).toEqual([
    '/channel-detection', '/channel-detection/admin-cards',
    '/channel-detection/groups/7/trigger', '/admin/channel-detection/groups/7/samples/sample/confirm',
  ])
  expect(sent[2].data).toBeUndefined()
  expect(JSON.parse(sent[3].data)).toEqual({ scope_version: 'scope' })
})

function delayed401() {
  const sent: InternalAxiosRequestConfig[] = []
  let release!: () => void
  const gate = new Promise<void>(resolve => { release = resolve })
  apiClient.defaults.adapter = async config => {
    sent.push(config)
    const response = { data: {}, status: 200, statusText: '', headers: {}, config }
    if (config.headers.Authorization === 'Bearer first') {
      await gate
      throw new AxiosError('Unauthorized', 'ERR_BAD_REQUEST', config, undefined, { ...response, status: 401 })
    }
    return response
  }
  return { sent, release }
}

it.each(['switch', 'storage', 'rotate', 'marked rotation'])('binds detection POST retries to the issuing account (%s)', async mode => {
  login(1, 'first')
  const rotating = mode === 'rotate' || mode === 'marked rotation'
  if (mode === 'marked rotation') setAuthToken('first')
  const generation = storedLoginGeneration()
  const { sent, release } = delayed401()
  const pending = Promise.allSettled([channelDetectionAPI.trigger(3, new AbortController().signal)])
  await vi.waitFor(() => expect(sent).toHaveLength(1))
  if (rotating) {
    vi.spyOn(axios, 'post').mockResolvedValueOnce({ data: { code: 0, data: {
      access_token: 'second', refresh_token: 'rotated', expires_in: 3600, token_type: 'Bearer',
    } } })
    await refreshToken()
  } else {
    login(2, 'second', mode === 'storage')
  }
  release()
  const results = await pending
  if (rotating) {
    expect(storedLoginGeneration()).toBe(generation)
    expect(results.every(result => result.status === 'fulfilled')).toBe(true)
    expect(sent).toHaveLength(2)
    expect(sent[1].headers.Authorization).toBe('Bearer second')
  } else {
    expect(results.every(result => result.status === 'rejected' && axios.isCancel(result.reason))).toBe(true)
    expect(sent).toHaveLength(1)
  }
})

it('cancels menu, batch access and detection GETs on account change', async () => {
  login(1, 'first')
  const { sent, release } = delayed401()
  const pending = Promise.allSettled([
    useAdminSettingsStore().fetch(), useBatchImageAccess().refreshBatchImageAccess(true),
    channelDetectionAPI.adminResults(new AbortController().signal),
  ])
  await vi.waitFor(() => expect(sent).toHaveLength(4))
  login(2, 'second')
  expect(sent.every(config => config.signal?.aborted)).toBe(true)
  release()
  await pending
  expect(sent).toHaveLength(4)
  expect(useAdminSettingsStore().ready).toBe(false)
})

it.each(['legacy', 'marked'])('rejects late menu and detection requests after another tab logs back into the same account (%s)', async mode => {
  login(1, 'first')
  if (mode === 'marked') setAuthToken('first')
  const source = useAuthStore()
  const originalGeneration = storedLoginGeneration()
  const { sent, release } = delayed401()
  const delayedAdapter = apiClient.defaults.adapter as import('axios').AxiosAdapter
  apiClient.defaults.adapter = config => {
    if (!config.url?.startsWith('/auth/')) return delayedAdapter(config)
    const data = config.url === '/auth/login'
      ? { access_token: 'second', user: { id: 1, role: 'admin' }, refresh_token: 'next', expires_in: 3600 }
      : {}
    return Promise.resolve({ data, status: 200, statusText: '', headers: {}, config })
  }
  const pending = Promise.allSettled([
    getSettings(source.sessionSignal()),
    channelDetectionAPI.trigger(3),
  ])
  await vi.waitFor(() => expect(sent).toHaveLength(2))
  // Separate Pinia state, same browser storage and real login/logout API.
  const peer = useAuthStore(createPinia())
  await peer.logout()
  const logoutGeneration = storedLoginGeneration()
  expect(logoutGeneration).not.toBe(originalGeneration)
  await peer.login({ email: 'fixture@example.com', password: 'fixture' })
  expect(storedLoginGeneration()).not.toBe(logoutGeneration)
  expect(source.token).toBe('first')
  release()
  const outcomes = await pending
  expect(outcomes.every(result => result.status === 'rejected' && axios.isCancel(result.reason))).toBe(true)
  expect(sent).toHaveLength(2)
  await getSettings(source.sessionSignal())
  expect(sent[2].headers.Authorization).toBe('Bearer second')
  await peer.logout()
})
