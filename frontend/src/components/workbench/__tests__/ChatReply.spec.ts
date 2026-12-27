import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import ChatReply from '../ChatReply.vue'

const copy = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: copy }) }))

function render(text: string) {
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: { workbench: { copyCode: 'Copy code' } } } })
  return mount(ChatReply, { props: { text }, global: { plugins: [i18n] } })
}

describe('Workbench chat reply', () => {
  beforeEach(() => copy.mockClear())

  it('formats paragraphs, line breaks, inline code and ordered lists', () => {
    const reply = render('## How to start\n\nEnter **one** idea.\nNext line with `code`.\n\n3. First\n4. Second')
    expect(reply.get('h3').text()).toBe('How to start')
    expect(reply.get('strong').text()).toBe('one')
    expect(reply.findAll('br')).toHaveLength(1)
    expect(reply.get('code').text()).toBe('code')
    expect(reply.get('ol').attributes('start')).toBe('3')
    expect(reply.findAll('li').map(el => el.text())).toEqual(['First', 'Second'])
  })

  it('keeps long tables scrollable inside the reply', () => {
    const reply = render('| Profile | Size |\n| --- | --- |\n| Small | 512 |')
    expect(reply.get('[tabindex="0"] table th').text()).toBe('Profile')
    expect(reply.findAll('td').map(el => el.text())).toEqual(['Small', '512'])
  })

  it('keeps source addresses in reference definitions visible without activating them', () => {
    const reply = render('See [the docs][ref].\n\n[ref]: https://example.invalid/guide\n\nMore details.')
    expect(reply.text()).toContain('[ref]: https://example.invalid/guide')
    expect(reply.find('a,[href],[src]').exists()).toBe(false)
  })

  it('copies only the chosen code snippet and preserves its line breaks and indentation', async () => {
    const code = 'if (a < b && ok) {\n  show("<img src=x>")\n}'
    const reply = render('```js\n' + code + '\n```\n\n```\nsecond\n```')
    expect(reply.get('pre code').element.textContent).toBe(code)
    expect(reply.find('img').exists()).toBe(false)
    await reply.findAll('button')[0].trigger('click')
    expect(copy).toHaveBeenCalledOnce()
    expect(copy).toHaveBeenCalledWith(code)
  })

  it('renders raw markup and external embeds as inert text, without fetching model-provided content', () => {
    const reply = render('<img src="https://example.invalid/one" onerror="bad()">\n\n![remote](https://example.invalid/two)\n\n[run](javascript:bad)\n\n<svg onload="bad()"></svg>')
    expect(reply.find('img, svg, script, iframe, object, a, [src], [href], [onerror], [onload]').exists()).toBe(false)
    expect(reply.text()).toContain('<img')
    expect(reply.text()).toContain('remote')
    expect(reply.text()).toContain('run')
  })
})
