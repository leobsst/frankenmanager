<script setup lang="ts">
// Tiny snowflakes drifting down, slowly, behind the pages: they turn and sway on the way, show through the gaps between the
// cards, and never above the content or in the way of a click. The flakes are always the same ones (a fixed seed), so a
// render never reshuffles them; with "reduce animations" (the setting, or the system's) they stand still.
const FLAKES = 26
let seed = 11
const random = () => {
  seed = (seed * 16807) % 2147483647
  return (seed - 1) / 2147483646
}
const flakes = Array.from({ length: FLAKES }, () => ({
  left: `${(random() * 100).toFixed(1)}%`,
  size: `${(9 + random() * 9).toFixed(0)}px`,
  fall: `${(38 + random() * 40).toFixed(0)}s`,
  delay: `${(-random() * 78).toFixed(0)}s`,
  spin: `${(16 + random() * 20).toFixed(0)}s`,
  drift: `${((random() - 0.5) * 70).toFixed(0)}px`,
  opacity: (0.4 + random() * 0.4).toFixed(2),
  // Where the flake stands when it does not move
  rest: `${(random() * 100).toFixed(0)}vh`,
}))
</script>

<template>
  <div class="fm-flakes" aria-hidden="true">
    <svg class="fm-flakes-defs" width="0" height="0" focusable="false">
      <defs>
        <!-- A flake: six arms with two small branches each -->
        <g id="fm-flake" fill="none" stroke="currentColor" stroke-width="1" stroke-linecap="round" stroke-linejoin="round">
          <path id="fm-flake-arm" d="M0 0V-7M0-4-2-6M0-4 2-6" />
          <use href="#fm-flake-arm" transform="rotate(60)" />
          <use href="#fm-flake-arm" transform="rotate(120)" />
          <use href="#fm-flake-arm" transform="rotate(180)" />
          <use href="#fm-flake-arm" transform="rotate(240)" />
          <use href="#fm-flake-arm" transform="rotate(300)" />
        </g>
      </defs>
    </svg>
    <span
      v-for="(f, i) in flakes" :key="i" class="fm-flake"
      :style="{ left: f.left, width: f.size, height: f.size, opacity: f.opacity, animationDuration: f.fall, animationDelay: f.delay, '--drift': f.drift, '--rest': f.rest }"
    >
      <svg viewBox="-8 -8 16 16" :style="{ animationDuration: f.spin }"><use href="#fm-flake" /></svg>
    </span>
  </div>
</template>

<style scoped>
/* Behind the content: below everything that is in the page, above the background colour */
.fm-flakes {
  position: fixed;
  inset: 0;
  z-index: -1;
  overflow: hidden;
  pointer-events: none;
  color: #6f95c9;
}
:global(html.dark) .fm-flakes {
  color: #c4daff;
}
.fm-flakes-defs {
  position: absolute;
}
.fm-flake {
  position: absolute;
  top: 0;
  animation: fm-flake-fall linear infinite;
  will-change: transform;
}
.fm-flake svg {
  display: block;
  width: 100%;
  height: 100%;
  animation: fm-flake-spin linear infinite;
}
/* Down the page, swaying: the middle of the way goes the other side of the drift */
@keyframes fm-flake-fall {
  from { transform: translate3d(0, -6vh, 0); }
  50% { transform: translate3d(calc(var(--drift) * -0.7), 50vh, 0); }
  to { transform: translate3d(var(--drift), 106vh, 0); }
}
@keyframes fm-flake-spin {
  to { transform: rotate(360deg); }
}
@media (prefers-reduced-motion: reduce) {
  .fm-flake, .fm-flake svg { animation: none; }
  .fm-flake { transform: translate3d(0, var(--rest), 0); }
}
:global(html.reduce-motion) .fm-flake,
:global(html.reduce-motion) .fm-flake svg {
  animation: none;
}
:global(html.reduce-motion) .fm-flake {
  transform: translate3d(0, var(--rest), 0);
}
</style>
