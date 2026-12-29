<template>
  <BaseDialog :show="!!s.intent" :title="t('workbench.confirmTitle')" :show-close-button="!s.sending && !s.uncertain"
    :close-on-escape="!s.sending && !s.uncertain" @close="s.dismiss">
    <div v-if="intent" class="wb wb-stack">
      <RetentionNotice place="quote" />
      <RetiringNotice v-if="intent.offer.retiring_conversation" :item="intent.offer.retiring_conversation" />
      <div class="wb-summary">
        <small>{{ intent.option.group_name }} · {{ t('workbench.operation.' + intent.option.operation) }}</small>
        <h3 class="wb-break">{{ intent.option.model }}</h3>
        <div class="wb-row">
          <span v-for="(value, key) in intent.input.parameters" :key="key" class="wb-pill">
            {{ t('workbench.field.' + key) }} {{ s.describe(key, value) }}
          </span>
          <span v-if="intent.option.kind === 'text' && intent.offer.context_turns != null" class="wb-pill">
            {{ t('workbench.turns', { n: intent.offer.context_turns }) }}
          </span>
          <span v-for="asset in intent.input.assets" :key="asset.id + asset.role" class="wb-pill">
            {{ t('workbench.slot.' + asset.role) }} · {{ s.collection.known[asset.id]?.name ?? asset.id }}
          </span>
        </div>
        <p class="wb-prose wb-preview">{{ intent.input.prompt }}</p>
        <small v-if="intent.offer.context_compressed">{{ t('workbench.contextCompressed') }}</small>
        <small v-if="intent.offer.context_truncated" class="wb-danger">{{ t('workbench.contextTrimmed') }}</small>
      </div>
      <div v-if="intent.offer.estimated_cost !== ceiling" class="wb-between">
        <span>{{ t('workbench.estimate') }}</span>
        <b>{{ money(intent.offer.estimated_cost) }}</b>
      </div>
      <div class="wb-summary">
        <div class="wb-between" data-charge-limit>
          <b>{{ intent.offer.estimated_cost === ceiling ? t('workbench.estimate') + ' · ' : '' }}{{ t('workbench.ceiling') }}</b>
          <b class="wb-total">{{ money(ceiling) }}</b>
        </div>
        <small v-if="ceiling > intent.offer.estimated_cost">{{ t('workbench.holdHint') }}</small>
      </div>
      <div class="wb-between">
        <span>{{ t('workbench.balance') }}</span>
        <span :title="money(intent.offer.balance)">{{ wallet(intent.offer.balance) }}</span>
      </div>
      <div class="wb-summary">
        <b>{{ t('workbench.settlement') }}</b>
        <small>{{ t('workbench.charge') }}</small>
      </div>
      <div v-if="!s.uncertain && (intent.reuse || intent.separate)" class="wb-banner wb-warn" role="alert">
        {{ t(intent.reuse ? 'workbench.reuseReceipt' : 'workbench.anotherCharge') }}
        <button v-if="intent.reuse" class="wb-btn" :disabled="s.sending" data-action="separate" @click="s.separate">
          {{ t('workbench.separate') }}
        </button>
      </div>
      <small v-if="s.limitedStorage && s.uncertain">{{ t('workbench.limitedStorage') }}</small>
      <div v-if="s.uncertain || s.expired || !intent.offer.affordable" class="wb-banner wb-warn" role="alert">
        {{ t(s.uncertain ? 'workbench.uncertain' : s.expired ? 'workbench.error.quoteChanged' : 'workbench.error.insufficient') }}
      </div>
      <small v-else>{{ t('workbench.validUntil', { time: date(intent.offer.expires_at) }) }}</small>
    </div>
    <template #footer>
      <button class="btn btn-secondary" data-action="dismiss-quote" :disabled="s.sending" @click="s.dismiss">
        {{ t(s.uncertain ? 'workbench.history' : 'common.cancel') }}
      </button>
      <button data-action="confirm" class="btn btn-primary"
        :disabled="s.sending || !!s.conversations.exporting || !intent?.offer.affordable || (s.expired && !s.uncertain)" @click="s.confirm">
        {{ t(s.sending ? 'common.loading' : s.uncertain || intent?.reuse ? 'workbench.retrySame' : 'workbench.confirm') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { date, money, wallet } from './creation'
import { useWorkbench } from './useWorkbench'
import RetentionNotice from './RetentionNotice.vue'
import RetiringNotice from './RetiringNotice.vue'
const { t } = useI18n()
const s = useWorkbench()
const intent = computed(() => s.intent)
const ceiling = computed(() => intent.value?.offer.reservation_cost ?? intent.value?.offer.estimated_cost ?? 0)
</script>
