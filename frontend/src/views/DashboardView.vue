<template>
  <AppShell :title="$t('dashboard.title')" :subtitle="$t('dashboard.subtitle')">
    <template #actions>
      <a-button size="small" :loading="loading" @click="load">
        <template #icon><ReloadOutlined /></template>
        {{ $t('common.refresh') }}
      </a-button>
      <RouterLink to="/networks">
        <a-button size="small" type="primary">
          <template #icon><PlusOutlined /></template>
          {{ $t('network.add') }}
        </a-button>
      </RouterLink>
    </template>

    <div class="page-stack">
      <div v-if="initialLoading" class="panel" aria-busy="true">
        <div class="panel-body">
          <a-skeleton active :title="false" :paragraph="{ rows: 10 }" />
        </div>
      </div>

      <template v-else>
      <a-alert
        v-if="error"
        type="error"
        show-icon
        closable
        :message="error"
        @close="error = ''"
      />

      <section class="summary-band" :aria-busy="loading">
        <div class="summary-item">
          <div class="summary-item-top">
            <span>{{ $t('dashboard.networks') }}</span>
            <ApartmentOutlined />
          </div>
          <div class="summary-value">{{ networks.length }}</div>
          <div class="summary-note">{{ $t('dashboard.metricNetworksNote') }}</div>
        </div>
        <div class="summary-item">
          <div class="summary-item-top">
            <span>{{ $t('dashboard.devices') }}</span>
            <DesktopOutlined />
          </div>
          <div class="summary-value">
            {{ devices.length }}<small>{{ onlineCount }} {{ $t('common.online') }}</small>
          </div>
          <div class="summary-note">{{ offlineCount }} {{ $t('common.offline') }} · {{ onlineRatio }}%</div>
        </div>
        <div class="summary-item">
          <div class="summary-item-top">
            <span>{{ $t('dashboard.traffic') }}</span>
            <SwapOutlined />
          </div>
          <div class="summary-value">{{ formatBytes(totalTraffic) }}</div>
          <div class="summary-note">
            ↓ {{ formatBytes(stats.rxsum) }} · ↑ {{ formatBytes(stats.txsum) }}
          </div>
        </div>
      </section>

      <div class="dash-grid">
        <section class="panel">
          <header class="panel-head">
            <div>
              <h2 class="panel-title">{{ $t('dashboard.trafficTitle') }}</h2>
              <p class="panel-note">{{ $t('dashboard.trafficNote') }}</p>
            </div>
            <span class="panel-meta">{{ $t('dashboard.updatedAt') }} {{ lastLoaded }}</span>
          </header>
          <div class="panel-body">
            <div class="traffic-hero">
              <div>
                <div class="traffic-number">{{ formatBytes(totalTraffic) }}</div>
                <div class="traffic-label">{{ $t('dashboard.trafficTotalLabel') }}</div>
              </div>
              <div class="traffic-inline">
                <div class="traffic-inline-item">
                  {{ $t('dashboard.rx') }}
                  <strong>{{ formatBytes(stats.rxsum) }}</strong>
                </div>
                <div class="traffic-inline-item">
                  {{ $t('dashboard.tx') }}
                  <strong>{{ formatBytes(stats.txsum) }}</strong>
                </div>
              </div>
            </div>
            <div class="split-bar" role="img" :aria-label="$t('dashboard.trafficTitle')">
              <span class="rx" :style="{ width: `${trafficShare.rx}%` }"></span>
              <span class="tx" :style="{ width: `${trafficShare.tx}%` }"></span>
            </div>
            <div class="legend-row">
              <span><i class="swatch rx"></i>{{ $t('dashboard.rx') }} <strong>{{ trafficShare.rx }}%</strong></span>
              <span><i class="swatch tx"></i>{{ $t('dashboard.tx') }} <strong>{{ trafficShare.tx }}%</strong></span>
            </div>
          </div>
        </section>

        <section class="panel">
          <header class="panel-head">
            <div>
              <h2 class="panel-title">{{ $t('dashboard.deviceStatusTitle') }}</h2>
              <p class="panel-note">{{ $t('dashboard.deviceStatusNote') }}</p>
            </div>
            <RouterLink to="/devices" class="panel-link">
              {{ $t('common.viewAll') }}<RightOutlined />
            </RouterLink>
          </header>
          <div class="panel-body">
            <div class="donut-wrap">
              <div class="donut" :style="{ background: donutStyle }">
                <div class="donut-center">
                  <span class="donut-value">{{ onlineRatio }}%</span>
                  <span class="donut-label">{{ $t('common.online') }}</span>
                </div>
              </div>
              <div class="donut-legend">
                <div class="row">
                  <span><i class="swatch rx"></i>{{ $t('common.online') }}</span>
                  <strong>{{ onlineCount }}</strong>
                </div>
                <div class="row">
                  <span><i class="swatch muted"></i>{{ $t('common.offline') }}</span>
                  <strong>{{ offlineCount }}</strong>
                </div>
                <div class="row">
                  <span>{{ $t('dashboard.devices') }}</span>
                  <strong>{{ devices.length }}</strong>
                </div>
              </div>
            </div>
          </div>
        </section>
      </div>

      <section class="panel">
        <header class="panel-head">
          <div>
            <h2 class="panel-title">{{ $t('dashboard.recentTitle') }}</h2>
            <p class="panel-note">{{ $t('dashboard.recentNote') }}</p>
          </div>
          <RouterLink to="/devices" class="panel-link">
            {{ $t('common.viewAll') }}<RightOutlined />
          </RouterLink>
        </header>
        <div v-if="recentDevices.length" class="device-cards">
          <RouterLink
            v-for="device in recentDevices"
            :key="device.devid"
            class="device-card"
            :to="{ path: '/devices', query: { devid: device.devid } }"
          >
            <div class="device-card-top">
              <span class="status-dot" :class="{ online: device.online }"></span>
              <span class="device-os"><component :is="osIcon(device.os)" /></span>
              <div class="device-card-copy">
                <div class="device-card-name">{{ device.hostname || device.ip || '—' }}</div>
                <div class="device-card-sub">{{ device.ip }} · {{ networkName(device.netid) }}</div>
              </div>
              <span class="device-card-last">{{ device.lastActiveTime || '—' }}</span>
            </div>
            <div class="device-card-mid">
              <span>{{ device.os || '—' }} · {{ device.version || '—' }}</span>
              <span>{{ regionLabel(device) }}</span>
            </div>
            <div class="device-card-foot">
              <span>↓ {{ formatBytes(device.rx) }}</span>
              <span>↑ {{ formatBytes(device.tx) }}</span>
            </div>
          </RouterLink>
        </div>
        <div v-else class="panel-body">
          <EmptyState
            :icon="DesktopOutlined"
            :title="$t('dashboard.noDevices')"
            :description="$t('dashboard.noDevicesHint')"
          />
        </div>
      </section>
      </template>
    </div>
  </AppShell>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  ApartmentOutlined,
  DesktopOutlined,
  PlusOutlined,
  ReloadOutlined,
  RightOutlined,
  SwapOutlined
} from '@ant-design/icons-vue'
import AppShell from '../components/AppShell.vue'
import EmptyState from '../components/ui/EmptyState.vue'
import { formatBytes } from '../utils/format'
import { osIcon, regionLabel } from '../utils/device'
import { notifyError } from '../utils/errors'
import { post } from '../api'

const { t } = useI18n()
const loading = ref(false)
const initialLoading = ref(true)
const error = ref('')
const lastLoaded = ref('—')
const stats = reactive({ netnum: 0, devnum: 0, rxsum: 0, txsum: 0 })
const networks = ref([])
const devices = ref([])

const onlineCount = computed(() => devices.value.filter((device) => device.online).length)
const offlineCount = computed(() => devices.value.length - onlineCount.value)
const onlineRatio = computed(() =>
  devices.value.length ? Math.round((onlineCount.value / devices.value.length) * 100) : 0
)
const totalTraffic = computed(() => Number(stats.rxsum) + Number(stats.txsum))

const trafficShare = computed(() => {
  if (!totalTraffic.value) return { rx: 0, tx: 0 }
  const rx = Math.round((Number(stats.rxsum) / totalTraffic.value) * 100)
  return { rx, tx: 100 - rx }
})

const donutStyle = computed(() => {
  if (!devices.value.length) {
    return 'conic-gradient(var(--border) 0 100%)'
  }
  return `conic-gradient(var(--success) 0 ${onlineRatio.value}%, var(--border) ${onlineRatio.value}% 100%)`
})

const recentDevices = computed(() =>
  [...devices.value]
    .sort((left, right) => String(right.lastActiveTime || '').localeCompare(String(left.lastActiveTime || '')))
    .slice(0, 6)
)

const networkName = (netid) => {
  const name = networks.value.find((network) => network.netid === netid)?.netname
  if (!name) return '—'
  return name === '@' ? t('network.defaultName') : name
}

const load = async () => {
  loading.value = true
  error.value = ''
  try {
    const [statData, netData, deviceData] = await Promise.all([
      post('/api/user/statistics'),
      post('/api/net/show'),
      post('/api/device/show')
    ])
    stats.netnum = Number(statData?.netnum) || 0
    stats.devnum = Number(statData?.devnum) || 0
    stats.rxsum = Number(statData?.rxsum) || 0
    stats.txsum = Number(statData?.txsum) || 0
    networks.value = netData?.nets || []
    devices.value = deviceData?.devices || []
    lastLoaded.value = new Date().toLocaleTimeString()
  } catch (err) {
    error.value = notifyError(err)
  } finally {
    loading.value = false
    initialLoading.value = false
  }
}

onMounted(load)
</script>
