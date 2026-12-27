<template>
  <svg class="wb-art" aria-hidden="true" viewBox="0 0 120 90" fill="none">
    <g v-if="kind === 'text'" transform="rotate(-12 60 45)">
      <rect x="23" y="7" width="61" height="79" rx="7" fill="#ad543d" />
      <rect x="27" y="5" width="60" height="76" rx="6" fill="#ffefd7" />
      <path d="M37 22h31m-31 8h39m-39 9h34m-34 9h21m-21 18h14" stroke="#bd7957" stroke-width="2.4" stroke-linecap="round" />
      <path d="m54 63 11-3 40-29-6-8-40 29z" fill="#356756" />
      <path d="m54 63 11-3-6-8z" fill="#eba03f" />
      <path d="m99 23 4-3a5 5 0 0 1 6 8l-4 3z" fill="#e48364" />
    </g>
    <g v-if="kind === 'image'" transform="rotate(10 60 45)">
      <rect x="22" y="5" width="80" height="75" rx="6" fill="#fdf1d7" />
      <rect x="28" y="11" width="68" height="55" rx="3" fill="#86b8ad" />
      <circle cx="73" cy="26" r="10" fill="#ffda71" />
      <path d="m28 47 22-21 22 25 11-11 13 12v14H28z" fill="#3f796d" />
      <path d="M28 58q14-16 34-5 15 6 34-4v17H28z" fill="#244d49" />
      <path d="M49 66q6-10 19-9 16 0 21-6-6 8-20 10-7 1-9 5" fill="#f9e6ad" />
    </g>
    <g v-if="kind === 'audio'" transform="rotate(-9 60 45)">
      <circle cx="57" cy="45" r="40" fill="#485466" />
      <circle cx="57" cy="45" r="33" stroke="#65738a" stroke-width="5" />
      <circle cx="57" cy="45" r="24" stroke="#8492a5" />
      <circle cx="57" cy="45" r="15" fill="#e6a252" />
      <circle cx="57" cy="45" r="4" fill="#f9ebda" />
      <path d="M98 16v29L80 66" stroke="#fff0d4" stroke-width="5" stroke-linejoin="round" />
      <path d="m85 60-11 12" stroke="#d06b4c" stroke-width="9" stroke-linecap="round" />
    </g>
    <g v-if="kind === 'video'" transform="rotate(-6 60 45)">
      <rect x="19" y="26" width="85" height="54" rx="6" fill="#864940" />
      <path d="M19 27h85v13H19z" fill="#fff0dc" />
      <path d="m24 40 10-13h13L37 40zm27 0 10-13h13L64 40zm27 0 10-13h13L91 40z" fill="#643f40" />
      <g transform="rotate(-11 19 26)">
        <rect x="19" y="13" width="85" height="13" rx="2" fill="#fff0dc" />
        <path d="m24 13 10 13h13L37 13zm27 0 10 13h13L64 13zm27 0 10 13h13L91 13z" fill="#643f40" />
      </g>
      <path d="M55 48v23l19-12z" fill="#ffd591" />
    </g>
  </svg>
</template>

<script setup lang="ts">
import type { Kind } from '@/api/workbench'
defineProps<{ kind: Kind }>()
</script>
