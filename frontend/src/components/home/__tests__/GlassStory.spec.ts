import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { afterEach, expect, it, vi } from 'vitest'
import GlassStory from '../GlassStory.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('renders intermediate card positions after settling and when reversing', async () => {
  let frame!: FrameRequestCallback
  let now = 0
  vi.spyOn(performance, 'now').mockImplementation(() => now)
  vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) => { frame = callback; return 1 })
  vi.stubGlobal('cancelAnimationFrame', vi.fn())
  vi.stubGlobal('matchMedia', () => ({ matches: false }))
  const Observer = class { observe() {} disconnect() {} }
  vi.stubGlobal('IntersectionObserver', Observer)
  vi.stubGlobal('ResizeObserver', Observer)
  const story = mount(GlassStory, {
    props: { name: 'VA', models: [], position: 1 },
    global: { stubs: { StoryPiece: true } }
  })
  try {
    for (const position of [2, 1]) {
      await story.setProps({ position })
      for (let i = 0; i < 5; i++) frame(now += 16)
      await nextTick()
      expect(story.findAll('.props')).toHaveLength(2)
      await story.setProps({ position: 1.5 })
      for (let i = 0; i < 60; i++) frame(now += 16)
      await nextTick()
      const opacity = story.findAll('.caption').reduce((total, caption) =>
        total + Number((caption.element as HTMLElement).style.opacity || 0), 0)
      expect(opacity).toBeCloseTo(1)
      await story.setProps({ position })
      for (let i = 0; i < 60; i++) frame(now += 16)
      await nextTick()
      expect(story.findAll('.props')).toHaveLength(1)
      expect(story.findAll('.caption')[position].classes()).toContain('current')
    }
  } finally {
    story.unmount()
  }
})
