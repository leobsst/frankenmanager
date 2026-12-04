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

allowPinchZoom()

// The other instances this dashboard manages (instance list, shared with the mobile app), kept in this browser: the
// installed dashboard (PWA) only, a browser tab shows this machine alone.
setInstancePlatform(webPlatform)

const mount = () => createApp(App).use(i18n).use(router).use(ui).mount('#app')
if (installed) void loadInstances().then(mount)
else mount()
void boot()
