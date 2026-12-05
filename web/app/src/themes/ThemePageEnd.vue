<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { activeTheme } from './engine'

// The end of the page of the active theme (`pageEnd`), after the content of the dashboard pages: mounted in the layout, in
// the scrolling container, after <main>. The instance list and the settings of the app are outside that layout.
const route = useRoute()
const end = computed(() => {
  const pageEnd = activeTheme.value?.theme.pageEnd
  return pageEnd && !(pageEnd.except ?? []).includes(String(route.name)) ? pageEnd.component : null
})
</script>

<template>
  <component :is="end" v-if="end" />
</template>
