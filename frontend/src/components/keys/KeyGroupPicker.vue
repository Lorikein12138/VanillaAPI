<template>
  <div class="space-y-3">
    <fieldset data-tour="key-form-provider">
      <legend class="input-label">{{ t('keys.groupTypeLabel') }}</legend>
      <div class="grid grid-cols-4 gap-1 rounded-xl bg-gray-100 p-1 dark:bg-dark-700">
        <label v-for="type in GROUP_MODEL_TYPES" :key="type" class="relative min-w-0">
          <input
            type="radio"
            :name="`${idPrefix}-type`"
            :value="type"
            :checked="activeType === type"
            :disabled="!availableTypes.has(type)"
            class="peer sr-only"
            @change="selectType(type)"
          />
          <span class="block cursor-pointer rounded-lg px-1 py-2 text-center text-xs font-medium text-gray-600 transition-colors hover:text-gray-900 peer-checked:bg-white peer-checked:text-primary-700 peer-checked:shadow-sm peer-focus-visible:ring-2 peer-focus-visible:ring-primary-500 peer-disabled:cursor-not-allowed peer-disabled:opacity-40 dark:text-gray-300 dark:hover:text-white dark:peer-checked:bg-dark-600 dark:peer-checked:text-primary-300 sm:px-2 sm:text-sm">
            {{ t(`modelPlaza.types.${type}`) }}
          </span>
        </label>
      </div>
    </fieldset>

    <p v-if="!activeType" class="text-sm text-gray-500 dark:text-gray-400" role="status">
      {{ t('common.noGroupsAvailable') }}
    </p>

    <div>
      <label class="input-label" :for="`${idPrefix}-platform`">{{ t('keys.groupPlatformLabel') }}</label>
      <Select
        :id="`${idPrefix}-platform`"
        :aria-label="t('keys.groupPlatformLabel')"
        :model-value="activePlatform"
        :options="platformOptions"
        :placeholder="t('keys.selectGroupPlatform')"
        :disabled="!activeType"
        searchable="auto"
        @update:model-value="selectPlatform"
      >
        <template #selected="{ option }">
          <span v-if="option" class="flex min-w-0 items-center gap-2">
            <PlatformIcon :platform="String(option.value)" size="sm" class="shrink-0" />
            <span class="truncate">{{ option.label }}</span>
          </span>
          <span v-else>{{ t('keys.selectGroupPlatform') }}</span>
        </template>
        <template #option="{ option, selected }">
          <PlatformIcon :platform="String(option.value)" size="sm" class="shrink-0" />
          <span class="min-w-0 flex-1 break-words">{{ option.label }}</span>
          <Icon v-if="selected" name="check" size="sm" class="shrink-0 text-primary-500" />
        </template>
      </Select>
    </div>

    <div>
      <label class="input-label" :for="`${idPrefix}-group`">{{ t('keys.groupLabel') }}</label>
      <Select
        :id="`${idPrefix}-group`"
        :key="`${activeType}:${activePlatform}`"
        :aria-label="t('keys.groupLabel')"
        :model-value="modelValue"
        :options="groupOptions"
        :placeholder="t('keys.selectGroup')"
        :disabled="!activePlatform"
        :empty-text="t('keys.noGroupFound')"
        :searchable="true"
        :search-placeholder="t('keys.searchGroup')"
        data-tour="key-form-group"
        @update:model-value="selectGroup"
      >
        <template #selected="{ option }">
          <GroupBadge v-if="option" v-bind="option.badge as GroupBadgeProps" />
          <span v-else>{{ t('keys.selectGroup') }}</span>
        </template>
        <template #option="{ option, selected }">
          <GroupOptionItem
            v-bind="option.badge as GroupBadgeProps"
            :description="option.description"
            :selected="selected"
          />
        </template>
      </Select>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupBadge from '@/components/common/GroupBadge.vue'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { comparePlazaGroups, orderPlazaPlatforms, plazaPlatformKey } from '@/components/modelPlaza/plazaPlatform'
import { GROUP_MODEL_TYPES, type Group, type GroupModelType } from '@/types'
import { customDisplayPlatform } from '@/utils/groupDisplayPlatforms'
import { platformLabel } from '@/utils/platformColors'

const props = defineProps<{
  modelValue: number | null
  groups: Group[]
  userRates: Record<number, number>
  idPrefix: string
  immediate?: boolean
}>()
const emit = defineEmits<{ 'update:modelValue': [value: number | null] }>()
const { t } = useI18n()

const chosenType = ref<GroupModelType | null>(null)
const chosenPlatform = ref<string | null>(null)
const modelType = (group: Group) => group.model_type ?? 'text'
const platformKey = (group: Group) =>
  group.display_category === 'domestic' || group.display_category === 'other'
    ? group.display_category
    : plazaPlatformKey(group)

const groupsById = computed(() => new Map(props.groups.map(group => [group.id, group])))
const availableTypes = computed(() => new Set(props.groups.map(modelType)))
const activeType = computed(() => chosenType.value && availableTypes.value.has(chosenType.value)
  ? chosenType.value
  : GROUP_MODEL_TYPES.find(type => availableTypes.value.has(type)) ?? null)
const groupsOfType = computed(() => props.groups.filter(group => modelType(group) === activeType.value))
const platformOptions = computed(() => orderPlazaPlatforms(groupsOfType.value.map(group => {
  const platform = platformKey(group)
  const platformLabelText = customDisplayPlatform(group.display_category)?.label ??
    (platform === 'domestic' || platform === 'other' ? t(`keys.providers.${platform}`) : platformLabel(platform))
  return { platform, platformLabel: platformLabelText }
})))
const activePlatform = computed(() => platformOptions.value.some(option => option.value === chosenPlatform.value)
  ? chosenPlatform.value
  : platformOptions.value.length === 1 ? platformOptions.value[0].value : null)
const groupOptions = computed(() => groupsOfType.value
  .filter(group => platformKey(group) === activePlatform.value)
  .map(group => ({
    name: group.name,
    rate: props.userRates[group.id] ?? group.rate_multiplier,
    value: group.id,
    label: group.name,
    description: group.description ?? undefined,
    badge: {
      name: group.name,
      platform: group.platform,
      subscriptionType: group.subscription_type,
      rateMultiplier: group.rate_multiplier,
      userRateMultiplier: props.userRates[group.id] ?? null,
      peakRateEnabled: group.peak_rate_enabled,
      peakStart: group.peak_start,
      peakEnd: group.peak_end,
      peakRateMultiplier: group.peak_rate_multiplier
    }
  })).sort(comparePlazaGroups))
type GroupBadgeProps = (typeof groupOptions.value)[number]['badge']

watch(() => props.modelValue === null ? undefined : groupsById.value.get(props.modelValue), (group) => {
  if (!group) return
  chosenType.value = modelType(group)
  chosenPlatform.value = platformKey(group)
}, { immediate: true })

function selectType(type: GroupModelType) {
  if (type === activeType.value) return
  chosenType.value = type
  chosenPlatform.value = null
  if (!props.immediate) emit('update:modelValue', null)
}

function selectPlatform(value: unknown) {
  if (typeof value !== 'string' || value === activePlatform.value) return
  chosenPlatform.value = value
  if (!props.immediate) emit('update:modelValue', null)
}

function selectGroup(value: unknown) {
  if (typeof value === 'number' && groupOptions.value.some(option => option.value === value)) {
    emit('update:modelValue', value)
  }
}

</script>
