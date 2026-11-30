<template>
  <div class="app-shell">
    <aside class="sidebar" :class="{ collapsed, open: mobileOpen }">
      <div class="sidebar-brand">
        <RouterLink :to="homePath" class="brand-link" :title="collapsed ? 'Cacao' : undefined">
          <span class="brand-mark">C</span>
          <span class="brand-copy">
            <span class="brand-name">Cacao</span>
            <span class="brand-caption">{{ $t('app.caption') }}</span>
          </span>
        </RouterLink>
        <button
          type="button"
          class="sidebar-close"
          :aria-label="$t('common.close')"
          @click="mobileOpen = false"
        >
          <CloseOutlined />
        </button>
      </div>

      <nav class="sidebar-nav" :aria-label="$t('nav.label')">
        <template v-for="group in navGroups" :key="group.key">
          <p class="nav-group">{{ group.label }}</p>
          <RouterLink
            v-for="item in group.items"
            :key="item.path"
            :to="item.path"
            class="nav-item"
            :class="{ active: isActive(item.path) }"
            :title="collapsed ? item.label : undefined"
            :aria-current="isActive(item.path) ? 'page' : undefined"
          >
            <component :is="item.icon" />
            <span class="nav-text">{{ item.label }}</span>
          </RouterLink>
        </template>
      </nav>

      <button
        type="button"
        class="collapse-btn"
        :aria-label="collapsed ? $t('nav.expandSidebar') : $t('nav.collapseSidebar')"
        :title="collapsed ? $t('nav.expandSidebar') : $t('nav.collapseSidebar')"
        @click="toggleCollapsed"
      >
        <RightOutlined v-if="collapsed" />
        <LeftOutlined v-else />
      </button>
    </aside>

    <div v-if="mobileOpen" class="sidebar-backdrop" @click="mobileOpen = false"></div>

    <div class="main" :class="{ collapsed }">
      <header class="topbar">
        <button
          type="button"
          class="menu-btn"
          :aria-label="$t('nav.openMenu')"
          @click="mobileOpen = true"
        >
          <MenuOutlined />
        </button>

        <div class="topbar-heading">
          <h1>{{ title }}</h1>
          <span v-if="subtitle" class="topbar-sub">{{ subtitle }}</span>
        </div>

        <div class="topbar-actions">
          <slot name="actions" />
          <LanguageSwitch />
          <TopbarUserMenu :name="username" :role="role" @logout="logout" />
        </div>
      </header>

      <main class="content">
        <slot />
      </main>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  ApartmentOutlined,
  CloseOutlined,
  DashboardOutlined,
  DesktopOutlined,
  LeftOutlined,
  MenuOutlined,
  RightOutlined,
  SettingOutlined,
  TeamOutlined,
  ThunderboltOutlined
} from '@ant-design/icons-vue'
import LanguageSwitch from './LanguageSwitch.vue'
import TopbarUserMenu from './TopbarUserMenu.vue'
import { post } from '../api'

defineProps({
  title: { type: String, required: true },
  subtitle: { type: String, default: '' }
})

const COLLAPSED_KEY = 'cacao_sidebar_collapsed'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const mobileOpen = ref(false)
const collapsed = ref(false)
const username = ref('')
const role = ref('normal')

const homePath = computed(() => (role.value === 'admin' ? '/admin/users' : '/'))

const navGroups = computed(() => {
  if (role.value === 'admin') {
    return [
      {
        key: 'workspace',
        label: t('nav.workspace'),
        items: [{ path: '/admin/users', label: t('nav.users'), icon: TeamOutlined }]
      },
      {
        key: 'system',
        label: t('nav.groupSystem'),
        items: [{ path: '/settings', label: t('nav.settings'), icon: SettingOutlined }]
      }
    ]
  }
  return [
    {
      key: 'workspace',
      label: t('nav.workspace'),
      items: [
        { path: '/', label: t('nav.overview'), icon: DashboardOutlined },
        { path: '/networks', label: t('nav.networks'), icon: ApartmentOutlined },
        { path: '/devices', label: t('nav.devices'), icon: DesktopOutlined },
        { path: '/routes', label: t('nav.routes'), icon: ThunderboltOutlined }
      ]
    },
    {
      key: 'system',
      label: t('nav.groupSystem'),
      items: [{ path: '/settings', label: t('nav.settings'), icon: SettingOutlined }]
    }
  ]
})

const isActive = (path) => (path === '/' ? route.path === '/' : route.path.startsWith(path))

const toggleCollapsed = () => {
  collapsed.value = !collapsed.value
  try {
    localStorage.setItem(COLLAPSED_KEY, String(collapsed.value))
  } catch {
    // Ignore storage failures; the layout still toggles for this session.
  }
}

const loadUser = async () => {
  try {
    const data = await post('/api/user/info')
    username.value = data?.name || ''
    role.value = data?.role === 'admin' ? 'admin' : 'normal'
  } catch {
    username.value = ''
  }
}

const logout = async () => {
  try {
    await post('/api/user/logout')
  } catch {
    // The cookie is cleared server-side even if the request fails; continue to login.
  }
  router.push('/login')
}

watch(
  () => route.fullPath,
  () => {
    mobileOpen.value = false
  }
)

onMounted(() => {
  try {
    collapsed.value = localStorage.getItem(COLLAPSED_KEY) === 'true'
  } catch {
    collapsed.value = false
  }
  loadUser()
})
</script>
