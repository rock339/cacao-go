<template>
  <a-dropdown :trigger="['click']" placement="bottomRight">
    <button type="button" class="user-menu-btn" :aria-label="$t('nav.logout')">
      <span class="user-avatar">{{ initialOf(name) }}</span>
      <span class="user-name">{{ name || '—' }}</span>
      <DownOutlined class="user-caret" />
    </button>

    <template #overlay>
      <div class="user-menu">
        <div class="user-menu-head">
          <span class="user-avatar">{{ initialOf(name) }}</span>
          <div class="user-menu-copy">
            <strong>{{ name || '—' }}</strong>
            <span>{{ roleLabel }}</span>
          </div>
        </div>
        <button type="button" class="user-menu-item" @click="$emit('logout')">
          <LogoutOutlined />
          <span>{{ $t('nav.logout') }}</span>
        </button>
      </div>
    </template>
  </a-dropdown>
</template>

<script setup>
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { DownOutlined, LogoutOutlined } from '@ant-design/icons-vue'
import { initialOf } from '../utils/format'

const props = defineProps({
  name: { type: String, default: '' },
  role: { type: String, default: 'normal' }
})

defineEmits(['logout'])

const { t } = useI18n()
const roleLabel = computed(() =>
  props.role === 'admin' ? t('app.adminRole') : t('app.normalRole')
)
</script>
