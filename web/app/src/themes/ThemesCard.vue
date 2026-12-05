<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { draftPrefs as draft } from '../composables/usePrefs'
import { toast } from '../composables/useFm'
import { shell } from '../lib/shell'
import { MAX_CUSTOM_THEMES, parseTheme, THEME_TEMPLATE, ThemeFileError } from './custom'
import { activeTheme, addCustomTheme, availableThemes, customThemes, removeCustomTheme, themeDescription, themeName, themePalettes } from './engine'
import type { Theme } from './types'

// Settings: the theme of the dashboard, picked in a list: Automatic (the theme of the moment, if any), the default look, the
// built-in themes that are offered today and the ones imported by the owner (a JSON file of colours). Part of the
// preferences being edited (saved with the others, previewed live).
const { t } = useI18n()

const builtIn = computed(() => availableThemes.value.filter((x) => !x.custom))
const selectItems = computed(() => {
  const item = (x: Theme) => ({ label: themeName(x), value: x.id, icon: x.icon ?? 'i-lucide-palette' })
  const groups: { type?: 'label'; label: string; value?: string; icon?: string }[][] = [
    [{ label: t('themes.auto'), value: 'auto', icon: 'i-lucide-wand-sparkles' }, { label: t('themes.none'), value: 'none', icon: 'i-lucide-circle-slash' }],
  ]
  if (builtIn.value.length) groups.push([{ type: 'label', label: t('themes.builtIn') }, ...builtIn.value.map(item)])
  if (customThemes.value.length) groups.push([{ type: 'label', label: t('themes.yours') }, ...customThemes.value.map(item)])
  return groups
})

// What is being edited follows too: a theme that is no longer offered goes back to Automatic
watch(availableThemes, (themes) => {
  const id = draft.value.appTheme
  if (id !== 'auto' && id !== 'none' && !themes.some((x) => x.id === id)) draft.value.appTheme = 'auto'
}, { immediate: true })

/** The theme chosen in the list, null for Automatic and the default look. */
const chosen = computed(() => availableThemes.value.find((x) => x.id === draft.value.appTheme) ?? null)
const description = computed(() => {
  if (draft.value.appTheme === 'none') return t('themes.noneHelp')
  if (chosen.value) return chosen.value.custom ? t('themes.customHelp') : themeDescription(chosen.value)
  // Automatic (also what a theme no longer offered falls back to)
  const now = activeTheme.value?.automatic ? themeName(activeTheme.value.theme) : t('themes.autoNone')
  return t('themes.autoHelp', { now })
})
const palettes = computed(() => (chosen.value ? themePalettes(chosen.value) : null))
const swatches = (p: { primary?: string; accent?: string; tint?: string }) => [p.primary, p.accent, p.tint].filter((c): c is string => !!c)

// Import
const file = ref<HTMLInputElement>()
async function onFile(e: Event) {
  const input = e.target as HTMLInputElement
  const picked = input.files?.[0]
  input.value = ''
  if (!picked) return
  try {
    if (picked.size > 20_000) throw new ThemeFileError('tooBig')
    const theme = addCustomTheme(parseTheme(await picked.text()))
    draft.value.appTheme = theme.id
    toast('success', t('themes.imported'), themeName(theme))
  } catch (err) {
    const detail = err instanceof ThemeFileError ? t(`themes.errors.${err.key}`, { detail: err.detail ?? '' }) : err instanceof Error && err.message === 'tooMany' ? t('themes.errors.tooMany', { n: MAX_CUSTOM_THEMES }) : String(err)
    toast('error', t('themes.importFailed'), detail)
  }
}
async function downloadTemplate() {
  const name = 'frankenmanager-theme.json'
  if (shell.saveText) {
    try { await shell.saveText(name, THEME_TEMPLATE) } catch (err) { toast('error', t('themes.importFailed'), err instanceof Error ? err.message : String(err)) }
    return
  }
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([THEME_TEMPLATE], { type: 'application/json' }))
  a.download = name
  a.click()
}
function remove(theme: Theme) {
  if (draft.value.appTheme === theme.id) draft.value.appTheme = 'auto'
  removeCustomTheme(theme.id)
}
</script>

<template>
  <UCard :ui="{ body: 'p-5 sm:p-5' }">
    <h2 class="text-[17px] font-semibold text-highlighted">{{ t('themes.title') }}</h2>
    <p class="mt-1.5 text-xs text-muted">{{ t('themes.help') }}</p>

    <UFormField :label="t('themes.label')" class="mt-4">
      <USelect
        :model-value="chosen?.id ?? (draft.appTheme === 'none' ? 'none' : 'auto')" :items="selectItems" size="lg" class="w-full"
        @update:model-value="draft.appTheme = String($event)"
      />
    </UFormField>
    <p class="mt-2.5 text-[11px] text-muted">{{ description }}</p>
    <div v-if="palettes" class="mt-3 flex gap-5">
      <div v-for="mode in (['light', 'dark'] as const)" :key="mode" class="flex items-center gap-2 text-[11px] text-muted">
        <span>{{ t(`themes.mode.${mode}`) }}</span>
        <span v-for="c in swatches(palettes[mode])" :key="c" class="size-4 rounded-full border border-default" :style="{ background: c }" />
      </div>
    </div>

    <div class="mt-5 flex flex-wrap gap-2.5">
      <UButton :label="t('themes.import')" icon="i-lucide-file-up" color="neutral" variant="outline" @click="file?.click()" />
      <UButton :label="t('themes.template')" icon="i-lucide-file-down" color="neutral" variant="ghost" @click="downloadTemplate" />
      <input ref="file" type="file" accept="application/json,.json" class="hidden" @change="onFile">
    </div>

    <ul v-if="customThemes.length" class="mt-4 divide-y divide-default">
      <li v-for="theme in customThemes" :key="theme.id" class="flex items-center gap-3 py-2">
        <span class="flex gap-1">
          <span v-for="c in swatches(themePalettes(theme)?.light ?? {})" :key="c" class="size-3.5 rounded-full border border-default" :style="{ background: c }" />
        </span>
        <span class="min-w-0 flex-1 truncate text-xs text-highlighted">{{ themeName(theme) }}</span>
        <UButton icon="i-lucide-trash-2" color="neutral" variant="ghost" size="sm" :aria-label="t('themes.remove', { name: themeName(theme) })" @click="remove(theme)" />
      </li>
    </ul>
  </UCard>
</template>
