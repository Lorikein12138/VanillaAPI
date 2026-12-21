import { afterEach, describe, expect, it, vi } from 'vitest'
import type { InternalAxiosRequestConfig } from 'axios'
import { apiClient } from './client'
import { createTicketApi } from './tickets'

const originalAdapter = apiClient.defaults.adapter
afterEach(() => { apiClient.defaults.adapter = originalAdapter })

describe('ticket attachments', () => {
  it('preserves FormData for create and reply with attachments', async () => {
    const adapter = vi.fn(async (config: InternalAxiosRequestConfig) => ({
      data: { code: 0, data: {} }, status: 200, statusText: 'OK', headers: {}, config
    }))
    apiClient.defaults.adapter = adapter
    const file = new File(['sample'], 'request.log', {type:'text/plain'})
    const api = createTicketApi(false)
    await api.create({category_id: 1, subject: 'Test', body: 'Body', files: [file]})
    await api.reply(1, {body: 'Reply', visibility: 'public', version: 1, files:[file]})
    for (const [config] of adapter.mock.calls) {
      expect(config.data).toBeInstanceOf(FormData)
      expect(config.data.get('files')).toBeInstanceOf(File)
      expect(typeof config.data.get('payload')).toBe('string')
    }
  })
})
