<script setup lang="ts">
// The snow that fell, piled at the end of the page: drawn once, over the whole width, a little over the bottom margin of the
// content. It lets every click through.
</script>

<template>
  <div class="fm-drift" aria-hidden="true" />
</template>

<style scoped>
/*
 * The drift is --h tall; on a phone, the navigation bar covers the bottom of the page (--fm-bottom-inset), so the snow goes on
 * under it: the same colour as the bottom of the drawing fills what is below. The box-shadow carries it further down: it is
 * painted with the page, so that the bounce of the scroll past the end (iOS) shows snow, and it adds no height to scroll (a
 * shadow is not part of the scrollable area). Spread and offset are the same, so its top is where the solid part starts.
 */
.fm-drift {
  --h: clamp(84px, 11vw, 132px);
  position: relative;
  height: calc(var(--h) + var(--fm-bottom-inset, 0px));
  margin-top: -2.25rem;
  box-shadow: 0 calc(50vh + var(--h) - 2px) 0 50vh #c9dcf0;
  pointer-events: none;
  background:
    url('./drift.svg') center top / 100% var(--h) no-repeat,
    linear-gradient(#c9dcf0, #c9dcf0) center bottom / 100% calc(100% - var(--h) + 2px) no-repeat;
}
/* On a light page the snow needs a soft shadow to stand out from the white */
:global(html:not(.dark)) .fm-drift {
  filter: drop-shadow(0 -1px 1.2px rgb(60 90 140 / 0.4));
}
</style>
