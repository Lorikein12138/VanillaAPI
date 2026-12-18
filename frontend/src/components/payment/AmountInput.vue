<template>
  <div>
    <label class="group flex cursor-text items-center gap-2 rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 focus-within:border-primary-500 focus-within:ring-2 focus-within:ring-primary-500/20 dark:border-dark-600 dark:bg-dark-900 dark:focus-within:border-primary-400 min-[800px]:px-5 min-[800px]:py-3">
      <span class="font-serif text-lg text-primary-600 dark:text-primary-300 min-[800px]:text-2xl">{{ symbol }}</span>
      <input
        ref="customInput"
        type="text"
        inputmode="decimal"
        autocomplete="off"
        :aria-label="t('payment.customAmount')"
        :aria-invalid="!!error"
        :aria-describedby="error ? 'recharge-amount-error' : undefined"
        :value="customText"
        :placeholder="(0).toFixed(currencyDigits())"
        class="min-w-0 flex-1 bg-transparent font-serif text-2xl tracking-tight placeholder:text-gray-400 focus:outline-none dark:placeholder:text-dark-500 min-[800px]:text-4xl min-[800px]:leading-tight"
        @focus="customInput?.select()"
        @input="handleInput"
      />
      <span class="flex items-center gap-2 text-xs text-gray-600 group-focus-within:text-primary-600 dark:text-dark-400 dark:group-focus-within:text-primary-300 min-[800px]:text-[13px]">
        <Icon name="edit" size="sm" />{{ t('payment.customAmount') }}
      </span>
    </label>
    <p v-if="error" id="recharge-amount-error" role="alert" class="mt-2 text-xs text-amber-800 dark:text-amber-300">{{ error }}</p>

    <p v-if="filteredAmounts.length && deferShortcutQuote" id="shortcut-currency-hint" class="mt-2 text-xs text-gray-600 dark:text-dark-300">
      {{ t('payment.variableCurrencyHint') }}
    </p>
    <div v-if="filteredAmounts.length" class="choices grid grid-cols-3 min-[800px]:grid-cols-5" role="group" aria-labelledby="quick-amounts-label" :aria-describedby="deferShortcutQuote ? 'shortcut-currency-hint' : undefined">
      <span id="quick-amounts-label" class="sr-only" data-testid="quick-amounts-label">{{ t('payment.quickAmounts') }}</span>
      <button
        v-for="amt in filteredAmounts"
        :key="amt"
        type="button"
        class="flex"
        :aria-pressed="modelValue === amt"
        :data-testid="`quick-amount-${amt}`"
        @click="selectAmount(amt)"
      >
        <span class="font-serif text-lg min-[1120px]:text-xl">
          <span v-if="!deferShortcutQuote" class="mr-0.5 text-gray-500 dark:text-dark-400" :class="shortcutCurrencies ? 'block text-xs' : 'text-sm'">{{ shortcutCurrencies?.[amt] ?? symbol }}</span>{{ amt }}
        </span>
        <span
          v-if="!deferShortcutQuote && quoteFor(amt).percent > 0"
          class="rounded-full bg-primary-600/10 px-1.5 text-[11px] font-medium text-primary-600 dark:bg-primary-300/15 dark:text-primary-300"
          data-testid="quick-amount-bonus-badge"
        >{{ badgeText(amt) }}</span>
        <span
          v-if="!deferShortcutQuote && showQuote"
          class="text-[11px] leading-4 text-gray-600 dark:text-dark-300"
          data-testid="quick-amount-credited"
        >{{ secondLine(amt) }}</span>
        <Icon v-if="modelValue === amt" name="check" size="xs" class="absolute right-0 top-0 min-[1120px]:right-1 min-[1120px]:top-1" />
      </button>
      <button
        type="button"
        class="hidden border-dashed text-gray-600 dark:text-dark-300 min-[800px]:flex"
        :aria-label="t('payment.customAmount')"
        :aria-pressed="isCustom"
        data-testid="custom-amount"
        @click="customInput?.focus()"
      >{{ t('payment.customShort') }}</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'
import { getSiteCurrencySymbol } from '@/utils/siteCurrency'
import { ref, computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RechargeBonusTier } from '@/types/payment'
import { formatRechargeBonusNumber, quoteRechargeBonus, type RechargeBonusMode } from '@/utils/rechargeBonus'
import { normalizePaymentQuickAmounts } from '@/utils/paymentQuickAmounts'
import { currencySymbol, formatPaymentAmount } from './currency'

const props = withDefaults(defineProps<{
  amounts?: number[]
  modelValue: number | null
  error?: string
  min?: number
  max?: number
  /** 充值优惠阶梯（按 min_amount 升序）；为空时不显示价签 */
  bonusTiers?: RechargeBonusTier[]
  /** 阶梯模式：bonus 赠金 / discount 折扣 */
  bonusMode?: RechargeBonusMode
  /** 充值倍率（1 支付币种 = multiplier USD），用于计算到账金额 */
  multiplier?: number
  /** 支付币种（折扣模式第二行实付金额的币种与精度） */
  currency?: string
  /** 混合币种时，显示点击档位后自动匹配的支付币种。 */
  shortcutCurrencies?: Record<number, string>
  deferShortcutQuote?: boolean
}>(), {
  amounts: () => normalizePaymentQuickAmounts(undefined),
  min: 0,
  max: 0,
  bonusTiers: () => [],
  bonusMode: 'bonus',
  multiplier: 1,
  currency: undefined,
})

const emit = defineEmits<{
  'update:modelValue': [value: number | null]
}>()

const { t } = useI18n()

const customText = ref('')
const customInput = ref<HTMLInputElement>()

// 0 = no limit
const filteredAmounts = computed(() =>
  props.amounts.filter((a) => (props.min <= 0 || a >= props.min) && (props.max <= 0 || a <= props.max))
)

// 金额按支付币种输入，前缀跟随币种（默认人民币）
const symbol = computed(() => currencySymbol(props.currency))

// 当前金额不是任何快捷金额时，高亮「自定义金额」格
const isCustom = computed(() => props.modelValue !== null && !filteredAmounts.value.includes(props.modelValue))

// 原币等额到账时，快捷按钮无需重复展示同一个金额。
const showQuote = computed(() => !!props.shortcutCurrencies || props.bonusTiers.length > 0 || props.multiplier !== 1 || symbol.value !== getSiteCurrencySymbol())

function currencyDigits(currency = props.currency): number {
  if (!currency) return 2
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function quoteFor(amt: number) {
  return quoteRechargeBonus(props.bonusTiers, amt, {
    multiplier: props.multiplier,
    mode: props.bonusMode,
    currencyDigits: currencyDigits(props.shortcutCurrencies?.[amt]),
  })
}

// 价签文案：赠金「+20%」，折扣「20% OFF」
function badgeText(amt: number): string {
  const percent = formatRechargeBonusNumber(quoteFor(amt).percent)
  return props.bonusMode === 'discount' ? `${percent}% OFF` : `+${percent}%`
}

function secondLine(amt: number): string {
  const quote = quoteFor(amt)
  if (props.bonusMode === 'discount' && props.bonusTiers.length > 0) {
    return t('payment.rechargeBonus.payShort', { amount: formatPaymentAmount(quote.payBase, props.shortcutCurrencies?.[amt] ?? props.currency) })
  }
  return t('payment.rechargeBonus.creditedShort', { amount: getSiteCurrencySymbol() + quote.credited.toFixed(2) })
}

const AMOUNT_PATTERN = /^\d*(\.\d{0,2})?$/

function selectAmount(amt: number) {
  customText.value = String(amt)
  emit('update:modelValue', amt)
}

function handleInput(e: Event) {
  const input = e.target as HTMLInputElement
  const val = input.value
  if (!AMOUNT_PATTERN.test(val)) {
    input.value = customText.value
    return
  }
  customText.value = val
  if (val === '') {
    emit('update:modelValue', null)
    return
  }
  const num = parseFloat(val)
  if (!isNaN(num) && num > 0) {
    emit('update:modelValue', num)
  } else {
    emit('update:modelValue', null)
  }
}

watch(() => props.modelValue, (v) => {
  if (v !== null && String(v) !== customText.value) {
    customText.value = String(v)
  }
}, { immediate: true })
</script>

<style scoped>
.choices {
  @apply mt-6 gap-3;
}

.choices button {
  @apply relative min-h-14 min-w-0 flex-col items-center justify-center gap-0.5 rounded-lg border px-1 py-1 transition-colors hover:border-primary-500/50 focus-visible:outline-primary-600 dark:border-dark-600/70 dark:hover:border-primary-400/50;
  overflow-wrap: anywhere;
}

.choices button[aria-pressed="true"] {
  @apply border-primary-500 bg-primary-50 text-primary-700 shadow-sm dark:border-primary-400 dark:bg-primary-950/30 dark:text-primary-300;
}

@media (max-width: 1250px), (max-height: 800px) {
  .choices { @apply mt-5 gap-2; }
  .choices button { min-height: 52px; }
}

@media (max-width: 799px) {
  .choices { @apply mt-3; }
  .choices button { @apply min-h-11; }
}
</style>
