<template>
  <AppShell :title="$t('adminUser.title')" :subtitle="$t('adminUser.subtitle')">
    <template #actions>
      <a-button size="small" :loading="loading" @click="loadUsers">
        <template #icon><ReloadOutlined /></template>
        {{ $t('common.refresh') }}
      </a-button>
    </template>

    <div class="page-stack">
      <a-alert
        v-if="error"
        type="error"
        show-icon
        closable
        :message="error"
        @close="error = ''"
      />

      <section class="metric-grid">
        <MetricCard
          :label="$t('nav.users')"
          :value="users.length"
          :note="$t('adminUser.metricUsersNote')"
          :icon="TeamOutlined"
        />
        <MetricCard
          :label="$t('adminUser.roleAdmin')"
          :value="adminCount"
          :note="$t('adminUser.metricAdminNote')"
          :icon="SafetyOutlined"
        />
        <MetricCard
          :label="$t('adminUser.roleNormal')"
          :value="users.length - adminCount"
          :note="$t('adminUser.metricNormalNote')"
          :icon="UserOutlined"
        />
        <MetricCard
          :label="$t('adminUser.metricResources')"
          :value="totalNetworks"
          :unit="`/ ${totalDevices}`"
          :note="$t('adminUser.metricResourcesNote')"
          :icon="ApartmentOutlined"
        />
      </section>

      <section class="settings-card">
        <header class="settings-card-head">
          <h3>{{ $t('adminUser.create') }} / {{ $t('adminUser.update') }}</h3>
          <p>{{ $t('adminUser.resetHint') }}</p>
        </header>
        <div class="settings-card-body">
          <a-form layout="vertical" @submit.prevent>
            <div class="form-row">
              <a-form-item :label="$t('adminUser.columns.username')" required>
                <a-input
                  v-model:value="form.username"
                  :placeholder="$t('adminUser.inputUsername')"
                  :disabled="Boolean(submitting)"
                />
              </a-form-item>
              <a-form-item :label="$t('adminUser.inputPassword')" required>
                <a-input-password
                  v-model:value="form.password"
                  :placeholder="$t('adminUser.inputPassword')"
                  autocomplete="new-password"
                  :disabled="Boolean(submitting)"
                />
              </a-form-item>
            </div>
            <div style="display: flex; gap: 8px; flex-wrap: wrap">
              <a-button
                type="primary"
                :disabled="!canSubmit"
                :loading="submitting === 'create'"
                @click="createUser"
              >
                {{ $t('adminUser.create') }}
              </a-button>
              <a-button
                :disabled="!canSubmit"
                :loading="submitting === 'update'"
                @click="openReset"
              >
                {{ $t('adminUser.update') }}
              </a-button>
            </div>
          </a-form>
        </div>
      </section>

      <div class="toolbar">
        <a-input v-model:value="search" allow-clear :placeholder="$t('adminUser.searchPlaceholder')">
          <template #prefix><SearchOutlined /></template>
        </a-input>
        <span class="spacer"></span>
        <span class="toolbar-note">{{ filteredUsers.length }} / {{ users.length }}</span>
      </div>

      <div v-if="users.length" class="table-shell">
        <a-table
          row-key="userid"
          :columns="columns"
          :data-source="filteredUsers"
          :loading="loading"
          :pagination="{ pageSize: 10, showSizeChanger: true, pageSizeOptions: ['10', '20', '50'] }"
          :scroll="{ x: 980 }"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.key === 'username'">
              <span class="cell-main">
                <span class="avatar" style="width: 22px; height: 22px; font-size: 10px">
                  {{ initialOf(record.username) }}
                </span>
                {{ record.username }}
              </span>
            </template>
            <template v-else-if="column.key === 'role'">
              <span class="status-pill" :class="record.role === 'admin' ? 'info' : 'offline'">
                <span class="dot"></span>
                {{ record.role === 'admin' ? $t('adminUser.roleAdmin') : $t('adminUser.roleNormal') }}
              </span>
            </template>
            <template v-else-if="column.key === 'rxsum'">
              <span class="cell-mono">{{ formatBytes(record.rxsum) }}</span>
            </template>
            <template v-else-if="column.key === 'txsum'">
              <span class="cell-mono">{{ formatBytes(record.txsum) }}</span>
            </template>
            <template v-else-if="column.key === 'lastActiveTime'">
              <span class="cell-mono">{{ record.lastActiveTime || '—' }}</span>
            </template>
            <template v-else-if="column.key === 'action'">
              <div class="row-actions">
                <button
                  type="button"
                  class="row-action danger"
                  :disabled="record.role === 'admin'"
                  @click="openDelete(record)"
                >
                  {{ $t('adminUser.delete') }}
                </button>
              </div>
            </template>
          </template>
        </a-table>
      </div>

      <div v-else-if="!loading" class="panel">
        <div class="panel-body">
          <EmptyState :icon="TeamOutlined" :title="$t('adminUser.empty')" />
        </div>
      </div>

      <ConfirmDialog
        v-model:open="resetOpen"
        :title="$t('adminUser.resetTitle')"
        :message="resetMessage"
        :details="[$t('adminUser.resetImpact')]"
        :note="$t('adminUser.deleteNote')"
        :confirm-text="$t('adminUser.update')"
        :loading="submitting === 'update'"
        @confirm="confirmReset"
        @cancel="resetOpen = false"
      />

      <ConfirmDialog
        v-model:open="deleteOpen"
        :title="$t('adminUser.deleteTitle')"
        :message="deleteMessage"
        :details="deleteDetails"
        :note="$t('adminUser.deleteNote')"
        :confirm-text="$t('common.delete')"
        :loading="deleting"
        @confirm="confirmDelete"
        @cancel="deleteOpen = false"
      />
    </div>
  </AppShell>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { message } from 'ant-design-vue'
import {
  ApartmentOutlined,
  ReloadOutlined,
  SafetyOutlined,
  SearchOutlined,
  TeamOutlined,
  UserOutlined
} from '@ant-design/icons-vue'
import AppShell from '../components/AppShell.vue'
import ConfirmDialog from '../components/ui/ConfirmDialog.vue'
import MetricCard from '../components/ui/MetricCard.vue'
import EmptyState from '../components/ui/EmptyState.vue'
import { formatBytes, initialOf } from '../utils/format'
import { errorMessage, notifyError } from '../utils/errors'
import { post } from '../api'

const { t } = useI18n()
const loading = ref(false)
const error = ref('')
const users = ref([])
const search = ref('')
const submitting = ref('')
const deleting = ref(false)
const resetOpen = ref(false)
const deleteOpen = ref(false)
const deleteTarget = ref(null)
const form = reactive({ username: '', password: '' })

const adminCount = computed(() => users.value.filter((user) => user.role === 'admin').length)
const totalNetworks = computed(() =>
  users.value.reduce((sum, user) => sum + (Number(user.netnum) || 0), 0)
)
const totalDevices = computed(() =>
  users.value.reduce((sum, user) => sum + (Number(user.devnum) || 0), 0)
)
const canSubmit = computed(() => form.username.trim() !== '' && form.password !== '')

const resetMessage = computed(() =>
  t('adminUser.resetMessage', { username: form.username.trim() || '—' })
)

const deleteMessage = computed(() =>
  deleteTarget.value
    ? t('adminUser.deleteMessage', { username: deleteTarget.value.username })
    : ''
)

const deleteDetails = computed(() => {
  const user = deleteTarget.value
  if (!user) return []
  return [
    t('adminUser.deleteImpactResources', {
      networks: Number(user.netnum) || 0,
      devices: Number(user.devnum) || 0
    }),
    t('adminUser.deleteImpactLogin')
  ]
})

const filteredUsers = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  if (!keyword) return users.value
  return users.value.filter((user) => user.username.toLowerCase().includes(keyword))
})

const columns = computed(() => [
  { title: t('adminUser.columns.username'), key: 'username', width: 190 },
  { title: t('adminUser.columns.role'), key: 'role', width: 120 },
  { title: t('adminUser.columns.network'), dataIndex: 'netnum', key: 'netnum', width: 90 },
  { title: t('adminUser.columns.device'), dataIndex: 'devnum', key: 'devnum', width: 90 },
  { title: t('adminUser.columns.rx'), key: 'rxsum', width: 110 },
  { title: t('adminUser.columns.tx'), key: 'txsum', width: 110 },
  { title: t('adminUser.columns.lastActiveTime'), key: 'lastActiveTime', width: 170 },
  { title: t('adminUser.columns.action'), key: 'action', width: 100, fixed: 'right' }
])

const loadUsers = async () => {
  loading.value = true
  error.value = ''
  try {
    const data = await post('/api/admin/showUsers')
    users.value = data?.users || []
  } catch (err) {
    error.value = notifyError(err)
  } finally {
    loading.value = false
  }
}

const resetForm = () => {
  form.username = ''
  form.password = ''
}

const createUser = async () => {
  if (submitting.value || !canSubmit.value) return
  submitting.value = 'create'
  try {
    await post('/api/admin/addUser', {
      username: form.username.trim(),
      password: form.password
    })
    message.success(t('adminUser.created'))
    resetForm()
    await loadUsers()
  } catch (err) {
    notifyError(err)
  } finally {
    submitting.value = ''
  }
}

const openReset = () => {
  if (!canSubmit.value) return
  resetOpen.value = true
}

const confirmReset = () => {
  resetOpen.value = false
  resetPassword()
}

const resetPassword = async () => {
  if (submitting.value || !canSubmit.value) return
  submitting.value = 'update'
  try {
    await post('/api/admin/updateUserPassword', {
      username: form.username.trim(),
      password: form.password
    })
    message.success(t('adminUser.updated'))
    resetForm()
    await loadUsers()
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    submitting.value = ''
  }
}

const openDelete = (record) => {
  if (record.role === 'admin') return
  deleteTarget.value = record
  deleteOpen.value = true
}

const confirmDelete = async () => {
  if (!deleteTarget.value || deleting.value) return
  deleting.value = true
  try {
    await post('/api/admin/deleteUser', { userid: deleteTarget.value.userid })
    message.success(t('adminUser.deleted'))
    deleteOpen.value = false
    deleteTarget.value = null
    await loadUsers()
  } catch (err) {
    notifyError(err)
  } finally {
    deleting.value = false
  }
}

onMounted(loadUsers)
</script>
