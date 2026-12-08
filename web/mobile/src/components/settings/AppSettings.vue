<script setup lang="ts">
import AppLockSettings from '../app-lock/AppLockSettings.vue'
import PushSettings from './PushSettings.vue'
import CacheSettings from './CacheSettings.vue'

// Settings cards of the mobile app (shell.settingsCard), each one an item of the Settings grid: the lock, and the
// update notifications when OneSignal is set up, the cache.
</script>

<template>
  <AppLockSettings />
  <PushSettings />
  <CacheSettings />
</template>
