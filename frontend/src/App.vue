<template>
  <a-config-provider :theme="theme" :locale="antLocale">
    <RouterView />
  </a-config-provider>
</template>

<script setup>
import axios from 'axios'
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import zhCN from 'ant-design-vue/es/locale/zh_CN'
import enUS from 'ant-design-vue/es/locale/en_US'

const router = useRouter()
const { locale } = useI18n({ useScope: 'global' })
const antLocale = computed(() => (locale.value === 'zh-CN' ? zhCN : enUS))

const theme = {
  token: {
    colorPrimary: '#1688f8',
    colorInfo: '#1688f8',
    colorSuccess: '#169b70',
    colorWarning: '#c77918',
    colorError: '#d84a4a',
    colorTextBase: '#171a1f',
    colorBgLayout: '#f6f7f9',
    borderRadius: 8,
    controlHeight: 32,
    fontSize: 13,
    fontFamily:
      '"Inter", "Geist", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
  }
}

axios.defaults.timeout = 15000

axios.interceptors.response.use(
  (response) => {
    if (response.data?.status === 2 && router.currentRoute.value.path !== '/login') {
      router.push('/login')
    }
    return response
  },
  (error) => Promise.reject(error)
)
</script>
