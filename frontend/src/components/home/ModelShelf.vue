<template>
  <section v-if="models.length" class="catalog">
    <div class="heading">
      <div>
        <h2>{{ t('home.entry.catalog') }}</h2>
        <p>{{ t('home.entry.inventory', { count: models.length, groups: groupCount }) }}</p>
      </div>
      <router-link to="/model-plaza">{{ t('home.entry.prices') }} →</router-link>
    </div>
    <div class="filters" role="group" :aria-label="t('home.entry.catalog')">
      <button v-for="tab in tabs" :key="tab" :aria-pressed="tab === selected" @click="selected = tab">
        {{ tab === 'all' ? t('home.entry.all') : tab }}
        <small>{{ count(tab) }}</small>
      </button>
    </div>
    <div :key="selected" class="cards">
      <router-link v-for="item in visible" :key="item.id" :to="{path:'/model-plaza', query:{model:item.id}}">
        <span class="logo" :style="{color:item.color}"><PlatformIcon :platform="item.platform" size="lg" /></span>
        <span class="min-w-0" :title="item.id"><strong>{{ item.label }}</strong><small>{{ item.id }}</small></span>
        <span class="groups">{{ t('home.entry.groups', {n:item.groups.size}) }}</span>
      </router-link>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { getModelPlaza } from '@/api/modelPlaza'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import type { GroupPlatform } from '@/types'

const { t } = useI18n()
const emit = defineEmits<{ loaded: [names:string[]] }>()
const families = [
  ['Claude','anthropic','#cf7050'], ['GPT','openai','inherit'], ['Gemini','gemini','#5686cb'],
  ['DeepSeek','deepseek','#5275e8'], ['GLM','zhipu','#6388de'], ['Kimi','kimi','inherit'],
  ['MiniMax','minimax','#dd5172'], ['Grok','grok','inherit']
] as const
interface Model {
  id: string
  label: string
  family: string
  platform: GroupPlatform
  color: string
  groups: Set<number>
}
const models = shallowRef<Model[]>([])
const groupCount = ref(0)
const selected = ref('all')
const tabs = computed(() => ['all', ...new Set(models.value.map(m => m.family))])
const count = (tab: string) => tab === 'all' ? Math.min(6,tabs.value.length-1) : models.value.filter(m => m.family === tab).length
const visible = computed(() => selected.value === 'all'
  ? models.value.filter((m,i,list) => list.findIndex(other => other.family === m.family) === i).slice(0,6)
  : models.value.filter(m => m.family === selected.value))

const controller = new AbortController()
onUnmounted(() => controller.abort())
onMounted(async () => {
  try {
    const { groups } = await getModelPlaza({signal: controller.signal})
    const items = new Map<string, Model>()
    for (const group of groups) {
      for (const {name} of group.models ?? []) {
        const id = name.trim()
        if (!id) continue
        if (!items.has(id)) {
          const match = families.find(([family]) => id.toLowerCase().startsWith(family.toLowerCase() + '-'))
          const family = match?.[0] ?? (id.split('-')[0] || id).toUpperCase()
          const label = id.replace(/^(claude|gpt|gemini|deepseek|glm|kimi|minimax|grok)-/i, '')
            .replace(/(\d)-(\d)(?=-|$)/g, '$1.$2').split('-').map(word => word[0]?.toUpperCase() + word.slice(1)).join(' ')
          items.set(id, {id, family, label: match ? family + ' ' + label : id,
            platform: match?.[1] ?? group.platform as GroupPlatform, color: match?.[2] ?? 'inherit', groups: new Set()})
        }
        items.get(id)?.groups.add(group.id)
      }
    }
    const promoted = new Set(['claude-opus-5-5','gpt-6.2-sol','gemini-4-neon','deepseek-v4.1-flash','glm-5.4','kimi-k3.1-pro'])
    const rank = (item: Model) => {
      const i = families.findIndex(([family]) => item.family === family)
      return i < 0 ? families.length : i
    }
    groupCount.value = groups.filter(g => g.models?.length).length
    models.value = [...items.values()].sort((a,b) => rank(a)-rank(b) || Number(promoted.has(b.id))-Number(promoted.has(a.id)) || b.id.localeCompare(a.id,'en',{numeric:true}))
    emit('loaded', models.value.map(model => model.id))
  } catch {
    // The public catalog is optional. Keep the rest of the homepage available.
  }
})
</script>

<style scoped>
.catalog {
  padding: 64px 0 48px;
}

.heading, .filters, .cards a, .filters button {
  display: flex;
  align-items: center;
  gap: 12px;
}

.heading {
  justify-content: space-between;
  flex-wrap: wrap;
}

.heading a {
  color: var(--accent);
}

.filters {
  overflow: auto;
  margin: 28px 0 22px;
  border-bottom: 1px solid var(--rule);
  gap: 22px;
}

.filters button {
  white-space: nowrap;
  border-bottom: 2px solid transparent;
  padding: 12px 2px;
  gap: 7px;
}

.filters button[aria-pressed=true] {
  color: var(--accent);
  border-color: currentColor;
}

.cards {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

.cards a {
  min-width: 0;
  padding: 19px 16px;
  border: 1px solid var(--rule);
  background: var(--sheet);
  border-radius: 12px;
  transition: transform .2s, border-color .2s;
}

.cards a:hover {
  transform: translateY(-3px);
  border-color: var(--accent);
}

.logo {
  background: var(--paper);
  padding: 10px;
  border: 1px solid var(--rule);
  border-radius: 10px;
}

small, strong {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

small, .groups {
  font-size: 13px;
  opacity: .72;
}

.groups {
  margin-left: auto;
  white-space: nowrap;
}

@media (max-width:1100px) {
  .cards {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

}

@media (max-width:720px) {
  .cards {
    grid-template-columns: minmax(0, 1fr);
    gap: 9px;
  }

  .catalog {
    padding: 36px 0;
  }

  .cards a {
    padding: 13px 10px;
    gap: 9px;
  }

  .logo {
    padding: 6px;
  }

}

@media (prefers-reduced-motion:reduce) {
  .cards a:hover {
    transform: none;
  }

}
</style>
