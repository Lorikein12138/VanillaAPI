<template>
  <div>
    <label v-if="showLabel" class="mb-2 block text-sm text-gray-600 dark:text-dark-300">
      {{ t('payment.paymentMethod') }}
    </label>
    <div
      data-testid="payment-method-grid"
      role="group"
      :aria-label="t('payment.paymentMethod')"
      :class="compact ? 'grid grid-cols-1 gap-2 min-[360px]:grid-cols-2 min-[800px]:flex min-[800px]:flex-wrap min-[800px]:gap-3' : 'grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3'"
    >
      <button
        v-for="method in sortedMethods"
        :key="method.type"
        type="button"
        :title="methodLabel(method)"
        :disabled="!method.available"
        :aria-pressed="selected === method.type"
        :class="[
          'flex min-w-0 items-center rounded-lg border text-left transition-colors focus-visible:outline-primary-600',
          compact ? 'min-h-11 gap-1.5 px-2 py-1 min-[800px]:min-h-[50px] min-[800px]:w-48 min-[800px]:max-w-[calc(50%-6px)] min-[800px]:gap-2.5 min-[800px]:px-4' : 'h-[60px] gap-3 px-4',
          !method.available
            ? 'cursor-not-allowed border-gray-200 bg-gray-50 opacity-50 dark:border-dark-700 dark:bg-dark-800/50'
            : selected === method.type
              ? compact
                ? 'border-primary-500 bg-primary-50 shadow-sm dark:border-primary-400 dark:bg-primary-950/30'
                : 'border-gray-950 bg-gray-100/70 text-gray-950 dark:border-dark-50 dark:bg-dark-700 dark:text-dark-50'
              : 'border-gray-200 bg-white text-gray-800 hover:border-gray-400 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-100 dark:hover:border-dark-500',
        ]"
        @click="method.available && emit('select', method.type)"
      >
        <img :src="methodIcon(method.type)" alt="" class="shrink-0 object-contain" :class="compact ? 'size-6 min-[800px]:size-7' : 'size-7'" />
        <span class="flex min-w-0 flex-1 flex-col items-start gap-1 leading-none">
          <span data-testid="payment-method-label" class="block w-full font-medium" :class="compact ? 'break-words text-sm' : 'truncate text-[15px]'">
            {{ methodLabel(method) }}
          </span>
          <span
            v-if="method.fee_rate > 0"
            class="text-[11px] text-gray-500 dark:text-dark-400"
          >
            {{ t('payment.fee') }} {{ method.fee_rate }}%
          </span>
        </span>
        <!-- 单选指示：选中为实心对勾，未选为空心圆 -->
        <span
          aria-hidden="true"
          :class="[
            'flex shrink-0 items-center justify-center rounded-full',
            compact ? 'size-4 border' : 'size-[18px] border-[1.5px]',
            selected === method.type && method.available
              ? compact
                ? 'border-transparent bg-primary-600 text-white dark:bg-primary-300 dark:text-dark-950'
                : 'border-gray-950 bg-gray-950 text-gray-50 dark:border-dark-50 dark:bg-dark-50 dark:text-dark-950'
              : 'border-gray-300 dark:border-dark-600',
          ]"
        >
          <svg v-if="selected === method.type && method.available" class="h-2.5 w-2.5" viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M2 5.2 4.2 7.4 8 2.8" /></svg>
        </span>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { METHOD_ORDER, isBuiltInAlipayMethod, isBuiltInWxpayMethod } from './providerConfig'
import alipayIcon from '@/assets/icons/alipay.svg'
import wxpayIcon from '@/assets/icons/wxpay.svg'
import stripeIcon from '@/assets/icons/stripe.svg'
import airwallexIcon from '@/assets/icons/airwallex.svg'
import paymentIcon from '@/assets/icons/payment.svg'

export interface PaymentMethodOption {
  type: string
  display_name?: string
  fee_rate: number
  available: boolean
}

const props = withDefaults(defineProps<{
  methods: PaymentMethodOption[]
  selected: string
  compact?: boolean
  /** 外部已有分区标题时隐藏组件自带标签 */
  showLabel?: boolean
}>(), {
  showLabel: true,
})

const emit = defineEmits<{
  select: [type: string]
}>()

const { t } = useI18n()

const METHOD_ICONS: Record<string, string> = {
  alipay: alipayIcon,
  wxpay: wxpayIcon,
  stripe: stripeIcon,
  airwallex: airwallexIcon,
  credit_card: paymentIcon,
}

const sortedMethods = computed(() => {
  const order: readonly string[] = METHOD_ORDER
  return [...props.methods].sort((a, b) => {
    const ai = order.indexOf(a.type)
    const bi = order.indexOf(b.type)
    return (ai === -1 ? 999 : ai) - (bi === -1 ? 999 : bi)
  })
})

function methodIcon(type: string): string {
  if (isBuiltInAlipayMethod(type)) return METHOD_ICONS.alipay
  if (isBuiltInWxpayMethod(type)) return METHOD_ICONS.wxpay
  if (type === 'airwallex') return METHOD_ICONS.airwallex
  return METHOD_ICONS[type] || paymentIcon
}

function methodLabel(method: PaymentMethodOption): string {
  return method.display_name || t(`payment.methods.${method.type}`, method.type)
}
</script>
