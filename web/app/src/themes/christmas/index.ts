import type { Theme } from '../types'
import './theme.css'
import cli from './logos/cli.svg'
import servers from './logos/servers.svg'
import appLight from './logos/app-light.webp'
import appDark from './logos/app-dark.webp'
import Flakes from './Flakes.vue'
import Drift from './Drift.vue'

/**
 * Winter (id `christmas`, kept so that the saved choices stay valid), every December (the device's date): tiny snowflakes drifting down behind the pages (Flakes.vue), a
 * drift of snow at the end of the pages, a candy-cane line under the header, snow with drips on the main buttons (snow/), a festive green (light and dark mode), the logos of the application
 * with a Santa hat (logos/) and, in the mobile app, the same icon on the home screen (`appIcon`, native).
 */
const christmas: Theme = {
  id: 'christmas',
  messages: {
    fr: { name: 'Hiver', description: 'De petits flocons qui tombent doucement en arrière-plan, un bandeau en sucre d’orge, de la neige sur les boutons, un vert de fête et des logos au bonnet de Père Noël.' },
    en: { name: 'Winter', description: 'Tiny snowflakes gently falling in the background, a candy-cane line, snow on the buttons, a festive green and Santa-hat logos.' },
  },
  icon: 'i-lucide-snowflake',
  availability: { from: '12-01', to: '12-31' },
  palette: { light: { primary: '#1f7a4d' }, dark: { primary: '#2a9461' } },
  logos: { cli, servers, app: { light: appLight, dark: appDark } },
  decorations: Flakes,
  // The drift at the end of the pages, but not on the settings
  pageEnd: { component: Drift, except: ['settings'] },
  appIcon: 'christmas',
}

export default christmas
