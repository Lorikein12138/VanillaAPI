import { enableAutoUnmount, mount, RouterLinkStub } from '@vue/test-utils'
import { nextTick } from 'vue'
import { afterEach, expect, it, vi } from 'vitest'
import EntryHeader from '../EntryHeader.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
afterEach(() => vi.unstubAllGlobals())

function header(floating = true) {
  vi.stubGlobal('scrollY', 0)
  return mount(EntryHeader, {
    props: { name: 'VanillaAPI', floating },
    global: { stubs: { RouterLink: RouterLinkStub } },
    slots: { left: '<a href="/docs">Docs</a>', default: '<button>Login</button>' },
    attachTo: document.body
  })
}

async function scrollTo(y: number) {
  vi.stubGlobal('scrollY', y)
  window.dispatchEvent(new Event('scroll'))
  await nextTick()
}

it('condenses on downward travel and expands only after a deliberate reversal', async () => {
  const dock = header()
  await dock.setProps({ travel: 10 })
  expect(dock.classes()).not.toContain('condensed')
  await dock.setProps({ travel: 120 })
  expect(dock.classes()).toContain('condensed')
  expect(dock.get('nav').attributes('inert')).toBeDefined()
  await dock.setProps({ travel: 117 })
  expect(dock.classes()).toContain('condensed')
  await dock.setProps({ travel: 91 })
  expect(dock.classes()).not.toContain('condensed')
  expect(dock.get('nav').attributes('inert')).toBeUndefined()
})

it('leaves no drop button and restores keyboard access on Tab', async () => {
  const dock = header()
  await dock.setProps({ travel: 240 })
  expect(dock.classes()).toContain('condensed')
  expect(dock.find('.drop').exists()).toBe(false)
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }))
  await nextTick()
  expect(dock.classes()).not.toContain('condensed')
  expect(dock.get('nav').attributes('inert')).toBeUndefined()
})

it('preserves the normal non-floating header', async () => {
  const regular = header(false)
  await scrollTo(160)
  expect(regular.classes()).toContain('scrolled')
  expect(regular.find('.drop').exists()).toBe(false)
})
