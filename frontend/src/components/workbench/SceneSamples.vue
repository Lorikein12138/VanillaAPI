<template>
  <div class="wb-scenes" :aria-label="t('workbench.samples')" role="group">
    <button v-for="(scene, index) in scenes" :key="scene" class="wb-scene" :data-scene="scene" @click="choose(index + 1)">
      <svg aria-hidden="true" viewBox="0 0 220 142" fill="none" preserveAspectRatio="xMidYMid slice">
        <g v-if="scene === 'cup'">
          <path fill="#dcc2a1" d="M0 0h220v142H0z" />
          <path fill="#688877" d="M0 0h75v93H0z" />
          <path fill="#acb493" d="M18 0h43v65H18z" />
          <path fill="#e7c8a4" d="M0 20h70v5H0z" />
          <path d="M0 84 220 65v78H0z" fill="#fff1cf" />
          <path d="m11 86 160-13 49 34v35H96z" fill="#d4ac89" />
          <path d="M0 90 175 0h45L65 88z" fill="#ffdda2" opacity=".55" />
          <ellipse cx="132" cy="100" rx="55" ry="12" fill="#9f643c" opacity=".5" />
          <path d="M132 63c40-20 40 32-4 28" stroke="#ffefca" stroke-width="8" />
          <path d="M68 54q2 52 34 52t34-52z" fill="#e1a169" />
          <path d="M68 54q2 52 34 52v-50z" fill="#ffd794" />
          <ellipse cx="102" cy="54" rx="34" ry="11" fill="#fff0c5" />
          <ellipse cx="102" cy="56" rx="30" ry="8" fill="#8e4929" />
          <path d="M88 46q8-9 1-18t4-20m14 36q-7-8 0-15t-3-13" stroke="#fff9d8" stroke-width="3" stroke-linecap="round" />
          <path d="M170 0q-4 37 50 49m-20-49q-22 37-37 36" stroke="#587258" stroke-width="2" />
          <path d="M167 7q-24-9-38 17 27 2 38-17m20 25q-23 3-23 27 24-6 23-27m11-20q21-1 23 21-23-5-23-21" fill="#587258" />
        </g>
        <g v-else-if="scene === 'mountain'">
          <path fill="#f5ddb8" d="M0 0h220v142H0z" />
          <circle cx="142" cy="45" r="25" fill="#d7603e" />
          <path d="m0 61 34-19 22 5 31-19 65 46 43-24 25 13v79H0z" fill="#97aa8e" />
          <path d="m0 60 32-22 40 36 34-26 42 29 33-10 39-27v102H0z" fill="#598975" />
          <path d="M0 74 26 60l39 22 26-1 25 17 38-10 32-22 34-8v84H0z" fill="#296057" />
          <path d="M0 79q39 0 98 27 69-2 122-30v66H0z" fill="#1e4843" />
          <path d="M117 100q-68 2-14 16t53 26H72q39-13 21-20t24-22" fill="#dfd6aa" />
          <path d="M44 23q8 0 13 6 1-7 10-9m-4 13q5-1 8 3 1-5 6-5" stroke="#3a524b" stroke-width="1.7" />
        </g>
        <g v-else-if="scene === 'harbor'">
          <path fill="#4e6280" d="M0 0h220v142H0z" />
          <circle cx="42" cy="37" r="17" fill="#fee1a2" />
          <path d="M0 72q38-9 85 0t135-4v74H0z" fill="#2b5063" />
          <path d="M0 93h72m-40 7h50m-57-12h36m28 25h44m-23-24h46" stroke="#dfa677" stroke-width="2" />
          <path d="m0 142 68-20 34-34 46-7 27-16 45 3v74z" fill="#17394a" />
          <path d="m142 25 13 1 9 64h-31z" fill="#ffdda4" />
          <path d="M140 47h18l2 14h-22zM136 75h26l2 15h-31z" fill="#d26546" />
          <path d="M134 33h29m-13-24v11" stroke="#293643" stroke-width="4" />
          <path d="M135 22h28l-14-9z" fill="#283d4b" />
          <path d="M141 23h15v8h-15z" fill="#ffe886" />
          <path d="m143 24-127 25 13 19 114-38" fill="#ffea9b" opacity=".35" />
          <path d="m81 77 12-21v21zm15 0V64l8 13z" fill="#fff0d6" />
          <path d="M76 79h31l-6 5H82z" fill="#c07756" />
        </g>
        <g v-else>
          <path fill="#7b8e9a" d="M0 0h220v142H0z" />
          <path d="M0 0h44l17 16v64H0zm145 31 75-26v74h-75z" fill="#4c6272" />
          <path d="M0 79h220v63H0z" fill="#8b8f86" />
          <path d="m63 0-9 77h7L76 0zm121 0-9 77h7l15-77z" fill="#203e4b" />
          <path d="M0 0h220v10L0 29z" fill="#213c47" />
          <path d="M0 65h220v9H0zM30 38h15v16H30zm149 1h24v19h-24z" fill="#e6a563" />
          <path d="M35 83h38l-36 59H0zm125 0h37l23 59h-26z" fill="#d1a372" />
          <g v-if="scene === 'bike'" stroke="#1d3134" stroke-width="3">
            <circle cx="87" cy="84" r="20" /><circle cx="153" cy="84" r="20" />
            <path d="m87 84 23-29 9 29zm32 0 19-31-28 2m43 29-19-42h14m-38 13-3-8h-10" />
          </g>
          <g v-else>
            <path d="M76 74V47q0-11 12-11h32q14 0 14 10v28z" fill="#d3ddd9" />
            <path d="M82 43h46v16H82z" fill="#2a4855" />
            <circle cx="89" cy="66" r="3" fill="#f4cc94" /><circle cx="120" cy="66" r="3" fill="#f4cc94" />
            <path v-for="i in 16" :key="i" :d="'M' + i*15 + ' 18l-31 69'" stroke="#d4e8ed" opacity=".48" />
          </g>
        </g>
      </svg>
      <span>{{ t('workbench.example.' + operation + (index + 1)) }}</span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useWorkbench } from './useWorkbench'

const props = defineProps<{ operation: string }>()
const s = useWorkbench()
const { t } = useI18n()
const scenes = computed(() => props.operation === 'audio' ? ['station', 'cup', 'harbor']
  : props.operation === 'video' ? ['cup', 'bike', 'harbor'] : ['cup', 'mountain', 'harbor'])
function choose(index: number) {
  s.input.prompt = t('workbench.sample.' + props.operation + index)
  document.getElementById('studio-prompt')?.focus()
}
</script>
