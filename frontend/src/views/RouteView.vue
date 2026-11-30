<template>
  <AppShell :title="$t('route.title')" :subtitle="$t('route.subtitle')">
    <template #actions>
      <a-button size="small" :loading="loading" @click="load">
        <template #icon><ReloadOutlined /></template>
        {{ $t('common.refresh') }}
      </a-button>
      <a-button size="small" type="primary" @click="openCreate">
        <template #icon><PlusOutlined /></template>
        {{ $t('route.add') }}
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

      <section class="summary-band four">
        <div class="summary-item">
          <div class="summary-item-top">
            <span>{{ $t('route.summaryRoutes') }}</span>
            <ThunderboltOutlined />
          </div>
          <div class="summary-value">{{ routes.length }}</div>
          <div class="summary-note">{{ $t('route.summaryRoutesNote') }}</div>
        </div>
        <div class="summary-item">
          <div class="summary-item-top">
            <span>{{ $t('route.summaryNetworks') }}</span>
            <ApartmentOutlined />
          </div>
          <div class="summary-value">{{ coveredNetworks }}</div>
          <div class="summary-note">{{ $t('route.summaryNetworksNote') }}</div>
        </div>
        <div class="summary-item">
          <div class="summary-item-top">
            <span>{{ $t('route.summaryHops') }}</span>
            <NodeIndexOutlined />
          </div>
          <div class="summary-value">{{ hopCount }}</div>
          <div class="summary-note">{{ $t('route.summaryHopsNote') }}</div>
        </div>
        <div class="summary-item">
          <div class="summary-item-top">
            <span>{{ $t('route.summaryPriority') }}</span>
            <FlagOutlined />
          </div>
          <div class="summary-value">{{ topPriority }}</div>
          <div class="summary-note">{{ $t('route.summaryPriorityNote') }}</div>
        </div>
      </section>

      <div v-if="routeGroups.length" class="route-groups">
        <section v-for="group in routeGroups" :key="group.netid" class="panel">
          <header class="panel-head">
            <div>
              <h2 class="panel-title">{{ group.name }}</h2>
              <p class="panel-note">
                {{ group.routes.length }} {{ $t('route.summaryRoutes') }} ·
                {{ $t('route.groupNote') }}
              </p>
            </div>
            <span class="status-pill info">
              <span class="dot"></span>
              NET #{{ group.netid }}
            </span>
          </header>

          <div>
            <div v-for="route in group.routes" :key="route.routeid" class="route-row">
              <div class="route-flow">
                <div class="flow-node">
                  <small>{{ $t('route.source') }}</small>
                  <strong>{{ route.devaddr }}</strong>
                  <em>{{ route.devmask }}</em>
                </div>
                <ArrowRightOutlined class="flow-arrow" />
                <div class="flow-node">
                  <small>{{ $t('route.destination') }}</small>
                  <strong>{{ route.dstaddr }}</strong>
                  <em>{{ route.dstmask }}</em>
                </div>
              </div>

              <div class="route-next">
                <small>{{ $t('route.nextHopShort') }}</small>
                <strong>{{ route.nexthop }}</strong>
              </div>

              <span class="status-pill info">
                <span class="dot"></span>
                {{ route.priority }}
              </span>

              <div class="route-row-actions">
                <a-popconfirm
                  :title="$t('route.deleteConfirm')"
                  :ok-text="$t('common.confirm')"
                  :cancel-text="$t('common.cancel')"
                  @confirm="remove(route)"
                >
                  <button type="button" class="row-action danger">{{ $t('common.delete') }}</button>
                </a-popconfirm>
              </div>
            </div>
          </div>
        </section>
      </div>

      <div v-else-if="!loading" class="panel">
        <div class="panel-body">
          <EmptyState
            :icon="ThunderboltOutlined"
            :title="$t('route.emptyTitle')"
            :description="$t('route.emptyHint')"
          >
            <a-button type="primary" @click="openCreate">{{ $t('route.add') }}</a-button>
          </EmptyState>
        </div>
      </div>

      <a-modal
        v-model:open="dialogOpen"
        :title="$t('route.modalTitle')"
        :ok-text="$t('common.save')"
        :cancel-text="$t('common.cancel')"
        :confirm-loading="saving"
        :closable="!saving"
        :mask-closable="!saving"
        @ok="save"
      >
        <a-form :model="form" layout="vertical">
          <a-form-item :label="$t('route.columns.network')" required>
            <a-select
              v-model:value="form.netid"
              :placeholder="$t('route.placeholder.network')"
              :options="networkOptions"
              :disabled="saving"
            />
          </a-form-item>
          <div class="form-two">
            <a-form-item :label="$t('route.columns.devaddr')" required>
              <a-input
                v-model:value="form.devaddr"
                :placeholder="$t('route.placeholder.devaddr')"
                :disabled="saving"
              />
            </a-form-item>
            <a-form-item :label="$t('route.columns.devmask')" required>
              <a-input
                v-model:value="form.devmask"
                :placeholder="$t('route.placeholder.devmask')"
                :disabled="saving"
              />
            </a-form-item>
          </div>
          <div class="form-two">
            <a-form-item :label="$t('route.columns.dstaddr')" required>
              <a-input
                v-model:value="form.dstaddr"
                :placeholder="$t('route.placeholder.dstaddr')"
                :disabled="saving"
              />
            </a-form-item>
            <a-form-item :label="$t('route.columns.dstmask')" required>
              <a-input
                v-model:value="form.dstmask"
                :placeholder="$t('route.placeholder.dstmask')"
                :disabled="saving"
              />
            </a-form-item>
          </div>
          <div class="form-two">
            <a-form-item :label="$t('route.columns.nexthop')" required>
              <a-input
                v-model:value="form.nexthop"
                :placeholder="$t('route.placeholder.nexthop')"
                :disabled="saving"
              />
            </a-form-item>
            <a-form-item :label="$t('route.columns.priority')">
              <a-input-number
                v-model:value="form.priority"
                :min="0"
                :max="1000"
                :precision="0"
                style="width: 100%"
                :disabled="saving"
              />
            </a-form-item>
          </div>
          <div class="form-hint">{{ $t('route.hint') }}</div>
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
  ArrowRightOutlined,
  FlagOutlined,
  NodeIndexOutlined,
  PlusOutlined,
  ReloadOutlined,
  ThunderboltOutlined
} from '@ant-design/icons-vue'
import AppShell from '../components/AppShell.vue'
import EmptyState from '../components/ui/EmptyState.vue'
import { post } from '../api'
import { errorMessage, notifyError } from '../utils/errors'

const { t } = useI18n()
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const routes = ref([])
const networks = ref([])
const dialogOpen = ref(false)
const form = reactive({
  netid: undefined,
  devaddr: '',
  devmask: '',
  dstaddr: '',
  dstmask: '',
  nexthop: '',
  priority: 10
})

const networkOptions = computed(() =>
  networks.value.map((network) => ({ label: network.netname, value: network.netid }))
)

const coveredNetworks = computed(() => new Set(routes.value.map((route) => route.netid)).size)
const hopCount = computed(() => new Set(routes.value.map((route) => route.nexthop)).size)
const topPriority = computed(() =>
  routes.value.length ? Math.min(...routes.value.map((route) => Number(route.priority) || 0)) : '—'
)

const networkName = (netid) => {
  const name = networks.value.find((network) => network.netid === netid)?.netname
  if (!name) return '—'
  return name === '@' ? t('network.defaultName') : name
}

const routeGroups = computed(() => {
  const groups = new Map()
  routes.value.forEach((route) => {
    if (!groups.has(route.netid)) {
      groups.set(route.netid, {
        netid: route.netid,
        name: networkName(route.netid),
        routes: []
      })
    }
    groups.get(route.netid).routes.push(route)
  })
  return [...groups.values()].map((group) => ({
    ...group,
    routes: [...group.routes].sort((left, right) => left.priority - right.priority)
  }))
})

const resetForm = () => {
  Object.assign(form, {
    netid: networks.value[0]?.netid,
    devaddr: '',
    devmask: '',
    dstaddr: '',
    dstmask: '',
    nexthop: '',
    priority: 10
  })
}

const load = async () => {
  loading.value = true
  error.value = ''
  try {
    const [routeData, netData] = await Promise.all([
      post('/api/route/show'),
      post('/api/net/show')
    ])
    routes.value = routeData?.routes || []
    networks.value = netData?.nets || []
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

const openCreate = () => {
  resetForm()
  dialogOpen.value = true
}

const isIPv4 = (value) => {
  const octets = String(value).trim().split('.')
  return (
    octets.length === 4 &&
    octets.every((octet) => /^(0|[1-9]\d{0,2})$/.test(octet) && Number(octet) <= 255)
  )
}

const isMask = (value) => {
  if (!isIPv4(value)) return false
  const binary = String(value)
    .trim()
    .split('.')
    .map((octet) => Number(octet).toString(2).padStart(8, '0'))
    .join('')
  return /^1*0*$/.test(binary)
}

const save = async () => {
  if (saving.value) return
  if (
    !form.netid ||
    !form.devaddr.trim() ||
    !form.devmask.trim() ||
    !form.dstaddr.trim() ||
    !form.dstmask.trim() ||
    !form.nexthop.trim()
  ) {
    message.warning(t('route.required'))
    return
  }
  if (![form.devaddr, form.dstaddr, form.nexthop].every(isIPv4)) {
    message.warning(t('route.invalidIPv4'))
    return
  }
  if (![form.devmask, form.dstmask].every(isMask)) {
    message.warning(t('route.invalidMask'))
    return
  }
  saving.value = true
  try {
    await post('/api/route/insert', {
      netid: form.netid,
      devaddr: form.devaddr.trim(),
      devmask: form.devmask.trim(),
      dstaddr: form.dstaddr.trim(),
      dstmask: form.dstmask.trim(),
      nexthop: form.nexthop.trim(),
      priority: Number(form.priority) || 0
    })
    dialogOpen.value = false
    message.success(t('common.saved'))
    await load()
  } catch (err) {
    notifyError(err)
  } finally {
    saving.value = false
  }
}

const remove = async (record) => {
  try {
    await post('/api/route/delete', { routeid: record.routeid })
    message.success(t('common.deleted'))
    await load()
  } catch (err) {
    notifyError(err)
  }
}

onMounted(load)
</script>
