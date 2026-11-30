<template>
  <AppShell :title="$t('device.title')" :subtitle="$t('device.subtitle')">
    <template #actions>
      <a-button size="small" :loading="loading" @click="load()">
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

      <a-alert
        v-if="pollError"
        type="warning"
        show-icon
        class="stale-alert"
        :message="$t('device.pollTitle')"
        :description="$t('device.pollNote')"
      >
        <template #action>
          <a-button size="small" :loading="loading" @click="load()">
            {{ $t('common.refreshNow') }}
          </a-button>
        </template>
      </a-alert>

      <section class="metric-grid">
        <MetricCard
          :label="$t('common.online')"
          :value="onlineCount"
          :unit="`/ ${devices.length}`"
          :note="$t('dashboard.metricOnlineNote')"
          :icon="CheckCircleOutlined"
        />
        <MetricCard
          :label="$t('common.offline')"
          :value="offlineCount"
          :note="$t('device.metricOfflineNote')"
          :icon="DisconnectOutlined"
        />
        <MetricCard
          :label="$t('dashboard.networks')"
          :value="networks.length"
          :note="$t('dashboard.metricNetworksNote')"
          :icon="ApartmentOutlined"
        />
        <MetricCard
          :label="$t('dashboard.devices')"
          :value="devices.length"
          :note="$t('device.metricDevicesNote')"
          :icon="DesktopOutlined"
        />
      </section>

      <div v-if="initialLoading" class="panel">
        <div class="panel-body">
          <a-skeleton active :title="false" :paragraph="{ rows: 8 }" />
        </div>
      </div>

      <template v-else>
      <div class="toolbar device-toolbar">
        <a-input
          v-model:value="search"
          allow-clear
          :placeholder="$t('device.searchPlaceholder')"
          style="max-width: 240px"
        >
          <template #prefix><SearchOutlined /></template>
        </a-input>
        <a-select
          v-model:value="networkFilter"
          allow-clear
          :placeholder="$t('device.networkFilter')"
          :options="networkOptions"
          style="width: 150px"
        />
        <span class="spacer"></span>
        <div class="device-status-tabs">
          <button
            v-for="tab in statusTabs"
            :key="tab.value"
            type="button"
            class="status-tab"
            :class="{ active: statusFilter === tab.value }"
            @click="statusFilter = tab.value"
          >
            {{ tab.label }}
          </button>
        </div>
        <span class="refresh-toggle">
          <a-switch v-model:checked="autoRefresh" size="small" />
          {{ $t('device.autoRefresh') }}
        </span>
        <span class="toolbar-note">{{ filteredDevices.length }} / {{ devices.length }}</span>
        <span class="refresh-status" :class="{ stale: pollError }">
          <span class="dot"></span>
          {{ $t('common.lastUpdated') }} {{ updatedAgo }}
        </span>
      </div>

      <div v-if="devices.length" class="table-shell">
        <a-table
          row-key="devid"
          :columns="columns"
          :data-source="filteredDevices"
          :loading="loading"
          :row-class-name="rowClassName"
          :pagination="{ pageSize: 10, showSizeChanger: true, pageSizeOptions: ['10', '20', '50'] }"
        >
          <template #emptyText>
            <EmptyState
              :icon="DesktopOutlined"
              :title="$t('dashboard.noDevices')"
              :description="$t('dashboard.noDevicesHint')"
            />
          </template>
          <template #bodyCell="{ column, record }">
            <template v-if="column.key === 'hostname'">
              <span class="device-name">
                <component :is="osIcon(record.os)" />
                <strong>{{ record.hostname || record.ip || '—' }}</strong>
              </span>
            </template>
            <template v-else-if="column.key === 'ip'">
              <span class="cell-mono">{{ record.ip }}</span>
            </template>
            <template v-else-if="column.key === 'network'">
              {{ networkName(record.netid) }}
            </template>
            <template v-else-if="column.key === 'os'">
              <span class="device-os-cell">
                <strong>{{ record.os || '—' }}</strong>
                <small class="cell-mono">{{ record.version || '—' }}</small>
              </span>
            </template>
            <template v-else-if="column.key === 'region'">
              <span class="cell-dim">{{ regionLabel(record) }}</span>
            </template>
            <template v-else-if="column.key === 'status'">
              <span class="status-pill" :class="record.online ? 'online' : 'offline'">
                <span class="dot"></span>
                {{ record.online ? $t('common.online') : $t('common.offline') }}
              </span>
            </template>
            <template v-else-if="column.key === 'traffic'">
              <span class="cell-mono">
                ↓ {{ formatBytes(record.rx) }} · ↑ {{ formatBytes(record.tx) }}
              </span>
            </template>
            <template v-else-if="column.key === 'lastActiveTime'">
              <span class="cell-mono cell-dim">{{ record.lastActiveTime || '—' }}</span>
            </template>
            <template v-else-if="column.key === 'action'">
              <div class="row-actions">
                <button type="button" class="row-action" @click="openEdit(record)">
                  {{ $t('device.editIP') }}
                </button>
                <button
                  type="button"
                  class="row-action danger"
                  :disabled="record.online"
                  @click="requestDelete(record)"
                >
                  {{ $t('common.delete') }}
                </button>
              </div>
            </template>
          </template>
        </a-table>
      </div>

      <div v-else-if="!loading" class="panel">
        <div class="panel-body">
          <EmptyState
            :icon="DesktopOutlined"
            :title="$t('dashboard.noDevices')"
            :description="$t('dashboard.noDevicesHint')"
          />
        </div>
      </div>
      </template>

      <ConfirmDialog
        v-model:open="deleteOpen"
        :title="$t('device.deleteTitle')"
        :message="deleteMessage"
        :details="deleteDetails"
        :note="$t('device.deleteNote')"
        :confirm-text="$t('common.delete')"
        :loading="deleting"
        @confirm="confirmDelete"
        @cancel="deleteOpen = false"
      />

      <a-modal
        v-model:open="dialogOpen"
        :title="$t('device.editTitle')"
        :ok-text="$t('common.save')"
        :cancel-text="$t('common.cancel')"
        :confirm-loading="saving"
        :closable="!saving"
        :mask-closable="!saving"
        @ok="save"
      >
        <a-alert type="info" show-icon :message="$t('device.editHint')" style="margin-bottom: 14px" />
        <a-form layout="vertical">
          <a-form-item :label="$t('device.columns.hostname')">
            <a-input :value="edit.hostname" disabled />
          </a-form-item>
          <a-form-item :label="$t('device.columns.network')">
            <a-input :value="networkName(edit.netid)" disabled />
          </a-form-item>
          <a-form-item :label="$t('device.addressRange')">
            <a-input :value="networkDhcp(edit.netid)" disabled />
          </a-form-item>
          <a-form-item
            :label="$t('device.columns.ip')"
            :validate-status="editError ? 'error' : ''"
            :help="editError"
          >
            <a-input v-model:value="edit.ip" :disabled="saving" />
          </a-form-item>
        </a-form>
      </a-modal>
    </div>
  </AppShell>
</template>

<script setup>
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { message } from 'ant-design-vue'
import {
  ApartmentOutlined,
  CheckCircleOutlined,
  DesktopOutlined,
  DisconnectOutlined,
  ReloadOutlined,
  SearchOutlined
} from '@ant-design/icons-vue'
import AppShell from '../components/AppShell.vue'
import ConfirmDialog from '../components/ui/ConfirmDialog.vue'
import MetricCard from '../components/ui/MetricCard.vue'
import EmptyState from '../components/ui/EmptyState.vue'
import { formatBytes } from '../utils/format'
import { osIcon, regionLabel } from '../utils/device'
import { errorMessage, notifyError } from '../utils/errors'
import { post } from '../api'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const STATUSES = ['all', 'online', 'offline']

const loading = ref(false)
const initialLoading = ref(true)
const saving = ref(false)
const deleting = ref(false)
const error = ref('')
const pollError = ref(false)
const lastUpdated = ref(0)
const now = ref(Date.now())
const devices = ref([])
const networks = ref([])

const readQuery = () => ({
  q: typeof route.query.q === 'string' ? route.query.q : '',
  net: Number(route.query.net) || undefined,
  status: STATUSES.includes(String(route.query.status)) ? String(route.query.status) : 'all'
})
const initialQuery = readQuery()
const search = ref(initialQuery.q)
const networkFilter = ref(initialQuery.net)
const statusFilter = ref(initialQuery.status)
const autoRefresh = ref(true)
const dialogOpen = ref(false)
const deleteOpen = ref(false)
const deleteTarget = ref(null)
const editError = ref('')
const edit = reactive({ devid: 0, netid: 0, hostname: '', ip: '' })

const statusTabs = computed(() => [
  { label: t('common.all'), value: 'all' },
  { label: t('common.online'), value: 'online' },
  { label: t('common.offline'), value: 'offline' }
])

const networkOptions = computed(() =>
  networks.value.map((network) => ({
    label: network.netname === '@' ? t('network.defaultName') : network.netname,
    value: network.netid
  }))
)

const onlineCount = computed(() => devices.value.filter((device) => device.online).length)
const offlineCount = computed(() => devices.value.length - onlineCount.value)
const trafficOf = (device) => Number(device.rx || 0) + Number(device.tx || 0)

const filteredDevices = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  return devices.value.filter((device) => {
    if (networkFilter.value && device.netid !== networkFilter.value) return false
    if (statusFilter.value === 'online' && !device.online) return false
    if (statusFilter.value === 'offline' && device.online) return false
    if (!keyword) return true
    return [device.hostname, device.ip, device.os, device.version, networkName(device.netid)]
      .filter(Boolean)
      .some((value) => String(value).toLowerCase().includes(keyword))
  })
})

const columns = computed(() => [
  { title: t('device.columns.hostname'), key: 'hostname', width: 180 },
  { title: t('device.columns.ip'), key: 'ip', width: 140 },
  { title: t('device.columns.network'), key: 'network', width: 130, responsive: ['md'] },
  { title: t('device.columns.os'), key: 'os', width: 150, responsive: ['lg'] },
  { title: t('device.columns.region'), key: 'region', width: 140, responsive: ['lg'] },
  { title: t('common.status'), key: 'status', width: 96 },
  { title: t('device.columns.traffic'), key: 'traffic', width: 180, responsive: ['md'], sorter: (a, b) => trafficOf(a) - trafficOf(b), sortDirections: ['descend', 'ascend'] },
  { title: t('device.columns.lastActiveTime'), key: 'lastActiveTime', width: 170, responsive: ['xl'], sorter: (a, b) => String(a.lastActiveTime || '').localeCompare(String(b.lastActiveTime || '')), sortDirections: ['descend', 'ascend'] },
  { title: t('common.actions'), key: 'action', width: 150 }
])

const highlightId = computed(() => Number(route.query.devid) || 0)
const rowClassName = (record) => (record.devid === highlightId.value ? 'row-highlight' : '')

const updatedAgo = computed(() => {
  if (!lastUpdated.value) return t('common.justNow')
  const seconds = Math.max(0, Math.round((now.value - lastUpdated.value) / 1000))
  if (seconds < 3) return t('common.justNow')
  return t('common.secondsAgo', { n: seconds })
})

const deleteMessage = computed(() => {
  const device = deleteTarget.value
  if (!device) return ''
  return t('device.deleteMessage', { name: device.hostname || device.ip || '—' })
})

const deleteDetails = computed(() => {
  const device = deleteTarget.value
  if (!device) return []
  return [
    t('device.deleteImpactNetwork', { network: networkName(device.netid) }),
    t('device.deleteImpactOffline')
  ]
})

const networkName = (netid) => {
  const name = networks.value.find((network) => network.netid === netid)?.netname
  if (!name) return '—'
  return name === '@' ? t('network.defaultName') : name
}

const networkDhcp = (netid) =>
  networks.value.find((network) => network.netid === netid)?.dhcp || '—'

let refreshTimer = 0
let clockTimer = 0
let queryTimer = 0

const load = async (silent = false) => {
  if (!silent) {
    loading.value = true
    error.value = ''
  }
  try {
    const [deviceData, netData] = await Promise.all([
      post('/api/device/show'),
      post('/api/net/show')
    ])
    devices.value = deviceData?.devices || []
    networks.value = netData?.nets || []
    lastUpdated.value = Date.now()
    now.value = Date.now()
    pollError.value = false
  } catch (err) {
    if (silent) {
      const firstFailure = !pollError.value
      pollError.value = true
      if (firstFailure) message.error(t('common.dataStale'))
    } else {
      error.value = errorMessage(err)
      notifyError(err)
    }
  } finally {
    if (!silent) {
      loading.value = false
      initialLoading.value = false
    }
  }
}

const syncQuery = () => {
  const next = { ...route.query }
  const keyword = search.value.trim()
  if (keyword) next.q = keyword
  else delete next.q
  if (networkFilter.value) next.net = String(networkFilter.value)
  else delete next.net
  if (statusFilter.value !== 'all') next.status = statusFilter.value
  else delete next.status

  const changed = ['q', 'net', 'status'].some(
    (key) => String(route.query[key] ?? '') !== String(next[key] ?? '')
  )
  if (changed) router.replace({ path: route.path, query: next })
}

watch([search, networkFilter, statusFilter], () => {
  window.clearTimeout(queryTimer)
  queryTimer = window.setTimeout(syncQuery, 250)
})

watch(
  () => route.query,
  () => {
    const parsed = readQuery()
    if (parsed.q !== search.value) search.value = parsed.q
    if (parsed.net !== networkFilter.value) networkFilter.value = parsed.net
    if (parsed.status !== statusFilter.value) statusFilter.value = parsed.status
  }
)

const openEdit = (record) => {
  Object.assign(edit, {
    devid: record.devid,
    netid: record.netid,
    hostname: record.hostname || '',
    ip: record.ip || ''
  })
  editError.value = ''
  dialogOpen.value = true
}

const save = async () => {
  if (saving.value) return
  const ip = edit.ip.trim()
  const octets = ip.split('.')
  if (
    octets.length !== 4 ||
    !octets.every((octet) => /^(0|[1-9]\d{0,2})$/.test(octet) && Number(octet) <= 255)
  ) {
    editError.value = t('device.invalidIP')
    return
  }
  saving.value = true
  editError.value = ''
  try {
    await post('/api/device/update', { devid: edit.devid, ip })
    dialogOpen.value = false
    message.success(t('common.saved'))
    await load()
  } catch (err) {
    const map = {
      'invalid ip address': 'device.invalidIP',
      'device ip already in use': 'device.ipConflict',
      'device not exists': 'device.notExists'
    }
    const key = map[String(err?.message || '').toLowerCase()]
    editError.value = key ? t(key) : errorMessage(err)
  } finally {
    saving.value = false
  }
}

const requestDelete = (record) => {
  if (record.online) return
  deleteTarget.value = record
  deleteOpen.value = true
}

const confirmDelete = async () => {
  if (!deleteTarget.value || deleting.value) return
  deleting.value = true
  try {
    await post('/api/device/delete', { devid: deleteTarget.value.devid })
    message.success(t('common.deleted'))
    deleteOpen.value = false
    deleteTarget.value = null
    await load()
  } catch (err) {
    notifyError(err)
  } finally {
    deleting.value = false
  }
}

onMounted(() => {
  load()
  refreshTimer = window.setInterval(() => {
    if (autoRefresh.value) load(true)
  }, 10000)
  clockTimer = window.setInterval(() => {
    now.value = Date.now()
  }, 1000)
})

onUnmounted(() => {
  window.clearInterval(refreshTimer)
  window.clearInterval(clockTimer)
  window.clearTimeout(queryTimer)
})
</script>
