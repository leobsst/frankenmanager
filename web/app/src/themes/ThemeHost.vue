<script setup lang="ts">
import { activeTheme } from './engine'

// The decorations of the theme that is on, over the whole application: mounted once, at the root of each application.
</script>

<template>
  <component :is="activeTheme.theme.decorations" v-if="activeTheme?.theme.decorations" />
</template>
