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
      let overlapped = false
      for (let i = 0; i < 5; i++) {
        frame(now += 16)
        await nextTick()
        if (story.findAll('.props').length === 2) overlapped = true
      }
      expect(overlapped).toBe(true)
      await story.setProps({ position: 1.5 })
      for (let i = 0; i < 60; i++) frame(now += 16)
      await nextTick()
      // When the user pauses between scenes the active title must no longer be faded.
      expect(story.findAll('.caption.current')).toHaveLength(1)
      expect((story.get('.caption.current').element as HTMLElement).style.opacity).toBe('')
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
