import { createPinia, setActivePinia } from 'pinia'
import { expect, it, vi } from 'vitest'
import { useChannelDetectionStore } from '../channelDetection'

const status = vi.hoisted(() => vi.fn())
vi.mock('@/api/channelDetection', () => ({ channelDetectionAPI: { publicEnabled: status } }))

it('finishes closed on failure and ignores an earlier response after a save', async () => {
  setActivePinia(createPinia())
  const store = useChannelDetectionStore()
  status.mockRejectedValueOnce(new Error('Offline'))
  await store.refresh()
  expect(store.ready).toBe(true)
  expect(store.publicEnabled).toBe(false)
  let finish!: (enabled: boolean) => void
  status.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  const retry = store.refresh()
  expect(store.ready).toBe(false)
  store.setPublicEnabled(false)
  finish(true)
  await retry
  expect(store.ready).toBe(true)
  expect(store.publicEnabled).toBe(false)
})
