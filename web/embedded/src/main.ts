import '@app/assets/main.css'
import '@app/lib/icons'
import '@app/lib/toastFocus'

import { createApp } from 'vue'
import ui from '@nuxt/ui/vue-plugin'
import { i18n } from '@app/i18n'
import { loadInstances, setInstancePlatform } from '@app/lib/instances'
import App from './App.vue'
import { router } from './router'
import { boot } from './session'
import { webPlatform } from './instances'
import { installed } from './pwa'
import { allowPinchZoom } from '@app/lib/viewport'
import { setSettingsCard, shell } from '@app/lib/shell'
import PushSettings from './components/settings/PushSettings.vue'

allowPinchZoom()

// The logo of the project (the icon of the installed app) in the header and the menu, like in the mobile app.
shell.logo = '/icons/icon-192.png'

// The update notifications of the installed dashboard (remote access), in Settings when the browser supports them.
setSettingsCard(PushSettings)

// The other instances this dashboard manages (instance list, shared with the mobile app), kept in this browser: the
// installed dashboard (PWA) only, a browser tab shows this machine alone.
setInstancePlatform(webPlatform)

const mount = () => createApp(App).use(i18n).use(router).use(ui).mount('#app')
if (installed) void loadInstances().then(mount)
else mount()
void boot()
