<script setup lang="ts">
import { computed } from 'vue'
import cli from '../../assets/logos/cli.svg'
import servers from '../../assets/logos/servers.svg'
import { themedLogo } from '../../themes/engine'

// The project's own illustrations, drawn where a generic icon stood: `cli` (the terminal and its wrench: the CLI, the
// daemon) and `servers` (the rack: the machines and instances managed). In colour, whatever the light or dark theme (an
// active seasonal theme may dress them, themes/); the size is up to the caller (`size-5`).
const props = defineProps<{ name: 'cli' | 'servers' }>()
const SRC = { cli, servers }
// The logo of the active seasonal theme (themes/), when it has one
const src = computed(() => themedLogo(props.name, SRC[props.name]))
</script>

<template>
  <img :src="src" alt="" aria-hidden="true" class="shrink-0 select-none object-contain">
</template>
