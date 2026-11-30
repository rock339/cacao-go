<template>
  <AuthShell
    :title="$t('auth.registerTitle')"
    :subtitle="$t('auth.registerSubtitle')"
    :kicker="$t('auth.brandKicker')"
  >
    <a-alert
      v-if="error"
      type="error"
      show-icon
      :message="error"
      class="auth-error"
      role="alert"
    />

    <a-form
      ref="formRef"
      class="auth-form"
      :model="form"
      :hide-required-mark="true"
      layout="vertical"
      size="large"
      :aria-busy="submitting"
      @finish="submit"
    >
      <a-form-item name="username" :rules="[{ required: true, message: $t('auth.inputUsername') }]">
        <a-input
          v-model:value="form.username"
          :placeholder="$t('auth.username')"
          :aria-label="$t('auth.username')"
          autocomplete="username"
          :disabled="submitting"
          autocapitalize="none"
          :spellcheck="false"
        />
      </a-form-item>
      <a-form-item name="password" :rules="[{ required: true, message: $t('auth.inputPassword') }]">
        <a-input-password
          v-model:value="form.password"
          :placeholder="$t('auth.password')"
          :aria-label="$t('auth.password')"
          autocomplete="new-password"
          :disabled="submitting"
        />
      </a-form-item>
      <a-form-item
        name="confirm"
        :rules="[
          { required: true, message: $t('auth.inputConfirmPassword') },
          { validator: validateConfirm }
        ]"
      >
        <a-input-password
          v-model:value="form.confirm"
          :placeholder="$t('auth.confirmPassword')"
          :aria-label="$t('auth.confirmPassword')"
          autocomplete="new-password"
          :disabled="submitting"
        />
      </a-form-item>
      <a-form-item>
        <a-button type="primary" html-type="submit" class="auth-submit" :loading="submitting">
          {{ $t('auth.register') }}
        </a-button>
      </a-form-item>
    </a-form>

    <template #foot>
      {{ $t('auth.registerFoot') }}
      <RouterLink to="/login">{{ $t('auth.toLogin') }}</RouterLink>
    </template>
  </AuthShell>
</template>

<script setup>
import { reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AuthShell from '../components/AuthShell.vue'
import { post } from '../api'
import { errorMessage } from '../utils/errors'

const router = useRouter()
const { t } = useI18n()
const formRef = ref()
const submitting = ref(false)
const error = ref('')
const form = reactive({ username: '', password: '', confirm: '' })

const validateConfirm = async (_rule, value) => {
  if (value && value !== form.password) {
    throw new Error(t('auth.passwordMismatch'))
  }
}

watch(
  () => form.password,
  () => {
    if (form.confirm) {
      formRef.value?.validateFields(['confirm']).catch(() => {})
    }
  }
)

const submit = async () => {
  if (submitting.value) return
  submitting.value = true
  error.value = ''
  try {
    const data = await post('/api/user/register', {
      username: form.username.trim(),
      password: form.password
    })
    await router.push(data?.role === 'admin' ? '/admin/users' : '/')
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.auth-error {
  margin-bottom: 16px;
}
</style>
