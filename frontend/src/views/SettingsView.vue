<template>
  <AppShell :title="$t('settings.title')" :subtitle="$t('settings.subtitle')">
    <template #actions>
      <a-button size="small" :loading="loading" @click="load">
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

      <div class="settings-grid">
        <div class="settings-stack">
          <section class="settings-card">
            <header class="settings-card-head">
              <h3>{{ $t('settings.accountTitle') }}</h3>
              <p>{{ $t('settings.accountNote') }}</p>
            </header>
            <div class="settings-card-body">
              <div class="fact-grid" style="grid-template-columns: repeat(3, minmax(0, 1fr))">
                <div>
                  <div class="fact-label">{{ $t('settings.username') }}</div>
                  <div class="fact-value">{{ account.name || '—' }}</div>
                </div>
                <div>
                  <div class="fact-label">{{ $t('settings.roleLabel') }}</div>
                  <div class="fact-value">
                    {{ account.role === 'admin' ? $t('settings.roleAdmin') : $t('settings.roleNormal') }}
                  </div>
                </div>
                <div>
                  <div class="fact-label">{{ $t('settings.registeredAt') }}</div>
                  <div class="fact-value mono">{{ formatDateTime(account.regtime) }}</div>
                </div>
              </div>
            </div>
          </section>

          <section v-if="isAdmin" class="settings-card">
            <header class="settings-card-head">
              <h3>{{ $t('settings.adminTitle') }}</h3>
              <p>{{ $t('settings.adminNote') }}</p>
            </header>
            <div class="settings-card-body">
              <div v-if="!adminLoaded" class="panel-body center" style="padding: 20px">
                <a-spin size="small" />
              </div>
              <template v-else>
                <div class="field-stack">
                  <div class="field-label">{{ $t('settings.registerTitle') }}</div>
                  <a-form layout="vertical">
                    <div class="form-row">
                      <a-form-item :label="$t('settings.openRegister')">
                        <a-switch
                          v-model:checked="admin.openreg"
                          :disabled="adminSaving.openreg"
                          @change="saveOpenRegister"
                        />
                      </a-form-item>
                      <a-form-item :label="$t('settings.registerInterval')">
                        <a-input-number
                          v-model:value="admin.reginterval"
                          :min="0"
                          :precision="0"
                          style="width: 100%"
                          :disabled="adminSaving.reginterval"
                          @change="saveRegisterInterval"
                        />
                        <div class="form-hint">{{ $t('settings.minutes') }}</div>
                      </a-form-item>
                    </div>
                  </a-form>
                </div>
                <div class="form-divider"></div>
                <div class="field-stack">
                  <div class="field-label">{{ $t('settings.autoCleanTitle') }}</div>
                  <a-form layout="vertical">
                    <div class="form-row">
                      <a-form-item :label="$t('settings.autoCleanUser')">
                        <a-switch
                          v-model:checked="admin.autoCleanUser"
                          :disabled="adminSaving.autoCleanUser"
                          @change="saveAutoClean"
                        />
                      </a-form-item>
                      <a-form-item :label="$t('settings.threshold')">
                        <a-input-number
                          v-model:value="admin.inactiveUserThreshold"
                          :min="1"
                          :precision="0"
                          style="width: 100%"
                          :disabled="adminSaving.inactiveUserThreshold"
                          @change="saveThreshold"
                        />
                        <div class="form-hint">{{ $t('settings.days') }}</div>
                      </a-form-item>
                    </div>
                    <a-popconfirm
                      :title="$t('settings.cleanConfirm')"
                      :ok-text="$t('common.confirm')"
                      :cancel-text="$t('common.cancel')"
                      @confirm="cleanInactive"
                    >
                      <a-button danger :loading="cleaning">{{ $t('settings.cleanNow') }}</a-button>
                    </a-popconfirm>
                  </a-form>
                </div>
              </template>
            </div>
          </section>
        </div>

        <div class="settings-stack">
          <section class="settings-card">
            <header class="settings-card-head">
              <h3>{{ $t('settings.changePassword') }}</h3>
              <p>{{ $t('settings.passwordNote') }}</p>
            </header>
            <div class="settings-card-body">
              <a-form :model="passwordForm" layout="vertical" @finish="changePassword">
                <a-form-item
                  name="old"
                  :rules="[{ required: true, message: $t('settings.inputOldPassword') }]"
                >
                  <a-input-password
                    v-model:value="passwordForm.old"
                    :placeholder="$t('settings.oldPassword')"
                    autocomplete="current-password"
                    :disabled="passwordSubmitting"
                  />
                </a-form-item>
                <a-form-item
                  name="new"
                  :rules="[{ required: true, message: $t('settings.inputNewPassword') }]"
                >
                  <a-input-password
                    v-model:value="passwordForm.new"
                    :placeholder="$t('settings.newPassword')"
                    autocomplete="new-password"
                    :disabled="passwordSubmitting"
                  />
                </a-form-item>
                <a-button type="primary" html-type="submit" :loading="passwordSubmitting">
                  {{ $t('settings.updatePassword') }}
                </a-button>
              </a-form>
            </div>
          </section>

          <section v-if="isAdmin" class="settings-card">
          <header class="settings-card-head">
            <h3>{{ $t('settings.geoTitle') }}</h3>
            <p>{{ $t('settings.geoNote') }}</p>
          </header>
          <div class="settings-card-body">
            <div v-if="geoLoading" class="panel-body center" style="padding: 24px">
              <a-spin size="small" />
            </div>
            <template v-else>
              <article v-for="config in geoConfigs" :key="config.type" class="geo-card">
                <header class="geo-head">
                  <div>
                    <h4>{{ config.type.toUpperCase() }}</h4>
                    <p>{{ $t(`settings.${config.type}Note`) }}</p>
                  </div>
                  <span class="status-pill" :class="geoStatusClass(config)">
                    <span class="dot"></span>
                    {{ $t(`settings.${geoStatusKey(config)}`) }}
                  </span>
                </header>
                <div class="geo-fields">
                  <div>
                    <label class="field-label" :for="`${config.type}-url`">{{
                      $t('settings.geoUrl')
                    }}</label>
                    <a-input
                      :id="`${config.type}-url`"
                      v-model:value="config.downloadURL"
                      :disabled="config.saving || config.updating"
                      :placeholder="`https://example.com/city.${config.type}`"
                      autocomplete="off"
                      spellcheck="false"
                    />
                  </div>
                  <div class="geo-inline">
                    <div>
                      <label class="field-label" :for="`${config.type}-interval`">{{
                        $t('settings.geoInterval')
                      }}</label>
                      <a-input-number
                        :id="`${config.type}-interval`"
                        v-model:value="config.updateIntervalHours"
                        :min="0"
                        :max="87600"
                        :precision="0"
                        style="width: 100%"
                        :disabled="config.saving || config.updating"
                      />
                    </div>
                    <div>
                      <div class="field-label">{{ $t('settings.lastSuccess') }}</div>
                      <div class="fact-value" style="padding-top: 6px">
                        {{ config.lastSuccessAt ? formatDateTime(config.lastSuccessAt) : $t('settings.never') }}
                      </div>
                    </div>
                  </div>
                </div>
                <div v-if="config.error" class="geo-error">{{ config.error }}</div>
                <footer class="geo-foot">
                  <span class="hint">{{ $t('settings.geoHourly') }}</span>
                  <div style="display: flex; gap: 6px">
                    <a-button
                      size="small"
                      :loading="config.saving"
                      :disabled="config.updating || !geoDirty(config)"
                      @click="saveGeo(config)"
                    >
                      {{ $t('common.save') }}
                    </a-button>
                    <a-button
                      size="small"
                      type="primary"
                      :loading="config.updating"
                      :disabled="config.saving || !config.savedURL || geoDirty(config)"
                      @click="updateGeo(config)"
                    >
                      {{ $t('settings.updateNow') }}
                    </a-button>
                  </div>
                </footer>
              </article>
            </template>
          </div>
          </section>
        </div>
      </div>
    </div>
  </AppShell>
</template>

<script setup>
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { message } from 'ant-design-vue'
import { ReloadOutlined } from '@ant-design/icons-vue'
import AppShell from '../components/AppShell.vue'
import { formatDateTime } from '../utils/format'
import { errorMessage, notifyError } from '../utils/errors'
import { post } from '../api'

const { t } = useI18n()
const loading = ref(false)
const error = ref('')
const isAdmin = ref(false)
const account = reactive({ name: '', role: 'normal', regtime: '' })
const passwordForm = reactive({ old: '', new: '' })
const passwordSubmitting = ref(false)

const geoLoading = ref(false)
const geoConfigs = ref([])

const admin = reactive({
  openreg: true,
  reginterval: 0,
  autoCleanUser: false,
  inactiveUserThreshold: 7
})
const adminLoaded = ref(false)
const adminSaving = reactive({
  openreg: false,
  reginterval: false,
  autoCleanUser: false,
  inactiveUserThreshold: false
})
const cleaning = ref(false)
let intervalTimer = null
let thresholdTimer = null

const loadAccount = async () => {
  const data = await post('/api/user/info')
  account.name = data?.name || ''
  account.role = data?.role || 'normal'
  account.regtime = data?.regtime || ''
  isAdmin.value = account.role === 'admin'
}

const loadAdmin = async () => {
  try {
    const [openReg, interval, autoClean, threshold] = await Promise.all([
      post('/api/admin/getOpenRegisterConfig'),
      post('/api/admin/getRegisterIntervalConfig'),
      post('/api/admin/getAutoCleanUserConfig'),
      post('/api/admin/getInactiveUserThresholdConfig')
    ])
    admin.openreg = Boolean(openReg?.openreg)
    admin.reginterval = Number(interval?.reginterval) || 0
    admin.autoCleanUser = Boolean(autoClean?.autoCleanUser)
    admin.inactiveUserThreshold = Number(threshold?.inactiveUserThreshold) || 7
    adminLoaded.value = true
  } catch (err) {
    notifyError(err)
  }
}

const loadGeo = async () => {
  geoLoading.value = true
  try {
    const data = await post('/api/admin/getGeoDBConfig')
    geoConfigs.value = (data?.configs || []).map((config) => ({
      ...config,
      savedURL: config.downloadURL,
      savedInterval: config.updateIntervalHours,
      saving: false,
      updating: false,
      error: ''
    }))
  } catch (err) {
    message.error(errorMessage(err))
  } finally {
    geoLoading.value = false
  }
}

const load = async () => {
  loading.value = true
  error.value = ''
  try {
    await loadAccount()
    if (isAdmin.value) {
      await Promise.all([loadAdmin(), loadGeo()])
    }
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

const changePassword = async () => {
  if (passwordSubmitting.value) return
  passwordSubmitting.value = true
  try {
    await post('/api/user/changePassword', {
      old: passwordForm.old,
      new: passwordForm.new
    })
    passwordForm.old = ''
    passwordForm.new = ''
    message.success(t('settings.passwordUpdated'))
  } catch (err) {
    notifyError(err)
  } finally {
    passwordSubmitting.value = false
  }
}

const saveOpenRegister = async () => {
  adminSaving.openreg = true
  try {
    await post('/api/admin/setOpenRegisterConfig', { openreg: admin.openreg })
    message.success(t('common.saved'))
  } catch (err) {
    admin.openreg = !admin.openreg
    notifyError(err)
  } finally {
    adminSaving.openreg = false
  }
}

const saveRegisterInterval = () => {
  window.clearTimeout(intervalTimer)
  intervalTimer = window.setTimeout(async () => {
    adminSaving.reginterval = true
    try {
      await post('/api/admin/setRegisterIntervalConfig', {
        reginterval: Number(admin.reginterval) || 0
      })
      message.success(t('common.saved'))
    } catch (err) {
      notifyError(err)
    } finally {
      adminSaving.reginterval = false
    }
  }, 800)
}

const saveAutoClean = async () => {
  adminSaving.autoCleanUser = true
  try {
    await post('/api/admin/setAutoCleanUserConfig', {
      autoCleanUser: admin.autoCleanUser
    })
    message.success(t('common.saved'))
  } catch (err) {
    admin.autoCleanUser = !admin.autoCleanUser
    notifyError(err)
  } finally {
    adminSaving.autoCleanUser = false
  }
}

const saveThreshold = () => {
  window.clearTimeout(thresholdTimer)
  thresholdTimer = window.setTimeout(async () => {
    adminSaving.inactiveUserThreshold = true
    try {
      await post('/api/admin/setInactiveUserThresholdConfig', {
        inactiveUserThreshold: Number(admin.inactiveUserThreshold) || 1
      })
      message.success(t('common.saved'))
    } catch (err) {
      notifyError(err)
    } finally {
      adminSaving.inactiveUserThreshold = false
    }
  }, 800)
}

const cleanInactive = async () => {
  cleaning.value = true
  try {
    await post('/api/admin/cleanInactiveUser')
    message.success(t('settings.cleanSuccess'))
  } catch (err) {
    notifyError(err)
  } finally {
    cleaning.value = false
  }
}

const geoDirty = (config) =>
  config.downloadURL !== config.savedURL || config.updateIntervalHours !== config.savedInterval

const geoStatusKey = (config) => {
  if (config.updating) return 'geoUpdating'
  if (config.error) return 'geoError'
  return config.savedURL && config.savedInterval > 0 ? 'geoOn' : 'geoOff'
}

const geoStatusClass = (config) => {
  if (config.error) return 'bad'
  return config.savedURL && config.savedInterval > 0 ? 'online' : 'offline'
}

const saveGeo = async (config) => {
  if (config.updateIntervalHours === null || !Number.isInteger(config.updateIntervalHours)) {
    message.error(t('settings.invalidInterval'))
    return
  }
  config.saving = true
  config.error = ''
  try {
    await post('/api/admin/setGeoDBConfig', {
      type: config.type,
      downloadURL: config.downloadURL.trim(),
      updateIntervalHours: config.updateIntervalHours
    })
    config.downloadURL = config.downloadURL.trim()
    config.savedURL = config.downloadURL
    config.savedInterval = config.updateIntervalHours
    message.success(t('common.saved'))
  } catch (err) {
    config.error = errorMessage(err)
    message.error(config.error)
  } finally {
    config.saving = false
  }
}

const updateGeo = async (config) => {
  config.updating = true
  config.error = ''
  try {
    const data = await post('/api/admin/updateGeoDB', { type: config.type })
    config.lastSuccessAt = data?.lastSuccessAt || config.lastSuccessAt
    message.success(t('settings.geoUpdated'))
  } catch (err) {
    config.error = errorMessage(err)
    message.error(config.error)
  } finally {
    config.updating = false
  }
}

onMounted(load)

onBeforeUnmount(() => {
  window.clearTimeout(intervalTimer)
  window.clearTimeout(thresholdTimer)
})
</script>
