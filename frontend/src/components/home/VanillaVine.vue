<template>
  <svg viewBox="0 0 480 476" aria-hidden="true" fill="none" stroke-linejoin="round" stroke-linecap="round">
    <defs>
      <linearGradient :id="ivory" x2="0" y2="1">
        <stop stop-color="#fffdf1" />
        <stop offset=".66" stop-color="#ffefc6" />
        <stop offset="1" stop-color="#eab975" />
      </linearGradient>
      <g :id="petal">
        <path d="M0 4C-26-17-38-52-20-83Q-7-103-2-113C18-103 30-78 28-53C26-25 12-15 0 4Z"
          :fill="'url(#'+ivory+')'" stroke="#694c37" stroke-width="1.9" />
        <path d="M0-4Q-9-44 0-97M-6-16Q-21-48-13-73M5-13Q20-50 12-81" stroke="#b78248" stroke-width="1.1" />
      </g>
    </defs>

    <circle class="sun" cx="227" cy="142" r="105" fill="#d97753" />
    <g class="ink" stroke-width="5">
      <path class="vine" pathLength="1" d="M208 449C199 391 249 367 235 307S203 241 250 208Q294 179 308 129"/>
      <path class="vine branch" pathLength="1" d="M233 359Q206 345 189 314M233 300Q257 275 284 267M222 247Q208 226 192 208"/>
    </g>

    <g class="leaf lower">
      <path d="M211 346C143 375 121 292 45 298C112 244 184 261 211 346Z" fill="var(--pine)"/>
      <path d="M210 345Q131 274 52 296M162 310Q137 284 111 278M175 318Q141 320 118 310M136 300Q109 303 95 298"/>
    </g>
    <g class="leaf right">
      <path d="M254 283C282 178 373 237 445 192C410 266 313 304 254 283Z" fill="var(--sage)" />
      <path d="M255 282C310 225 361 265 438 198M287 259Q322 237 350 234M314 252Q355 255 388 236M268 270Q292 241 313 235"/>
    </g>
    <g class="leaf upper">
      <path d="M219 241C163 233 139 220 119 160Q106 117 68 105C174 96 218 157 219 241Z" fill="var(--pine)"/>
      <path d="M219 241Q166 118 77 107M197 196Q183 156 153 132M186 179Q163 162 138 155M207 217Q171 191 151 182"/>
    </g>

    <g class="pods ink">
      <path d="M260 199Q329 171 338 259M310 192Q361 187 369 249" stroke-width="3"/>
      <path d="M338 254C359 325 331 423 305 435C333 391 333 318 331 266ZM367 242C389 271 394 360 368 392C384 344 362 282 362 256Z" fill="var(--pine)" stroke-width="3"/>
      <path d="M338 268Q347 369 316 422M369 259Q386 324 373 372" stroke="#e8ba80" stroke-width="1.4"/>
    </g>

    <g transform="translate(308 130)">
      <g v-for="([angle, width, length], i) in petals" :key="angle" :transform="'rotate('+angle+') scale('+width+' '+length+')'">
        <use :href="'#'+petal" class="petal" :style="{ '--n': i }"/>
      </g>
      <g class="lip" stroke="#71432a" stroke-width="2">
        <path d="M-15-7C-4-22 16-13 18 2C20 19 47 35 30 46Q30 59 16 57Q5 74-7 63Q-24 68-27 54Q-45 52-37 37C-35 22-13 13-15-7Z" fill="#ffedbc"/>
        <path d="M-8 4C-6 22-32 36-29 44Q-21 42-20 51Q-9 48-7 56Q3 51 9 56Q10 48 21 49Q20 40 28 39C16 26 10 18 9 3Z" fill="#d46435" stroke="none"/>
        <path d="M-4 9Q-5 27-17 37M0 8L-3 46M4 9Q7 29 15 37" stroke-width="1.5"/>
        <path d="M-14-1C-13-20 8-20 14-6Q15-2 7-4Q1 15-9 13C-18 10-8 4-14-1Z" fill="#fff6d5"/>
      </g>
    </g>
  </svg>
</template>

<script setup lang="ts">
import { useId } from 'vue'

const ivory = useId()
const petal = useId()
const petals = [[12, .92, 1], [142, .85, .93], [221, .86, .99], [292, 1.06, 1.08], [77, 1.1, 1.04]]
</script>

<style scoped>
svg {
  --pine: #293e36;
  --sage: #6b7c58;
  max-height: min(55svh, 480px);
}
svg:where(.dark *) {
  --pine: #526b58;
  --sage: #899670;
}
.ink { stroke: var(--pine); }
.leaf { stroke: #e4d7ad; stroke-width: 1.35; }
.leaf path:first-child { stroke: var(--pine); stroke-width: 2; }
.lower { transform-origin: 211px 346px; --delay: .55s; }
.right { transform-origin: 254px 283px; --delay: .95s; }
.upper { transform-origin: 219px 241px; --delay: 1.25s; }
.pods { transform-origin: 260px 199px; --delay: 1.65s; }
.petal { transform-origin: 0 0; --delay: calc(1.95s + var(--n) * .115s); }
.lip { --delay: 2.6s; }
@media (prefers-reduced-motion: no-preference) {
  .sun { animation: dawn 1.8s ease-out backwards; }
  .vine { stroke-dasharray: 1 2; animation: grow 2s linear backwards; }
  .branch { animation-delay: .48s; animation-duration: .95s; }
  .leaf, .pods, .petal, .lip {
    animation: unfold 1.1s var(--delay) cubic-bezier(.22,.75,.2,1) backwards;
  }
}
@keyframes grow {
  from { stroke-dashoffset: 1; opacity: 0; }
  3% { opacity: 1; }
  to { stroke-dashoffset: 0; }
}
@keyframes unfold {
  from { transform: rotate(9deg) scale(.01); opacity: 0; }
  25% { opacity: 1; }
}
@keyframes dawn { from { transform: translateY(36px); opacity: 0; } }
</style>
