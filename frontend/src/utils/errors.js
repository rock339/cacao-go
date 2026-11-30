import { message } from 'ant-design-vue'
import i18n from '../i18n/index'

// Backend status messages are English; map them to localized copy so no raw
// English surfaces in the UI.
const messageKeys = {
  'unexpected': 'errors.unexpected',
  'not logged in': 'errors.notLoggedIn',
  'invalid request': 'errors.invalidRequest',
  'invalid username': 'errors.invalidUsername',
  'invalid password': 'errors.invalidPassword',
  'register too often': 'errors.registerTooOften',
  'username already taken': 'errors.usernameTaken',
  'incorrect username or password': 'errors.incorrectCredentials',
  'network already exists': 'errors.networkExists',
  'network not exist': 'errors.networkNotExists',
  'permission denied': 'errors.permissionDenied',
  'registration disabled': 'errors.registrationDisabled',
  'invalid network name': 'errors.invalidNetworkName',
  'invalid dhcp': 'errors.invalidDhcp',
  'user not exists': 'errors.userNotExists',
  'cannot delete admin': 'errors.cannotDeleteAdmin',
  'invalid ip address': 'errors.invalidIP',
  'route not exists': 'errors.routeNotExists',
  'device not exists': 'errors.deviceNotExists',
  'cannot delete online device': 'errors.cannotDeleteOnlineDevice',
  'invalid inactive user threshold': 'errors.invalidThreshold',
  'database update already in progress': 'errors.geoBusy',
  'database update failed': 'errors.geoFailed',
  'device ip already in use': 'errors.ipConflict',
  'too many requests': 'errors.tooManyRequests',
  'password must be at most 72 bytes': 'errors.passwordTooLong',
  'password must not be empty': 'errors.passwordEmpty',
  'network error': 'errors.network',
  'request failed': 'errors.generic'
}

const hasCJK = (text) => /[\u4e00-\u9fff]/.test(text)

export function errorMessage(err) {
  const t = i18n.global.t
  if (err?.code === 'timeout') return t('errors.timeout')
  if (err?.code === 'network') return t('errors.network')
  if (err?.code === 'http') {
    if (err.status === 401) return t('errors.notLoggedIn')
    if (err.status === 403) return t('errors.permissionDenied')
    if (err.status === 429) return t('errors.tooManyRequests')
    if (err.status >= 500) return t('errors.server')
    return t('errors.generic')
  }

  const raw = String(err?.message || '').trim()
  if (!raw) return t('errors.generic')
  const key = messageKeys[raw.toLowerCase()]
  if (key) return t(key)
  // Unknown but already localized messages pass through; anything English falls
  // back to a localized generic message instead of leaking to the user.
  if (hasCJK(raw)) return raw
  return t('errors.generic')
}

export function notifyError(err) {
  const text = errorMessage(err)
  message.error(text)
  return text
}
