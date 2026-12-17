import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import GroupDisplayPlatformField from '../GroupDisplayPlatformField.vue'
import ImageUpload from '@/components/common/ImageUpload.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)

const webp = 'data:image/webp;base64,UklGRhoAAABXRUJQVlA4TA0AAAAvH8AHEAcQERGIiP4HAA=='
const png = 'data:image/png;base64,iVBORw0KGgo='
const decode = vi.fn()

beforeEach(() => {
  decode.mockReset().mockResolvedValue(undefined)
  vi.stubGlobal('Image', class {
    naturalWidth = 32
    naturalHeight = 32
    decode = decode
  })
})
afterEach(() => vi.unstubAllGlobals())

function field(icons = {}) {
  return mount(GroupDisplayPlatformField, {
    props: { id: 'platform', modelValue: 'custom:QWEN', savedValues: ['custom:Relay'], icons },
    global: { stubs: { teleport: true } }
  })
}

async function upload(wrapper: ReturnType<typeof field>, data = webp, size?: number) {
  const input = wrapper.get('input[type=file]')
  const type = data.slice(5, data.indexOf(';'))
  const bytes = Uint8Array.from(atob(data.split(',')[1]), c => c.charCodeAt(0))
  const payload = size ? new Uint8Array(size) : bytes
  if (size) payload.set(bytes)
  Object.defineProperty(input.element, 'files', {
    configurable: true, value: [new File([payload], 'logo', { type })]
  })
  await input.trigger('change')
}

describe('custom display platform icons', () => {
  it('shows shared icons on selected and menu items, with initials for other custom platforms', async () => {
    const wrapper = field({ 'custom:qwen': webp })
    expect(wrapper.get('#platform img').attributes('src')).toBe(webp)
    await wrapper.get('#platform').trigger('click')
    const items = wrapper.findAll('[role=option]')
    expect(items.find(item => item.text() === 'QWEN')!.get('img').attributes('src')).toBe(webp)
    expect(items.find(item => item.text().endsWith('Relay'))!.get('[aria-hidden=true]').text()).toBe('R')
    await wrapper.getComponent(ImageUpload).get('button').trigger('click')
    expect(wrapper.find('#platform img').exists()).toBe(false)
  })

  it.each([[31, 31], [32, 33], [257, 257]])('rejects %i by %i images', async (width, height) => {
    decode.mockImplementation(function (this: HTMLImageElement) {
      Object.assign(this, { naturalWidth: width, naturalHeight: height })
    })
    const wrapper = field()
    await upload(wrapper)
    await vi.waitFor(() => expect(wrapper.find('[role=alert]').exists()).toBe(true))
    expect(wrapper.find('#platform img').exists()).toBe(false)
  })

  it.each([
    { data: webp, size: 65537 }, { data: webp.replace('webp', 'gif') }, { data: png.replace('png', 'jpeg') }
  ])('rejects oversized or mismatched files ($data)', async ({ data, size }) => {
    const wrapper = field()
    await upload(wrapper, data, size)
    await vi.waitFor(() => expect(wrapper.find('[role=alert]').exists()).toBe(true))
    expect(wrapper.find('#platform img').exists()).toBe(false)
  })

  it('reports decode errors and accepts a valid retry at the byte limit', async () => {
    decode.mockRejectedValueOnce(new Error('corrupt'))
    const wrapper = field()
    await upload(wrapper, png)
    await vi.waitFor(() => expect(wrapper.find('[role=alert]').exists()).toBe(true))
    await upload(wrapper, webp, 65536)
    await vi.waitFor(() => expect(wrapper.find('#platform img').exists()).toBe(true))
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })

  it.each(['switch', 'replace'])('discards a late decode after %s', async action => {
    let finish!: () => void
    decode.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve }))
    const wrapper = field()
    await upload(wrapper, webp)
    await vi.waitFor(() => expect(decode).toHaveBeenCalledOnce())
    if (action === 'switch') {
      await wrapper.setProps({ modelValue: 'custom:Relay' })
    } else {
      await upload(wrapper, png)
      await vi.waitFor(() => expect(wrapper.get('#platform img').attributes('src')).toBe(png))
    }
    finish()
    await flushPromises()
    expect(wrapper.getComponent(ImageUpload).props('modelValue')).toBe(action === 'switch' ? '' : png)
  })
})
