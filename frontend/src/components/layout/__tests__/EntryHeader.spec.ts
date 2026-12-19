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

it('keeps the floating dock visible while morphing the brand on scroll', async () => {
  const dock = header()
  await dock.setProps({ travel: 10 })
  expect(dock.classes()).not.toContain('scrolled')
  expect(dock.classes()).not.toContain('condensed')
  await dock.setProps({ travel: 120 })
  expect(dock.classes()).toContain('scrolled')
  expect(dock.classes()).not.toContain('condensed')
  expect(dock.get('nav').attributes('inert')).toBeUndefined()
  await dock.setProps({ travel: 20 })
  expect(dock.classes()).toContain('scrolled')
  await dock.setProps({ travel: 0 })
  expect(dock.classes()).not.toContain('scrolled')
})

it('keeps keyboard access available throughout the floating dock', async () => {
  const dock = header()
  await dock.setProps({ travel: 240 })
  expect(dock.classes()).toContain('scrolled')
  expect(dock.classes()).not.toContain('condensed')
  expect(dock.get('nav').attributes('inert')).toBeUndefined()
  expect(dock.get('.brand').attributes('inert')).toBeUndefined()
  expect(dock.get('.right').attributes('inert')).toBeUndefined()
  expect(dock.find('.drop').exists()).toBe(false)
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }))
  await nextTick()
  expect(dock.classes()).toContain('scrolled')
  expect(dock.classes()).not.toContain('condensed')
  expect(dock.get('nav').attributes('inert')).toBeUndefined()
})

it('preserves the normal non-floating header', async () => {
  const regular = header(false)
  await scrollTo(160)
  expect(regular.classes()).toContain('scrolled')
  expect(regular.find('.drop').exists()).toBe(false)
})
