<script setup lang="ts">
import { sidebarCollapsed, toggleSidebar } from '../composables/useSidebar'
import SidebarContent from './SidebarContent.vue'

// Tablet: 72px icon bar by default; desktop: full 228px bar by default. The last item of the menu switches between both
// (the width, and the offset of the page beside it, are animated), and the choice is remembered per breakpoint
// (useSidebar).
</script>

<template>
  <aside
    class="fixed inset-y-0 left-0 z-20 hidden flex-col overflow-hidden border-r border-default bg-default px-3 pt-[calc(1.25rem+var(--sat))] pb-(--sab) transition-[width] duration-200 ease-in-out motion-reduce:transition-none md:flex xl:pt-[calc(26px+var(--sat))]"
    :class="sidebarCollapsed ? 'w-[72px]' : 'w-[228px]'"
  >
    <SidebarContent :collapsed="sidebarCollapsed" toggleable @toggle="toggleSidebar" />
  </aside>
</template>
