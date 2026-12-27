import { createApp } from 'vue'
import { createPinia } from 'pinia'
import { createAppRouter } from './router'
import { useWorkspace } from './stores/workspace'
import { approvalPath, widgetPath } from './embedded'
import 'element-plus/theme-chalk/el-message.css'
import 'element-plus/theme-chalk/el-message-box.css'
import 'element-plus/theme-chalk/el-overlay.css'
import 'element-plus/theme-chalk/el-button.css'
import 'element-plus/theme-chalk/el-icon.css'
import './style.css'

import './styles/system.css'
import './styles/appearance.css'
import { applyAppearance, languageReady } from './appearance'
applyAppearance()
const pinia = createPinia()
async function mountPage() {
  await languageReady
  if (location.pathname.startsWith(widgetPath)) {
    const { default: Widget } = await import('./views/portal/Widget.vue')
    createApp(Widget).mount('#app')
  } else if (location.pathname === approvalPath) {
    const { default: Approval } = await import('./views/portal/Approval.vue')
    createApp(Approval).use(pinia).mount('#app')
  } else {
    const { default: App } = await import('./App.vue')
    createApp(App)
      .use(pinia)
      .use(createAppRouter(useWorkspace(pinia)))
      .mount('#app')
  }
}
void mountPage()
