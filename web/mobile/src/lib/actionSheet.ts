import { ActionSheet, ActionSheetButtonStyle } from '@capacitor/action-sheet'
import { t } from '@app/i18n'
import type { InstancePlatform } from '@app/lib/instances'

/**
 * Actions of an instance in the system's own list (@capacitor/action-sheet): the action sheet of iOS, a bottom sheet on
 * Android, with a Cancel button. Resolves the index of the chosen action, null when cancelled.
 */
export const nativeActions: NonNullable<InstancePlatform['actions']> = async ({ title, message, items }) => {
  const { index, canceled } = await ActionSheet.showActions({
    title,
    message,
    options: [
      ...items.map((i) => ({ title: i.label, style: i.destructive ? ActionSheetButtonStyle.Destructive : ActionSheetButtonStyle.Default })),
      { title: t('common.cancel'), style: ActionSheetButtonStyle.Cancel },
    ],
  })
  return canceled || index < 0 || index >= items.length ? null : index
}
