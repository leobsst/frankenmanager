<script setup lang="ts">
import cli from '../assets/logos/cli.svg'
import servers from '../assets/logos/servers.svg'

// The project's own illustrations, drawn where a generic icon stood: `cli` (the terminal and its wrench: the CLI, the
// daemon) and `servers` (the rack: the machines and instances managed). In colour, whatever the theme; the size is up to
// the caller (`size-5`).
defineProps<{ name: 'cli' | 'servers' }>()
const SRC = { cli, servers }
</script>

<template>
  <img :src="SRC[name]" alt="" aria-hidden="true" class="shrink-0 select-none object-contain">
</template>
