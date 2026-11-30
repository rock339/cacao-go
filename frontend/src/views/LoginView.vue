<template>
  <AuthShell
    :title="$t('auth.loginTitle')"
    :subtitle="$t('auth.loginSubtitle')"
    :kicker="$t('auth.welcomeBack')"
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
          autocomplete="current-password"
          :disabled="submitting"
        />
      </a-form-item>
      <a-form-item>
        <a-button type="primary" html-type="submit" class="auth-submit" :loading="submitting">
          {{ $t('auth.login') }}
        </a-button>
      </a-form-item>
    </a-form>

    <template #foot>
      {{ $t('auth.loginFoot') }}
      <RouterLink to="/register">{{ $t('auth.toRegister') }}</RouterLink>
    </template>
  </AuthShell>
</template>

<script setup>
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AuthShell from '../components/AuthShell.vue'
import { post } from '../api'
import { errorMessage } from '../utils/errors'

const router = useRouter()
const { t } = useI18n()
const submitting = ref(false)
const error = ref('')
const form = reactive({ username: '', password: '' })

const submit = async () => {
  if (submitting.value) return
  submitting.value = true
  error.value = ''
  try {
    const data = await post('/api/user/login', {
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
