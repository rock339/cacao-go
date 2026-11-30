<template>
  <AppShell :title="$t('network.title')" :subtitle="$t('network.subtitle')">
    <template #actions>
      <a-button size="small" :loading="loading" @click="load">
        <template #icon><ReloadOutlined /></template>
        {{ $t('common.refresh') }}
      </a-button>
      <a-button size="small" type="primary" @click="openCreate">
        <template #icon><PlusOutlined /></template>
        {{ $t('network.add') }}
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

      <section class="summary-band">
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
            <span>{{ $t('network.broadcastOn') }}</span>
            <WifiOutlined />
          </div>
          <div class="summary-value">{{ broadcastCount }}</div>
          <div class="summary-note">{{ $t('network.broadcastNote') }}</div>
        </div>
        <div class="summary-item">
          <div class="summary-item-top">
            <span>{{ $t('dashboard.devices') }}</span>
            <DesktopOutlined />
          </div>
          <div class="summary-value">{{ devices.length }}</div>
          <div class="summary-note">{{ $t('network.deviceNote') }}</div>
        </div>
      </section>

      <div v-if="networks.length" class="network-grid">
        <article v-for="network in networks" :key="network.netid" class="network-card">
          <header class="network-card-head">
            <span class="network-badge"><ApartmentOutlined /></span>
            <div class="network-title">
              <h3>{{ displayName(network.netname) }}</h3>
              <p>NET #{{ network.netid }}</p>
            </div>
            <div class="network-head-side row-actions">
              <button type="button" class="row-action" @click="openEdit(network)">
                {{ $t('common.edit') }}
              </button>
              <a-popconfirm
                :title="$t('network.deleteConfirm')"
                :ok-text="$t('common.confirm')"
                :cancel-text="$t('common.cancel')"
                @confirm="remove(network)"
              >
                <button type="button" class="row-action danger">{{ $t('common.delete') }}</button>
              </a-popconfirm>
            </div>
          </header>

          <div class="network-body">
            <div class="network-field">
              <span>{{ $t('network.dhcp') }}</span>
              <span class="cell-mono">{{ network.dhcp || '—' }}</span>
            </div>
            <div class="network-field">
              <span>{{ $t('network.password') }}</span>
              <div class="secret-row">
                <span class="secret-value">{{
                  revealed[network.netid] ? network.password : '••••••••••'
                }}</span>
                <button
                  type="button"
                  class="icon-btn"
                  :aria-label="revealed[network.netid] ? $t('common.hidePassword') : $t('common.showPassword')"
                  @click="toggleReveal(network.netid)"
                >
                  <EyeOutlined v-if="!revealed[network.netid]" />
                  <EyeInvisibleOutlined v-else />
                </button>
                <button
                  type="button"
                  class="icon-btn"
                  :aria-label="$t('common.copyPassword')"
                  @click="copyPassword(network.password)"
                >
                  <CopyOutlined />
                </button>
              </div>
            </div>
            <div class="network-field">
              <span>{{ $t('network.lease') }}</span>
              <span class="cell-mono">{{ network.lease }} {{ $t('network.days') }}</span>
            </div>
            <div class="network-field">
              <span>{{ $t('network.broadcast') }}</span>
              <span class="status-pill" :class="network.broadcast ? 'online' : 'offline'">
                <span class="dot"></span>
                {{ network.broadcast ? $t('network.broadcastOn') : $t('network.broadcastOff') }}
              </span>
            </div>
          </div>

          <footer class="network-foot">
            <span>
              <DesktopOutlined style="margin-right: 4px" />
              <strong>{{ deviceCount(network.netid) }}</strong> {{ $t('dashboard.devices') }}
            </span>
            <span class="cell-mono">{{ network.dhcp }}</span>
          </footer>
        </article>
      </div>

      <div v-else-if="!loading" class="panel">
        <div class="panel-body">
          <EmptyState
            :icon="ApartmentOutlined"
            :title="$t('dashboard.noNetworks')"
            :description="$t('dashboard.noNetworksHint')"
          >
            <a-button type="primary" @click="openCreate">{{ $t('network.add') }}</a-button>
          </EmptyState>
        </div>
      </div>

      <a-modal
        v-model:open="dialogOpen"
        :title="editing ? $t('network.editTitle') : $t('network.createTitle')"
        :ok-text="$t('common.save')"
        :cancel-text="$t('common.cancel')"
        :confirm-loading="saving"
        :closable="!saving"
        :mask-closable="!saving"
        @ok="save"
      >
        <a-form :model="form" layout="vertical">
          <a-form-item :label="$t('network.name')" required>
            <a-input
              v-model:value="form.netname"
              :placeholder="$t('network.namePlaceholder')"
              :disabled="saving"
              :maxlength="32"
            />
          </a-form-item>
          <a-form-item :label="$t('network.password')" required>
            <a-input
              v-model:value="form.password"
              :placeholder="$t('network.passwordPlaceholder')"
              :disabled="saving"
            />
          </a-form-item>
          <a-form-item :label="$t('network.dhcp')" required>
            <a-input
              v-model:value="form.dhcp"
              :placeholder="$t('network.dhcpPlaceholder')"
              :disabled="saving"
            />
          </a-form-item>
          <div class="form-two">
            <a-form-item :label="$t('network.lease')">
              <a-input-number
                v-model:value="form.lease"
                :min="0"
                :max="36500"
                :precision="0"
                style="width: 100%"
                :disabled="saving"
              />
            </a-form-item>
            <a-form-item :label="$t('network.broadcast')">
              <a-switch v-model:checked="form.broadcast" :disabled="saving" />
            </a-form-item>
          </div>
        </a-form>
      </a-modal>
    </div>
  </AppShell>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { message } from 'ant-design-vue'
import {
  ApartmentOutlined,
  CopyOutlined,
  DesktopOutlined,
  EyeInvisibleOutlined,
  EyeOutlined,
  PlusOutlined,
  ReloadOutlined,
  WifiOutlined
} from '@ant-design/icons-vue'
import AppShell from '../components/AppShell.vue'
import EmptyState from '../components/ui/EmptyState.vue'
import { post } from '../api'
import { errorMessage, notifyError } from '../utils/errors'

const { t } = useI18n()
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const networks = ref([])
const devices = ref([])
const dialogOpen = ref(false)
const editing = ref(false)
const revealed = reactive({})
const form = reactive({
  netid: 0,
  netname: '',
  password: '',
  dhcp: '',
  broadcast: true,
  lease: 0
})

const broadcastCount = computed(() => networks.value.filter((item) => item.broadcast).length)
const deviceCount = (netid) => devices.value.filter((device) => device.netid === netid).length
const displayName = (name) => (!name || name === '@' ? t('network.defaultName') : name)

const resetForm = () => {
  Object.assign(form, {
    netid: 0,
    netname: '',
    password: '',
    dhcp: '192.168.202.0/24',
    broadcast: true,
    lease: 0
  })
}

const load = async () => {
  loading.value = true
  error.value = ''
  try {
    const [netData, deviceData] = await Promise.all([
      post('/api/net/show'),
      post('/api/device/show')
    ])
    networks.value = netData?.nets || []
    devices.value = deviceData?.devices || []
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

const toggleReveal = (netid) => {
  revealed[netid] = !revealed[netid]
}

const copyPassword = async (value) => {
  try {
    await navigator.clipboard.writeText(value)
    message.success(t('common.copied'))
  } catch {
    message.error(t('common.copyFailed'))
  }
}

const openCreate = () => {
  editing.value = false
  resetForm()
  dialogOpen.value = true
}

const openEdit = (network) => {
  editing.value = true
  Object.assign(form, {
    netid: network.netid,
    netname: network.netname,
    password: network.password,
    dhcp: network.dhcp,
    broadcast: Boolean(network.broadcast),
    lease: Number(network.lease) || 0
  })
  dialogOpen.value = true
}

const save = async () => {
  if (saving.value) return
  const name = form.netname.trim()
  if (!name || !form.password || !form.dhcp.trim()) {
    message.warning(t('network.required'))
    return
  }
  if (name !== '@' && !/^[A-Za-z0-9]{3,32}$/.test(name)) {
    message.warning(t('network.nameInvalid'))
    return
  }
  if (form.password.length < 8) {
    message.warning(t('network.passwordShort'))
    return
  }
  if (Number(form.lease) < 0 || Number(form.lease) > 36500) {
    message.warning(t('network.leaseInvalid'))
    return
  }
  saving.value = true
  try {
    const body = {
      netname: name,
      password: form.password,
      dhcp: form.dhcp.trim(),
      broadcast: form.broadcast,
      lease: Number(form.lease) || 0
    }
    if (editing.value) {
      await post('/api/net/edit', { ...body, netid: form.netid })
    } else {
      await post('/api/net/insert', body)
    }
    dialogOpen.value = false
    message.success(t('common.saved'))
    await load()
  } catch (err) {
    notifyError(err)
  } finally {
    saving.value = false
  }
}

const remove = async (network) => {
  try {
    await post('/api/net/delete', { netid: network.netid })
    message.success(t('common.deleted'))
    await load()
  } catch (err) {
    notifyError(err)
  }
}

onMounted(load)
</script>
