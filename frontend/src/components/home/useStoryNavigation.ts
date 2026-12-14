import { computed, nextTick, ref, watch } from 'vue'

const lastScene = 8
const finale = lastScene + 1
const range = lastScene + .5

export function useStoryNavigation() {
  const viewport = ref<HTMLElement>()
  const resources = ref<HTMLElement>()
  const position = ref(0)
  const travel = ref(0)
  const atEnd = computed(() => position.value === finale)

  watch(viewport, (element, _, cleanup) => {
    if (!element) return
    const root = element
    let height = root.clientHeight || window.innerHeight
    let alignTimer: number | undefined
    let alignTarget: number | undefined
    let touch = false
    function input(event: PointerEvent) {
      touch = event.pointerType === 'touch'
    }
    function finishTouch() {
      if (touch && alignTarget !== undefined) move(alignTarget)
    }
    const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')

    function readScroll() {
      height = root.clientHeight || window.innerHeight
      const forward = root.scrollTop > travel.value
      travel.value = Math.max(0, root.scrollTop)
      const distance = travel.value / height
      // Separate the two thresholds so a small reversal cannot flash the finale.
      const end = distance >= lastScene + (atEnd.value ? .15 : .35)
      position.value = end ? finale : Math.min(distance, lastScene)
      if (!end && resources.value) resources.value.scrollTop = 0
      window.clearTimeout(alignTimer)
      alignTarget = undefined
      // Leave the native scroll position alone unless text is between titles.
      if (Math.abs(distance - Math.round(distance)) > .4 && distance < lastScene) {
        alignTarget = forward ? Math.ceil(distance) : Math.floor(distance)
        alignTimer = window.setTimeout(() => {
          if (alignTarget !== undefined && !root.matches(':active')) move(alignTarget)
        }, touch ? 100 : 360)
      }
    }

    function move(next: number, instant = false) {
      window.clearTimeout(alignTimer)
      alignTarget = undefined
      const top = Math.max(0, Math.min(next, range)) * height
      if (instant || reduced.matches) {
        root.scrollTop = top
        readScroll()
      } else root.scrollTo({ top, behavior: 'smooth' })
    }

    function key(event: KeyboardEvent) {
      if (event.defaultPrevented || event.altKey || event.metaKey || event.ctrlKey) return
      if (event.target instanceof HTMLElement && event.target.closest('input,textarea,select,button,summary,[contenteditable=true],[role=menu]')) return
      const up = ['ArrowUp','PageUp'].includes(event.key) || (event.key === ' ' && event.shiftKey)
      const down = ['ArrowDown','PageDown',' '].includes(event.key)
      if (atEnd.value && event.key !== 'Home' && (!up || resources.value?.scrollTop)) return
      if (event.key === 'Home') move(0, true)
      else if (event.key === 'End') move(finale, true)
      else if (up || down) move(Math.round(position.value) + (up ? -1 : 1))
      else return
      event.preventDefault()
    }

    function resize() {
      if (!root.clientHeight || root.clientHeight === height) return
      const distance = travel.value / height
      height = root.clientHeight
      move(distance, true)
    }

    root.style.setProperty('--story-range', range * 100 + '%')
    root.addEventListener('pointerdown', input)
    root.addEventListener('scrollend', finishTouch)
    root.addEventListener('scroll', readScroll, { passive: true })
    window.addEventListener('resize', resize)
    window.addEventListener('keydown', key)
    cleanup(() => {
      window.clearTimeout(alignTimer)
      root.removeEventListener('pointerdown', input)
      root.removeEventListener('scrollend', finishTouch)
      root.removeEventListener('scroll', readScroll)
      window.removeEventListener('resize', resize)
      window.removeEventListener('keydown', key)
    })
  }, { flush: 'post' })

  async function restart() {
    if (viewport.value) viewport.value.scrollTop = 0
    position.value = travel.value = 0
    if (resources.value) resources.value.scrollTop = 0
    await nextTick()
    viewport.value?.closest('.entry-home')?.querySelector<HTMLElement>('.brand')?.focus({ preventScroll: true })
  }
  return { viewport, resources, position, travel, atEnd, restart }
}
