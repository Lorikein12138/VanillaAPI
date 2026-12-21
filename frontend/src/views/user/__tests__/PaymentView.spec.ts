import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import PaymentView from '../PaymentView.vue'
import { decidePaymentLaunch, PAYMENT_RECOVERY_STORAGE_KEY } from '@/components/payment/paymentFlow'
import { formatPaymentAmount } from '@/components/payment/currency'
import AmountInput from '@/components/payment/AmountInput.vue'
import SubscriptionPlanCard from '@/components/payment/SubscriptionPlanCard.vue'
import PaymentStatusPanel from '@/components/payment/PaymentStatusPanel.vue'
import { isMobileDevice } from '@/utils/device'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import { setSiteDisplayCurrency } from '@/utils/siteCurrency'
import type { CheckoutInfoResponse, MethodLimit, SubscriptionPlan } from '@/types/payment'

const routeState = vi.hoisted(() => ({
  path: '/purchase',
  query: {} as Record<string, unknown>,
}))

const routerReplace = vi.hoisted(() => vi.fn())
const routerPush = vi.hoisted(() => vi.fn())
const routerResolve = vi.hoisted(() => vi.fn(() => ({ href: '/payment/stripe?mock=1' })))
const createOrder = vi.hoisted(() => vi.fn())
const refreshUser = vi.hoisted(() => vi.fn())
const fetchActiveSubscriptions = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))
const showError = vi.hoisted(() => vi.fn())
const showInfo = vi.hoisted(() => vi.fn())
const showWarning = vi.hoisted(() => vi.fn())
const getCheckoutInfo = vi.hoisted(() => vi.fn())
const pollOrderStatus = vi.hoisted(() => vi.fn())
const verifyOrder = vi.hoisted(() => vi.fn())
const toCanvas = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))
const bridgeInvoke = vi.hoisted(() => vi.fn())
const translate = vi.hoisted(() => vi.fn((key: string) => key))
// Public settings live in a reactive holder so tests can flip feature flags after mount
// and exercise the watchers that react to them.
const appStoreState = vi.hoisted(() => ({
  setPublicSettings: (_value: Record<string, unknown> | undefined) => {},
}))

vi.mock('vue-router', async () => {
  const actual = await vi.importActual<typeof import('vue-router')>('vue-router')
  return {
    ...actual,
    useRoute: () => routeState,
    useRouter: () => ({
      replace: routerReplace,
      push: routerPush,
      resolve: routerResolve,
    }),
  }
})

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: translate,
    }),
  }
})

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: {
      username: 'demo-user',
      balance: 0,
    },
    refreshUser,
  }),
}))

vi.mock('@/stores/payment', () => ({
  usePaymentStore: () => ({
    createOrder,
    pollOrderStatus,
  }),
}))

vi.mock('@/stores/subscriptions', () => ({
  useSubscriptionStore: () => ({
    activeSubscriptions: [],
    fetchActiveSubscriptions,
  }),
}))

vi.mock('@/stores', async () => {
  const { reactive } = await import('vue')
  const state = reactive({ cachedPublicSettings: undefined as Record<string, unknown> | undefined })
  appStoreState.setPublicSettings = (value) => {
    state.cachedPublicSettings = value
  }
  return {
    useAppStore: () => ({
      showError,
      showInfo,
      showWarning,
      get cachedPublicSettings() {
        return state.cachedPublicSettings
      },
    }),
  }
})

vi.mock('@/api/payment', () => ({
  paymentAPI: {
    getCheckoutInfo,
    verifyOrder,
  },
}))

vi.mock('@/utils/device', () => ({
  isMobileDevice: vi.fn(() => true),
}))

vi.mock('qrcode', () => ({ default: { toCanvas } }))

function checkoutInfoFixture(overrides: Partial<CheckoutInfoResponse> = {}) {
  const wxpayMethod: MethodLimit = {
    daily_limit: 0,
    daily_used: 0,
    daily_remaining: 0,
    single_min: 0,
    single_max: 0,
    fee_rate: 0,
    available: true,
  }
  const data: CheckoutInfoResponse = {
    methods: {
      wxpay: wxpayMethod,
    },
    global_min: 0,
    global_max: 0,
    plans: [],
    balance_disabled: false,
    balance_recharge_multiplier: 1,
    subscription_usd_to_cny_rate: 0,
    recharge_fee_rate: 0,
    help_text: '',
    help_image_url: '',
    stripe_publishable_key: '',
  }

  return {
    data: { ...data, ...overrides },
  }
}

function checkoutInfoWithPlansFixture(options: {
  checkout?: Partial<CheckoutInfoResponse>
  method?: Partial<MethodLimit>
  plan?: Partial<SubscriptionPlan>
} = {}) {
  const base = checkoutInfoFixture(options.checkout).data
  const plan: SubscriptionPlan = {
    id: 7,
    group_id: 3,
    name: 'Starter',
    description: '',
    price: 128,
    original_price: 0,
    validity_days: 30,
    validity_unit: 'day',
    rate_multiplier: 1,
    daily_limit_usd: null,
    weekly_limit_usd: null,
    monthly_limit_usd: null,
    features: [],
    group_platform: 'openai',
    sort_order: 1,
    for_sale: true,
    group_name: 'OpenAI',
    ...options.plan,
  }

  return {
    data: {
      ...base,
      methods: {
        ...base.methods,
        wxpay: {
          ...base.methods.wxpay,
          ...options.method,
        },
      },
      plans: [plan],
    },
  }
}

function jsapiOrderFixture(resumeToken: string) {
  return {
    order_id: 123,
    amount: 88,
    pay_amount: 88,
    fee_rate: 0,
    expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'wxpay',
    out_trade_no: 'sub2_jsapi_123',
    result_type: 'jsapi_ready' as const,
    resume_token: resumeToken,
    jsapi: {
      appId: 'wx123',
      timeStamp: '1712345678',
      nonceStr: 'nonce',
      package: 'prepay_id=wx123',
      signType: 'RSA',
      paySign: 'signed',
    },
  }
}

function oauthOrderFixture() {
  return {
    order_id: 456,
    amount: 128,
    pay_amount: 128,
    fee_rate: 0,
    expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'wxpay',
    result_type: 'oauth_required' as const,
    oauth: {
      authorize_url: '/api/v1/auth/oauth/wechat/payment/start?payment_type=wxpay&redirect=%2Fpurchase%3Ffrom%3Dwechat',
      appid: 'wx123',
      scope: 'snsapi_base',
      redirect_url: '/auth/wechat/payment/callback',
    },
  }
}

async function mountSubscriptionConfirm(options: Parameters<typeof checkoutInfoWithPlansFixture>[0] = {}) {
  vi.useRealTimers()
  routeState.path = '/purchase'
  routeState.query = {
    tab: 'subscription',
    group: '3',
  }
  routerReplace.mockReset().mockResolvedValue(undefined)
  routerPush.mockReset().mockResolvedValue(undefined)
  routerResolve.mockClear()
  createOrder.mockReset()
  refreshUser.mockReset()
  fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  showInfo.mockReset()
  showWarning.mockReset()
  getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoWithPlansFixture(options))
  bridgeInvoke.mockReset()
  window.localStorage.clear()
  ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

  const wrapper = shallowMount(PaymentView, {
    global: {
      stubs: {
        AppLayout: {
          template: '<div><slot /></div>',
        },
        Teleport: true,
        Transition: false,
      },
    },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

async function mountSubscriptionPlanList(planCount: number) {
  vi.useRealTimers()
  routeState.path = '/purchase'
  routeState.query = { tab: 'subscription' }
  routerReplace.mockReset().mockResolvedValue(undefined)
  routerPush.mockReset().mockResolvedValue(undefined)
  routerResolve.mockClear()
  createOrder.mockReset()
  refreshUser.mockReset()
  fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  showInfo.mockReset()
  showWarning.mockReset()
  const basePlan = checkoutInfoWithPlansFixture().data.plans[0]
  const plans = Array.from({ length: planCount }, (_, index) => ({
    ...basePlan,
    id: index + 1,
    name: `Plan ${index + 1}`,
  }))
  getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({ plans }))
  bridgeInvoke.mockReset()
  window.localStorage.clear()
  ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

  const wrapper = shallowMount(PaymentView, {
    global: {
      stubs: {
        AppLayout: {
          template: '<div><slot /></div>',
        },
        Teleport: true,
        Transition: false,
      },
    },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

describe('PaymentView help text', () => {
  beforeEach(() => {
    vi.useRealTimers()
    routeState.path = '/purchase'
    routeState.query = {}
    createOrder.mockReset()
    window.localStorage.clear()
  })

  async function mountHelp(help_text: string, help_image_url = '') {
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({ help_text, help_image_url }))
    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          BaseDialog: false,
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    return wrapper
  }

  it('renders headings, emphasis, links, and lists in payment help without starting checkout', async () => {
    const wrapper = await mountHelp('## Recharge help\n\n**Read first**\n\n- [Contact support](https://example.com/help)')
    const help = wrapper.get('.markdown-body')
    expect(help.get('h2').text()).toBe('Recharge help')
    expect(help.get('strong').text()).toBe('Read first')
    expect(help.get('li a').attributes('href')).toBe('https://example.com/help')
    expect(createOrder).not.toHaveBeenCalled()
  })

  it('removes scripts, event handlers, and unsafe URLs from rendered help', async () => {
    const wrapper = await mountHelp([
      '<script>alert(1)</script>',
      '<img src="https://example.com/help.png" onerror="alert(1)">',
      '[Unsafe](javascript:alert%281%29)',
      '[Support](https://example.com/help)',
    ].join('\n\n'))
    const help = wrapper.get('.markdown-body')
    expect(help.find('script').exists()).toBe(false)
    expect(help.get('img').attributes('onerror')).toBeUndefined()
    expect(help.findAll('a').map(link => link.attributes('href'))).toEqual([undefined, 'https://example.com/help'])
  })

  it('keeps plain-text soft line breaks and the separate help image preview', async () => {
    const wrapper = await mountHelp('First line\nSecond line', 'https://example.com/help.png')
    const help = wrapper.get('.markdown-body')
    expect(help.get('p').text()).toBe('First line\nSecond line')
    expect(help.find('br').exists()).toBe(false)
    await wrapper.get('button[aria-label="payment.helpImagePreview"]').trigger('click')
    const preview = wrapper.get('[role="dialog"]')
    expect(preview.get('img').attributes()).toMatchObject({
      src: 'https://example.com/help.png',
      alt: 'payment.helpImageAlt',
    })
    await preview.get('button[aria-label="common.closeDialog"]').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('keeps image-only help without an empty Markdown container', async () => {
    const wrapper = await mountHelp('', 'https://example.com/help.png')
    expect(wrapper.find('.markdown-body').exists()).toBe(false)
    expect(wrapper.get('img').attributes('src')).toBe('https://example.com/help.png')
  })
})

describe('PaymentView subscription plan grid', () => {
  it.each([3, 4, 6])('keeps %i plans on the existing mobile/tablet/desktop grid', async (planCount) => {
    const wrapper = await mountSubscriptionPlanList(planCount)
    const cards = wrapper.findAllComponents(SubscriptionPlanCard)

    expect(cards).toHaveLength(planCount)
    expect([...(cards[0].element.parentElement?.classList ?? [])]).toEqual(expect.arrayContaining([
      'grid',
      'grid-cols-1',
      'sm:grid-cols-2',
      'lg:grid-cols-3',
    ]))
  })
})

describe('PaymentView recharge rate preview', () => {
  it('passes the selected gateway currency and updates the site credit symbol', async () => {
    translate.mockClear()
    routeState.path = '/purchase'
    routeState.query = {}
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({
      balance_recharge_multiplier: 0.5,
      methods: {
        stripe: {
          ...checkoutInfoFixture().data.methods.wxpay,
          currency: 'USD',
        },
      },
    }))

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await flushPromises()

    expect(translate).toHaveBeenCalledWith('payment.rechargeRatePreview', {
      currency: 'USD',
      usd: '0.50',
      symbol: '$',
    })
    try {
      translate.mockClear()
      setSiteDisplayCurrency('CNY')
      await flushPromises()
      expect(translate).toHaveBeenCalledWith('payment.rechargeRatePreview', {
        currency: 'USD',
        usd: '0.50',
        symbol: '¥',
      })
      expect(en.payment.rechargeRatePreview).toContain('1 {currency}')
      expect(zh.payment.rechargeRatePreview).toContain('1 {currency}')
    } finally {
      wrapper.unmount()
      setSiteDisplayCurrency('USD')
    }
  })
})

describe('PaymentView checkout quick amounts', () => {
  beforeEach(() => {
    routeState.path = '/purchase'
    routeState.query = {}
    createOrder.mockReset()
    getCheckoutInfo.mockReset()
    window.localStorage.clear()
  })

  async function mountRecharge(checkout: Partial<CheckoutInfoResponse> = {}) {
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture(checkout))
    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          AmountInput: false,
          PaymentMethodSelector: false,
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    return wrapper
  }

  it('shows an empty receipt without loading recent orders or preselecting an amount', async () => {
    const wrapper = await mountRecharge({ quick_amounts: [25.5] })
    expect(wrapper.find('recent-orders-stub').exists()).toBe(false)
    expect(wrapper.get('input').element.value).toBe('')
    expect(wrapper.get('[data-testid="quick-amount-25.5"]').attributes('aria-pressed')).toBe('false')
    expect(wrapper.get('[data-testid="recharge-credited-row"] dd').text()).toBe('—')
    expect(wrapper.get('[data-testid="recharge-submit"]').attributes('disabled')).toBeDefined()
  })

  it('shows the active method’s own limits when a shortcut switches payment currency', async () => {
    const base = checkoutInfoFixture().data.methods.wxpay
    translate.mockClear()
    const wrapper = await mountRecharge({
      methods: {
        alipay: { ...base, display_name: 'Card A', currency: 'CNY', single_min: 1, single_max: 20 },
        wxpay: { ...base, display_name: 'Card B', currency: 'USD', single_min: 21, single_max: 50 },
      },
      quick_amounts: [10, 30],
    })
    expect(translate).toHaveBeenCalledWith('payment.perTransaction', { range: '¥1 – ¥20' })
    expect(wrapper.get('section[aria-labelledby="amount-title"]').text()).toContain('Card A')
    expect(wrapper.get('[data-testid="quick-amount-10"]').text()).toContain('CNY')
    expect(wrapper.get('[data-testid="quick-amount-30"]').text()).toContain('USD')
    translate.mockClear()
    await wrapper.get('[data-testid="quick-amount-30"]').trigger('click')
    expect(translate).toHaveBeenCalledWith('payment.perTransaction', { range: '$21 – $50' })
    expect(wrapper.get('section[aria-labelledby="amount-title"]').text()).toContain('Card B')
    expect(wrapper.get('[data-testid="quick-amount-10"]').text()).toContain('CNY')
    expect(wrapper.get('[data-testid="quick-amount-30"]').text()).toContain('USD')
  })

  it('predicts the shortcut currency from the discounted gateway amount', async () => {
    const base = checkoutInfoFixture().data.methods.wxpay
    translate.mockClear()
    const wrapper = await mountRecharge({
      methods: {
        alipay: { ...base, single_max: 20 },
        wxpay: { ...base, single_min: 21, single_max: 50, currency: 'USD' },
      },
      quick_amounts: [25, 30],
      recharge_bonus_mode: 'discount',
      recharge_bonus_tiers: [{ min_amount: 25, bonus_percent: 20 }],
    })
    expect(wrapper.get('[data-testid="quick-amount-25"]').text()).toContain('CNY')
    expect(wrapper.get('[data-testid="quick-amount-30"]').text()).toContain('USD')
    expect(translate).toHaveBeenCalledWith('payment.rechargeBonus.payShort', { amount: '$24.00' })
  })

  it('defers shortcut pricing when currency precision can change the matching method twice', async () => {
    const base = checkoutInfoFixture().data.methods.wxpay
    const wrapper = await mountRecharge({
      methods: {
        alipay: { ...base, display_name: 'Alipay', currency: 'CNY', single_min: 1, single_max: 20.99 },
        airwallex: { ...base, display_name: 'Airwallex', currency: 'USD', single_min: 21, single_max: 50 },
        stripe: { ...base, display_name: 'Stripe', currency: 'JPY', single_min: 1, single_max: 10 },
      },
      quick_amounts: [26],
      recharge_bonus_mode: 'discount',
      recharge_bonus_tiers: [{ min_amount: 25, bonus_percent: 20 }],
    })
    await wrapper.get('button[title="Stripe"]').trigger('click')
    const shortcut = wrapper.get('[data-testid="quick-amount-26"]')
    expect(shortcut.text()).toBe('26')
    expect(wrapper.get('section[aria-labelledby="amount-title"]').text()).toContain('payment.variableCurrencyHint')
    await shortcut.trigger('click')
    expect(wrapper.get('aside').text()).toContain('Alipay')
    expect(wrapper.get('aside [aria-live="polite"]').text()).toContain('¥20.80')
    expect(shortcut.text()).toBe('26')
  })

  it('disables checkout when neither gateway accepts its own rounded discount', async () => {
    const base = checkoutInfoFixture().data.methods.wxpay
    const wrapper = await mountRecharge({
      methods: {
        alipay: { ...base, currency: 'CNY', single_min: 21, single_max: 50 },
        stripe: { ...base, currency: 'JPY', single_min: 1, single_max: 20.99 },
      },
      quick_amounts: [26, 30],
      recharge_bonus_mode: 'discount',
      recharge_bonus_tiers: [{ min_amount: 25, bonus_percent: 20 }],
    })
    await wrapper.get('[data-testid="quick-amount-26"]').trigger('click')
    expect(wrapper.get('[role="alert"]').text()).toBe('payment.amountNoMethod')
    expect(wrapper.findAll('[data-testid="payment-method-grid"] button:enabled')).toHaveLength(0)
    expect(wrapper.get('[data-testid="recharge-submit"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="quick-amount-30"]').trigger('click')
    expect(wrapper.get('[data-testid="recharge-submit"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.get('aside [aria-live="polite"]').text()).toContain('¥24.00')
  })

  it('keeps the receipt in sync with method limits, fees, bonus and custom entry', async () => {
    const base = checkoutInfoFixture().data.methods.wxpay
    const wrapper = await mountRecharge({
      methods: {
        alipay: { ...base, display_name: 'Card A', single_max: 20 },
        wxpay: { ...base, display_name: 'Card B', single_min: 21, single_max: 50, currency: 'USD' },
      },
      quick_amounts: [25.5],
      balance_recharge_multiplier: 2,
      recharge_fee_rate: 2,
      recharge_bonus_tiers: [{ min_amount: 25, bonus_percent: 10 }],
    })
    const receipt = wrapper.get('aside')
    expect(receipt.text()).toContain('Card A')
    await wrapper.get('[data-testid="quick-amount-25.5"]').trigger('click')
    expect(receipt.text()).toContain('Card B')
    expect(receipt.get('[data-testid="recharge-bonus-row"]').text()).toContain('+$5.10')
    expect(receipt.get('[data-testid="recharge-credited-row"]').text()).toContain('+$56.10')
    expect(receipt.get('[aria-live="polite"]').text()).toContain('$26.01')
    const submit = receipt.get('[data-testid="recharge-submit"]')
    expect(submit.attributes('disabled')).toBeUndefined()
    await wrapper.get('input').setValue('50.01')
    expect(wrapper.get('input').attributes('aria-invalid')).toBe('true')
    expect(submit.attributes('disabled')).toBeDefined()
    await wrapper.get('input').setValue('')
    expect(receipt.get('[data-testid="recharge-balance-after-row"] dd').text()).toBe('—')
    expect(createOrder).not.toHaveBeenCalled()
  })

  it('passes configured checkout amounts to the existing input and keeps the order payload independent of the shortcut list', async () => {
    const wrapper = await mountRecharge({ quick_amounts: [100, 25.5, 5] })
    const amountInput = wrapper.getComponent(AmountInput)
    expect(getCheckoutInfo).toHaveBeenCalledTimes(1)
    expect(amountInput.props('amounts')).toEqual([5, 25.5, 100])

    await amountInput.vm.$emit('update:modelValue', 17.25)
    expect(amountInput.props('modelValue')).toBe(17.25)
    createOrder.mockRejectedValueOnce(new Error('test order response'))
    await wrapper.get('[data-testid="recharge-submit"]').trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({
      amount: 17.25,
      payment_type: 'wxpay',
      order_type: 'balance',
    }))
    expect(getCheckoutInfo).toHaveBeenCalledTimes(1)
  })

  it('opens the payment result when the create response has already settled', async () => {
    const wrapper = await mountRecharge()
    routerPush.mockClear()
    createOrder.mockResolvedValue({
      order_id: 42,
      amount: 5.01,
      pay_amount: 5.01,
      original_pay_amount: 5,
      status: 'COMPLETED',
      out_trade_no: 'actual-order-42',
      resume_token: 'resume-42',
    })
    await wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 5)
    await wrapper.get('[data-testid="recharge-submit"]').trigger('click')
    await flushPromises()
    expect(routerPush).toHaveBeenCalledWith({ path: '/payment/result', query: {
      order_id: '42', out_trade_no: 'actual-order-42', resume_token: 'resume-42',
    } })
  })

  it.each([
    { mode: 'popup', reopen: false, shouldClose: true },
    { mode: 'popup', reopen: true, shouldClose: true },
    { mode: 'redirect', reopen: false, shouldClose: false },
  ])('handles the $mode payment window on success (reopened: $reopen)', async ({ mode, reopen, shouldClose }) => {
    vi.mocked(isMobileDevice).mockReturnValue(false)
    routerPush.mockClear()
    const popup = { closed: false, close: vi.fn() }
    const open = vi.spyOn(window, 'open').mockReturnValue(popup as unknown as Window)
    const wrapper = await mountRecharge()
    try {
      const payUrl = 'https://pay.example.com/checkout'
      createOrder.mockResolvedValue({
        order_id: 42,
        amount: 10,
        pay_amount: 10,
        pay_url: payUrl,
        payment_mode: mode,
      })
      await wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
      await wrapper.get('[data-testid="recharge-submit"]').trigger('click')
      await flushPromises()

      expect(open).toHaveBeenCalledWith(payUrl, 'paymentPopup', expect.any(String))
      expect(popup.close).not.toHaveBeenCalled()
      expect(routerPush).not.toHaveBeenCalled()

      const panel = wrapper.getComponent(PaymentStatusPanel)
      const reopenedPopup = { closed: false, close: vi.fn() }
      if (reopen) {
        popup.closed = true
        panel.vm.$emit('popupOpened', reopenedPopup as unknown as Window)
      }
      panel.vm.$emit('success')
      await flushPromises()

      expect(popup.close).toHaveBeenCalledTimes(shouldClose && !reopen ? 1 : 0)
      expect(reopenedPopup.close).toHaveBeenCalledTimes(reopen ? 1 : 0)
      expect(routerPush).toHaveBeenCalledTimes(1)
      expect(routerPush).toHaveBeenCalledWith({
        path: '/payment/result',
        query: { order_id: '42' },
      })
    } finally {
      wrapper.unmount()
      open.mockRestore()
      vi.mocked(isMobileDevice).mockReturnValue(true)
    }
  })

  it('keeps an explicit empty list and falls back to shared defaults for an older checkout response', async () => {
    const empty = await mountRecharge({ quick_amounts: [] })
    expect(empty.getComponent(AmountInput).props('amounts')).toEqual([])
    expect(getCheckoutInfo).toHaveBeenCalledTimes(1)
    empty.unmount()

    getCheckoutInfo.mockReset()
    const legacy = await mountRecharge()
    expect(legacy.getComponent(AmountInput).props('amounts')).toEqual([10, 20, 50, 100, 200, 500, 1000, 2000, 5000])
    expect(getCheckoutInfo).toHaveBeenCalledTimes(1)
  })

  it('keeps Stripe secrets in recovery storage while routing only order and resume token', async () => {
    routerResolve.mockClear()
    const wrapper = await mountRecharge({ quick_amounts: [], methods: { stripe: { ...checkoutInfoFixture().data.methods.wxpay, currency: 'USD' } } })
    createOrder.mockResolvedValue({ order_id: 42, amount: 37.25, pay_amount: 37.25, currency: 'USD', payment_type: 'stripe', client_secret: 'pi_secret_42', resume_token: 'resume-42', expires_at: '2099-01-01T00:30:00.000Z' })
    // Stripe 落地页走 location.href 整页跳转，jsdom 不支持导航，替换 location 接住跳转地址
    const originalLocation = window.location
    const locationState = { href: 'http://localhost/purchase', origin: 'http://localhost' }
    Object.defineProperty(window, 'location', { configurable: true, value: locationState })
    try {
      await wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 37.25)
      await wrapper.get('[data-testid="recharge-submit"]').trigger('click')
      await flushPromises()
    } finally {
      Object.defineProperty(window, 'location', { configurable: true, value: originalLocation })
    }
    expect(locationState.href).toBe('/payment/stripe?mock=1')
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ amount: 37.25, order_type: 'balance' }))
    const stripeRoute = routerResolve.mock.calls.find(([location]) => location.path === '/payment/stripe')?.[0]
    expect(stripeRoute).toEqual({ path: '/payment/stripe', query: { order_id: '42', method: undefined, resume_token: 'resume-42' } })
    expect(JSON.stringify(stripeRoute)).not.toContain('pi_secret_42')
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toContain('pi_secret_42')
  })
})

describe('PaymentView subscription confirmation amounts', () => {
  it('shows converted CNY pay amount using the subscription rate, not the balance multiplier', async () => {
    const wrapper = await mountSubscriptionConfirm({
      checkout: {
        balance_recharge_multiplier: 0.14,
        subscription_usd_to_cny_rate: 7.15,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 9.99,
        original_price: 12.99,
      },
    })

    const text = wrapper.text()
    const convertedPrice = formatPaymentAmount(71.43, 'CNY')
    const convertedOriginalPrice = formatPaymentAmount(92.88, 'CNY')

    expect(text).toContain(convertedPrice)
    expect(text).toContain(convertedOriginalPrice)
    expect(text).not.toContain(formatPaymentAmount(9.99, 'CNY'))
    // 换算必须使用订阅汇率（×7.15），而不是余额倍率（÷0.14 = 71.36）
    expect(text).not.toContain(formatPaymentAmount(71.36, 'CNY'))
    expect(wrapper.findAll('button').some(button => button.text().includes(convertedPrice))).toBe(true)
  })

  it('keeps plan price when the subscription rate is not configured or payment currency is not CNY', async () => {
    // opt-in 回归锁：即使余额倍率已配置，未配置订阅汇率时 CNY 订阅仍按 price 直付
    const cnyWrapper = await mountSubscriptionConfirm({
      checkout: {
        balance_recharge_multiplier: 0.14,
        subscription_usd_to_cny_rate: 0,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 7.99,
      },
    })

    expect(cnyWrapper.text()).toContain(formatPaymentAmount(7.99, 'CNY'))
    expect(cnyWrapper.text()).not.toContain(formatPaymentAmount(57.07, 'CNY'))
    expect(cnyWrapper.text()).not.toContain(formatPaymentAmount(57.13, 'CNY'))

    const usdWrapper = await mountSubscriptionConfirm({
      checkout: {
        subscription_usd_to_cny_rate: 7.15,
      },
      method: {
        currency: 'USD',
      },
      plan: {
        price: 7.99,
        original_price: 9.99,
      },
    })

    expect(usdWrapper.text()).toContain(formatPaymentAmount(7.99, 'USD'))
    expect(usdWrapper.text()).toContain(formatPaymentAmount(9.99, 'USD'))
  })

  it('adds fee rate after CNY rate conversion to match backend pay_amount', async () => {
    const wrapper = await mountSubscriptionConfirm({
      checkout: {
        subscription_usd_to_cny_rate: 7.15,
        recharge_fee_rate: 2.5,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 9.99,
      },
    })

    const text = wrapper.text()
    const convertedPrice = formatPaymentAmount(71.43, 'CNY')
    const fee = formatPaymentAmount(1.79, 'CNY')
    const total = formatPaymentAmount(73.22, 'CNY')

    expect(text).toContain(convertedPrice)
    expect(text).toContain(fee)
    expect(text).toContain(total)
    expect(wrapper.findAll('button').some(button => button.text().includes(total))).toBe(true)
  })
})

describe('PaymentView payment recovery', () => {
  beforeEach(() => {
    vi.useRealTimers()
    routeState.path = '/purchase'
    routeState.query = {}
    routerReplace.mockReset().mockResolvedValue(undefined)
    routerPush.mockReset().mockResolvedValue(undefined)
    routerResolve.mockClear()
    createOrder.mockReset()
    refreshUser.mockReset()
    fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
    showError.mockReset()
    showInfo.mockReset()
    showWarning.mockReset()
    bridgeInvoke.mockReset()
    window.localStorage.clear()
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined
  })

  it('persists verified payment_info and server amounts instead of stale recovery QR/money', async () => {
    vi.useFakeTimers()
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture())
    const snapshot = decidePaymentLaunch({
      order_id: 42, amount: 999, pay_amount: 888, fee_rate: 0,
      payment_mode: 'qrcode', payment_info: { version: 1, actual_amount: '777', qr_content: 'cached-code' },
      out_trade_no: 'order-42', pay_url: 'https://cached.example/42', expires_at: '2099-01-01T00:00:00Z',
    }, { visibleMethod: 'wxpay', orderType: 'balance', isMobile: false }).recovery
    localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify(snapshot))
    const order = {
      id: 42, user_id: 9, amount: 2, pay_amount: 1, fee_rate: 0, payment_type: 'wxpay',
      out_trade_no: 'order-42', status: 'PENDING', order_type: 'balance',
      created_at: '2026-11-14T00:00:00Z', expires_at: '2099-01-01T00:00:00Z', refund_amount: 0,
      pay_url: 'https://cashier.example/42', qr_code: 'unsafe-legacy',
      payment_info: { version: 1, actual_amount: '1.01', qr_content: 'server-code' },
    }
    pollOrderStatus.mockReset().mockResolvedValue(order)
    verifyOrder.mockReset().mockResolvedValue({ data: order })
    const wrapper = shallowMount(PaymentView, { global: { stubs: {
      AppLayout: { template: '<div><slot /></div>' }, PaymentStatusPanel: false, Teleport: true, Transition: false,
    } } })
    try {
      await flushPromises()
      expect(wrapper.get('[data-test="actual-amount"]').text()).toBe('¥1.01')
      expect(JSON.parse(localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)!)).toMatchObject({
        amount: 2, payAmount: 1, qrCode: '', payUrl: order.pay_url, paymentInfo: order.payment_info,
      })
      expect(toCanvas).not.toHaveBeenCalledWith(expect.anything(), 'cached-code', expect.anything())
      expect(createOrder).not.toHaveBeenCalled()
    } finally { wrapper.unmount(); vi.useRealTimers() }
  })

  it('persists payment_info returned by token-based WeChat resume without reordering', async () => {
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture())
    routeState.query = { wechat_resume: '1', wechat_resume_token: 'resume-info-42' }
    const paymentInfo = { version: 1, actual_amount: '1.01', qr_content: 'wechat-resumed-code' }
    createOrder.mockResolvedValue({ order_id: 42, amount: 2, pay_amount: 1, fee_rate: 0,
      expires_at: '2099-01-01T00:00:00Z', payment_mode: 'qrcode', payment_info: paymentInfo, resume_token: 'resume-info-42' })
    const wrapper = shallowMount(PaymentView, { global: { stubs: {
      AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false,
    } } })
    try {
      await flushPromises()
      expect(createOrder).toHaveBeenCalledTimes(1)
      expect(createOrder.mock.calls[0]?.[0]).toMatchObject({ wechat_resume_token: 'resume-info-42' })
      expect(wrapper.getComponent(PaymentStatusPanel).props('paymentInfo')).toEqual(paymentInfo)
      expect(JSON.parse(localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)!)).toMatchObject({ amount: 2, payAmount: 1, paymentInfo })
    } finally { wrapper.unmount() }
  })

  it('restores a custom EasyPay method as the selected payment method', async () => {
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture({
      methods: {
        wxpay: checkoutInfoFixture().data.methods.wxpay,
        ldc: {
          daily_limit: 0,
          daily_used: 0,
          daily_remaining: 0,
          single_min: 0,
          single_max: 0,
          fee_rate: 0,
          available: true,
          display_name: 'LDC Pay',
        },
      },
    }))
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
      orderId: 888,
      amount: 66,
      qrCode: 'ldc-qr',
      expiresAt: '2099-01-01T00:10:00.000Z',
      paymentType: 'ldc',
      payUrl: 'https://pay.example.com/ldc',
      outTradeNo: 'sub2_ldc_888',
      clientSecret: '',
      intentId: '',
      currency: '',
      countryCode: '',
      paymentEnv: '',
      payAmount: 66,
      orderType: 'balance',
      paymentMode: 'popup',
      resumeToken: '',
      createdAt: Date.now(),
    }))

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: {
            template: '<div><slot /></div>',
          },
          PaymentStatusPanel: {
            template: '<button data-test="payment-done" @click="$emit(\'done\')" />',
          },
          PaymentMethodSelector: {
            props: ['selected'],
            template: '<div data-test="method-selector">{{ selected }}</div>',
          },
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()
    await wrapper.find('[data-test="payment-done"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-test="method-selector"]').text()).toBe('ldc')
  })

  it.each(['EXPIRED', 'CANCELLED', 'PAID', 'PENDING', 'UNKNOWN', 'error'])(
    'recovers a stored desktop QR order with no payment-entry flash before %s verification', async (status) => {
      vi.useFakeTimers()
      vi.mocked(isMobileDevice).mockReturnValue(false)
      getCheckoutInfo.mockResolvedValue(checkoutInfoFixture())
      toCanvas.mockClear()
      const order = {
        id: 42, user_id: 9, amount: 10, pay_amount: 10, fee_rate: 0,
        payment_type: 'ldc', out_trade_no: 'qr-42', status: 'PENDING', order_type: 'balance',
        created_at: '2026-11-14T00:00:00Z', expires_at: '2099-01-01T00:10:00Z', refund_amount: 0,
      }
      pollOrderStatus.mockReset().mockResolvedValue(order)
      let resolve!: (result: { data: typeof order }) => void
      let reject!: (reason: Error) => void
      verifyOrder.mockReset().mockReturnValue(new Promise((yes, no) => { resolve = yes; reject = no }))
      window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
        orderId: 42, amount: 10, qrCode: 'qr-data', payUrl: 'https://pay.example.com/42',
        // An already overdue local deadline must also recover through server verification.
        expiresAt: '2026-01-01T00:00:00Z', paymentType: 'ldc', outTradeNo: 'qr-42',
        clientSecret: '', payAmount: 10, orderType: 'balance', paymentMode: 'qrcode', resumeToken: '', createdAt: Date.now(),
      }))
      const wrapper = shallowMount(PaymentView, {
        global: { stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          PaymentStatusPanel: false,
          Teleport: true,
          Transition: false,
        } },
      })
      try {
        await flushPromises()
        const panel = wrapper.getComponent(PaymentStatusPanel)
        expect(panel.props()).toMatchObject({ recovering: true, paymentMode: 'qrcode', orderType: 'balance' })
        expect(verifyOrder).toHaveBeenCalledWith('qr-42')
        expect(wrapper.find('canvas').exists()).toBe(false)
        expect(wrapper.text()).not.toContain('payment.qr.openPayWindow')
        expect(toCanvas).not.toHaveBeenCalled()
        if (status === 'error') reject(new Error('temporary outage'))
        else resolve({ data: { ...order, status } })
        await flushPromises()
        if (status === 'PENDING') {
          expect(wrapper.find('canvas').exists()).toBe(true)
          expect(wrapper.text()).toContain('payment.qr.openPayWindow')
        } else {
          expect(wrapper.find('canvas').exists()).toBe(false)
          expect(toCanvas).not.toHaveBeenCalled()
        }
        if (status === 'EXPIRED' || status === 'CANCELLED') {
          expect(wrapper.text()).toContain(`payment.qr.${status.toLowerCase()}`)
          expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
        } else if (status === 'PAID') {
          expect(routerPush).toHaveBeenCalledWith({ path: '/payment/result', query: { order_id: '42', out_trade_no: 'qr-42' } })
          expect(refreshUser).toHaveBeenCalledTimes(1)
        } else {
          expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).not.toBeNull()
          expect(routerPush).not.toHaveBeenCalled()
        }
      } finally {
        wrapper.unmount()
        vi.mocked(isMobileDevice).mockReturnValue(true)
        vi.useRealTimers()
      }
    },
  )
})

describe('PaymentView WeChat JSAPI flow', () => {
  beforeEach(() => {
    routeState.path = '/purchase'
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-123',
    }
    routerReplace.mockReset().mockResolvedValue(undefined)
    routerPush.mockReset().mockResolvedValue(undefined)
    routerResolve.mockClear()
    createOrder.mockReset()
    refreshUser.mockReset()
    fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
    showError.mockReset()
    showInfo.mockReset()
    showWarning.mockReset()
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture())
    bridgeInvoke.mockReset()
    window.localStorage.clear()
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = {
      invoke: bridgeInvoke,
    }
  })

  it('resets payment state and redirects to /payment/result after JSAPI reports success', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-123'))
    bridgeInvoke.mockImplementation((_action, _payload, callback) => {
      callback({ err_msg: 'get_brand_wcpay_request:ok' })
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith({ path: '/purchase', query: {} })
    expect(routerPush).toHaveBeenCalledWith({
      path: '/payment/result',
      query: {
        order_id: '123',
        out_trade_no: 'sub2_jsapi_123',
        resume_token: 'resume-token-123',
      },
    })
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('resets payment state when JSAPI reports cancellation', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-cancel'))
    bridgeInvoke.mockImplementation((_action, _payload, callback) => {
      callback({ err_msg: 'get_brand_wcpay_request:cancel' })
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(showInfo).toHaveBeenCalledWith('payment.qr.cancelled')
    expect(routerPush).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('clears stale recovery state when JSAPI never becomes available', async () => {
    vi.useFakeTimers()
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-missing-bridge'))
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })

    await flushPromises()
    await vi.advanceTimersByTimeAsync(4000)
    await flushPromises()
    await flushPromises()

    expect(showError).toHaveBeenCalledWith(
      'payment.errors.wechatJsapiUnavailable payment.errors.wechatOpenInWeChatHint',
    )
    expect(routerPush).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
    expect(wrapper.html()).not.toContain('payment-status-panel-stub')
  })

  it('clears a stale recovery snapshot before handling wechat resume callback params', async () => {
    createOrder.mockRejectedValueOnce(new Error('resume failed'))
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
      orderId: 999,
      amount: 66,
      qrCode: 'stale-qr',
      expiresAt: '2099-01-01T00:10:00.000Z',
      paymentType: 'alipay',
      payUrl: 'https://pay.example.com/stale',
      outTradeNo: 'stale-out-trade-no',
      clientSecret: '',
      intentId: '',
      currency: '',
      countryCode: '',
      paymentEnv: '',
      payAmount: 66,
      orderType: 'balance',
      paymentMode: 'popup',
      resumeToken: '',
      createdAt: Date.UTC(2099, 0, 1, 0, 0, 0),
    }))

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({
      wechat_resume_token: 'resume-token-123',
    }))
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('keeps subscription resume context for token-only WeChat callbacks', async () => {
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-subscription-7',
      payment_type: 'wxpay_direct',
      order_type: 'subscription',
      plan_id: '7',
    }
    getCheckoutInfo.mockResolvedValue(checkoutInfoWithPlansFixture())
    createOrder.mockResolvedValue(oauthOrderFixture())

    const originalLocation = window.location
    const locationState = {
      href: 'http://localhost/purchase',
      origin: 'http://localhost',
    }
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: locationState,
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith({ path: '/purchase', query: {} })
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({
      payment_type: 'wxpay',
      order_type: 'subscription',
      plan_id: 7,
      wechat_resume_token: 'resume-subscription-7',
    }))
    expect(locationState.href).toContain('/api/v1/auth/oauth/wechat/payment/start?')
    expect(new URL(locationState.href, 'http://localhost').searchParams.get('redirect')).toBe(
      '/purchase?from=wechat&payment_type=wxpay&order_type=subscription&plan_id=7',
    )

    Object.defineProperty(window, 'location', {
      configurable: true,
      value: originalLocation,
    })
  })

  it('falls back to QR flow when mobile WeChat payment is unavailable', async () => {
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-h5',
      payment_type: 'wxpay_direct',
    }
    createOrder
      .mockRejectedValueOnce({ reason: 'WECHAT_H5_NOT_AUTHORIZED' })
      .mockResolvedValueOnce({
        order_id: 778,
        amount: 88,
        pay_amount: 88,
        fee_rate: 0,
        expires_at: '2099-01-01T00:10:00.000Z',
        payment_type: 'wxpay',
        qr_code: 'weixin://wxpay/bizpayurl?pr=fallback-native',
        out_trade_no: 'sub2_qr_778',
      })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(createOrder).toHaveBeenNthCalledWith(1, expect.objectContaining({
      payment_type: 'wxpay',
      is_mobile: true,
      wechat_resume_token: 'resume-token-h5',
    }))
    expect(createOrder).toHaveBeenNthCalledWith(2, expect.objectContaining({
      payment_type: 'wxpay',
      is_mobile: false,
      payment_source: 'hosted_redirect',
    }))
    expect(showWarning).toHaveBeenCalledWith('payment.errors.mobilePaymentFallbackToQr')
    expect(showError).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toContain('weixin://wxpay/bizpayurl?pr=fallback-native')
  })
})

describe('PaymentView subscription feature flag', () => {
  afterEach(() => {
    appStoreState.setPublicSettings(undefined)
  })

  function tabLabels(wrapper: Awaited<ReturnType<typeof mountSubscriptionPlanList>>) {
    return wrapper
      .findAll('button')
      .map((button) => button.text())
      .filter((text) => text === 'payment.tabTopUp' || text === 'payment.tabSubscribe')
  }

  it('keeps the top-up / subscribe switcher when subscription_enabled is absent (opt-out default)', async () => {
    const wrapper = await mountSubscriptionPlanList(2)

    expect(tabLabels(wrapper)).toEqual(['payment.tabTopUp', 'payment.tabSubscribe'])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(2)
  })

  it('drops the subscribe tab, hides the switcher and ignores ?tab=subscription when subscriptions are disabled', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionPlanList(2)

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).toContain('payment.rechargeAccount')
  })

  it('shows an unavailable notice instead of a doomed top-up form when balance recharge is disabled too', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionConfirm({ checkout: { balance_disabled: true } })

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).not.toContain('payment.confirmSubscription')
    expect(wrapper.text()).not.toContain('payment.rechargeAccount')
    expect(wrapper.text()).toContain('payment.billingUnavailable')
    wrapper.unmount()
  })

  it('falls back from the subscribe tab to top-up when the flag flips off after mount', async () => {
    const wrapper = await mountSubscriptionPlanList(2)
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(2)

    appStoreState.setPublicSettings({ subscription_enabled: false })
    await flushPromises()

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).toContain('payment.rechargeAccount')
    wrapper.unmount()
  })

  it('enters the subscribe tab when a subscription-only site turns subscriptions back on', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionConfirm({ checkout: { balance_disabled: true } })
    expect(wrapper.text()).toContain('payment.billingUnavailable')

    appStoreState.setPublicSettings({ subscription_enabled: true })
    await flushPromises()

    expect(wrapper.text()).not.toContain('payment.billingUnavailable')
    expect(wrapper.text()).not.toContain('payment.rechargeAccount')
    expect(wrapper.findAllComponents(SubscriptionPlanCard).length).toBeGreaterThan(0)
    wrapper.unmount()
  })
})
