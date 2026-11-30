import {
  AndroidOutlined,
  AppleOutlined,
  DesktopOutlined,
  WindowsOutlined
} from '@ant-design/icons-vue'

export function osIcon(os = '') {
  const value = String(os).toLowerCase()
  if (value.includes('win')) return WindowsOutlined
  if (value.includes('mac') || value.includes('ios') || value.includes('darwin')) {
    return AppleOutlined
  }
  if (value.includes('android')) return AndroidOutlined
  return DesktopOutlined
}

export function regionLabel(device, fallback = '—') {
  const parts = [device?.country, device?.region].filter(Boolean)
  return parts.length ? parts.join(' · ') : fallback
}
