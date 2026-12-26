import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en/common'
import zh from '@/i18n/locales/zh/common'
import AuthModelShowcase from '../AuthModelShowcase.vue'

enableAutoUnmount(afterEach)

function render(locale: 'en' | 'zh') {
  const i18n = createI18n({ legacy: false, locale, messages: { en, zh } })
  return mount(AuthModelShowcase, { attachTo: document.body, global: { plugins: [i18n] } })
}

describe('AuthModelShowcase', () => {
  it('previews each capability and restores the overview when the pointer leaves', async () => {
    const wrapper = render('zh')
    const buttons = wrapper.findAll('button')
    expect(buttons).toHaveLength(4)
    expect(wrapper.find('[data-demo]').exists()).toBe(false)
    for (const [index, model] of Object.values(zh.auth.modelPreview).entries()) {
      const button = buttons[index]
      expect(button.attributes('aria-label')).toBe(model.label)
      await button.trigger('pointerenter', { pointerType: 'mouse' })
      expect(wrapper.findAll('[aria-pressed="true"]')).toHaveLength(1)
      expect(button.attributes('aria-pressed')).toBe('true')
      expect(wrapper.get('.category').text()).toBe(model.label)
      expect(wrapper.findAll('[data-demo]')).toHaveLength(1)
      expect(wrapper.get('[data-demo]').attributes('data-demo')).toBe(Object.keys(zh.auth.modelPreview)[index])
      expect(wrapper.get('h2').text()).toBe(model.title)
      expect(wrapper.get('p').text()).toBe(model.description)
    }
    await buttons[3].trigger('pointerleave', { pointerType: 'mouse' })
    expect(wrapper.find('[data-demo]').exists()).toBe(false)
    expect(wrapper.get('h2').text()).toBe(zh.auth.modelsTitle)
    expect(wrapper.get('p').text()).toBe(zh.auth.modelsDescription)
  })

  it('toggles a touch preview on repeat taps and dismisses it on an outside press', async () => {
    const wrapper = render('en')
    const button = wrapper.get('button')
    const tap = async () => {
      await button.trigger('pointerdown', { pointerType: 'touch' })
      button.element.focus()
      await button.trigger('pointerleave', { pointerType: 'touch' })
      await button.trigger('click')
    }
    await tap()
    expect(button.attributes('aria-pressed')).toBe('true')
    await tap()
    expect(button.attributes('aria-pressed')).toBe('false')
    await tap()
    await wrapper.get('.scene').trigger('pointerdown', { pointerType: 'touch' })
    expect(button.attributes('aria-pressed')).toBe('false')
  })

  it('supports focus, Escape without losing focus, reactivation and blur', async () => {
    const wrapper = render('en')
    const button = wrapper.get('button')
    button.element.focus()
    await nextTick()
    expect(wrapper.get('h2').text()).toBe(en.auth.modelPreview.text.title)
    await wrapper.findAll('button')[1].trigger('pointerenter', { pointerType: 'mouse' })
    await button.trigger('pointerleave', { pointerType: 'mouse' })
    expect(button.attributes('aria-pressed')).toBe('true')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await nextTick()
    expect(document.activeElement).toBe(button.element)
    expect(wrapper.get('h2').text()).toBe(en.auth.modelsTitle)
    await button.trigger('click')
    expect(wrapper.get('p').text()).toBe(en.auth.modelPreview.text.description)
    button.element.blur()
    await nextTick()
    expect(wrapper.get('h2').text()).toBe(en.auth.modelsTitle)
  })
})
