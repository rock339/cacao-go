import { createWebHistory, createRouter } from 'vue-router'
import { createApp } from 'vue'
import App from './App.vue'
import i18n from './i18n/index'
import './styles/app.css'

import LoginView from './views/LoginView.vue'
import RegisterView from './views/RegisterView.vue'
import DashboardView from './views/DashboardView.vue'
import NetworkView from './views/NetworkView.vue'
import DeviceView from './views/DeviceView.vue'
import RouteView from './views/RouteView.vue'
import SettingsView from './views/SettingsView.vue'
import AdminUsersView from './views/AdminUsersView.vue'
import { post } from './api'

const routes = [
  { path: '/login', component: LoginView, meta: { public: true, titleKey: 'auth.loginTitle' } },
  {
    path: '/register',
    component: RegisterView,
    meta: { public: true, titleKey: 'auth.registerTitle' }
  },
  { path: '/', component: DashboardView, meta: { titleKey: 'nav.overview', role: 'normal' } },
  { path: '/networks', component: NetworkView, meta: { titleKey: 'nav.networks', role: 'normal' } },
  { path: '/devices', component: DeviceView, meta: { titleKey: 'nav.devices', role: 'normal' } },
  { path: '/routes', component: RouteView, meta: { titleKey: 'nav.routes', role: 'normal' } },
  { path: '/settings', component: SettingsView, meta: { titleKey: 'nav.settings' } },
  {
    path: '/admin/users',
    component: AdminUsersView,
    meta: { titleKey: 'nav.users', role: 'admin' }
  },
  { path: '/:pathMatch(.*)*', redirect: '/' }
]

const router = createRouter({
  history: createWebHistory(),
  routes
})

router.beforeEach(async (to) => {
  if (to.meta.public) return true
  try {
    const data = await post('/api/user/info')
    const role = data?.role === 'admin' ? 'admin' : 'normal'
    if (to.meta.role && to.meta.role !== role) {
      return role === 'admin' ? '/admin/users' : '/'
    }
    return true
  } catch {
    return '/login'
  }
})

router.afterEach((to) => {
  const label = to.meta.titleKey ? i18n.global.t(to.meta.titleKey) : ''
  document.title = label ? `${label} · Cacao` : 'Cacao'
})

const app = createApp(App)
app.use(router)
app.use(i18n)
app.mount('#app')
