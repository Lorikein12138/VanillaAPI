<template>
  <div class="wb-stack">
    <div class="wb-between">
      <h3>{{ t('workbench.roles') }}</h3>
      <button class="wb-btn wb-choice" @click="edit()"><Icon name="plus" size="sm" />{{ t('workbench.newRole') }}</button>
    </div>
    <input id="role-search" class="wb-input" v-model.trim="query" type="search" :aria-label="t('workbench.roleSearch')" :placeholder="t('workbench.roleSearch')" />
    <div class="wb-tool-list">
      <button v-for="role in filtered" :key="role.id" class="wb-card wb-tool" :data-role="role.id"
        :aria-pressed="role.id === id" @click="edit(role)">
        <RoleAvatar :name="role.name" :avatar="role.avatar" />
        <b class="wb-break">{{ role.name }}</b>
        <small class="wb-break">{{ role.direction }}</small>
      </button>
    </div>
    <div class="wb-card wb-stack">
      <div class="wb-row">
        <RoleAvatar :name="name" :avatar="avatar" />
        <input type="file" id="role-avatar" ref="picker" accept="image/jpeg,image/png,image/webp" hidden @change="upload" />
        <button class="wb-btn wb-choice" :disabled="lib.uploading" @click="picker?.click()">
          <Icon name="upload" size="sm" />{{ t('workbench.avatar') }}
        </button>
        <button v-if="avatar" class="wb-btn" @click="avatar = ''">{{ t('workbench.detach') }}</button>
        <small>{{ t('workbench.avatarHint') }}</small>
      </div>
      <label for="role-name">{{ t('workbench.roleName') }}</label>
      <input id="role-name" v-model.trim="name" maxlength="60" class="wb-input" />
      <div class="wb-between">
        <label for="role-direction">{{ t('workbench.direction') }}</label>
        <small>{{ lengthOf(direction) }} / 3000</small>
      </div>
      <textarea id="role-direction" v-model="direction" rows="5" class="wb-input" :placeholder="t('workbench.directionHint')" />
      <div class="wb-row">
        <button class="wb-btn wb-choice" data-action="save-role" :disabled="!valid || !lib.loadedDrafts || lib.saving || lib.uploading" @click="save">
          <Icon name="cloud" />{{ t('workbench.saveRole') }}
        </button>
        <button v-if="existing" class="wb-btn wb-danger" @click="deleting = true">{{ t('workbench.remove') }}</button>
      </div>
      <textarea v-model="question" class="wb-input" :aria-label="t('workbench.question')" :placeholder="t('workbench.question')" />
      <div class="wb-between">
        <small>{{ t('workbench.roleReview') }}</small>
        <button class="wb-btn wb-primary" data-action="stage-role" :disabled="!valid" @click="stage">
          {{ t('workbench.stage') }}<Icon name="arrowRight" />
        </button>
      </div>
    </div>
    <BaseDialog :show="deleting" :title="t('workbench.remove')" width="narrow" @close="deleting = false">
      <p class="wb-break">{{ name }}</p>
      <template #footer>
        <button class="btn btn-secondary" @click="deleting = false">{{ t('common.cancel') }}</button>
        <button class="btn btn-danger" :disabled="lib.saving" @click="remove">{{ t('workbench.remove') }}</button>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useWorkbench } from './useWorkbench'
import { lengthOf, validateFile } from './creation'
import RoleAvatar from './RoleAvatar.vue'

type Role = { id: string; name: string; direction: string; avatar?: string }
const { t } = useI18n()
const s = useWorkbench()
const lib = s.collection
const name = ref('')
const id = ref('')
const direction = ref('')
const avatar = ref('')
const picker = ref<HTMLInputElement>()
const question = ref('')
const deleting = ref(false)
const query = ref('')
const presets = computed<Role[]>(() => ['editor', 'critic', 'producer'].map(kind => ({
  id: 'preset-' + kind, name: t('workbench.preset.' + kind), direction: t('workbench.preset.' + kind + 'Hint')
})))
const roles = computed<Role[]>(() => {
  const records = lib.drafts.roles?.data.items
  if (!Array.isArray(records)) return []
  return records.filter(item => typeof item?.id === 'string' && typeof item.name === 'string' && typeof item.direction === 'string')
})
const existing = computed(() => roles.value.some(role => role.id === id.value))
const filtered = computed(() => [...roles.value, ...presets.value].filter(role =>
  (role.name + ' ' + role.direction).toLowerCase().includes(query.value.toLowerCase())))
const valid = computed(() => !!name.value && !!direction.value.trim() && lengthOf(direction.value) <= 3000)
function edit(role?: Role) {
  id.value = role?.id ?? ''
  name.value = role?.name ?? ''
  direction.value = role?.direction ?? ''
  avatar.value = typeof role?.avatar === 'string' ? role.avatar : ''
}
async function upload() {
  const file = picker.value?.files?.[0]
  if (!picker.value || !file) return
  picker.value.value = ''
  if (file.size > 2 * 1024 * 1024 || !validateFile(file, 'image')) return s.report('invalidFile')
  const owner = id.value
  const result = await lib.upload(file)
  if (result && id.value === owner) avatar.value = result.id
}
async function save() {
  const role = { id: existing.value ? id.value : crypto.randomUUID(), name: name.value, direction: direction.value.trim(), avatar: avatar.value }
  const items = [role, ...roles.value.filter(r => r.id !== id.value)]
  if (await s.save('roles', { items })) edit(role)
}
async function remove() {
  deleting.value = false
  if (await s.save('roles', { items: roles.value.filter(r => r.id !== id.value) })) edit()
}
function stage() {
  const prompt = [name.value, direction.value.trim(), question.value.trim()].filter(Boolean).join('\n\n')
  s.stage({ kind: 'text', prompt })
}
</script>
