import { createApp } from 'vue'
import { createPinia } from 'pinia'
import './style.css'
import App from './App.vue'
import { i18n } from './i18n.js'
import { router } from './router/index.js'
import { applyTheme } from './theme.js'
import { wireAuth } from './auth/wire.js'
import { loadProgram } from './program.js'

applyTheme()
document.documentElement.lang = i18n.global.locale.value
// Read the program's OIDC config and branding from GET /v1/program before mount,
// so the login flow and theme are in place when the first view renders.
await loadProgram()
const app = createApp(App).use(createPinia()).use(i18n).use(router)
wireAuth(router)
app.mount('#app')
