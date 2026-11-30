export function formatBytes(value) {
  const number = Number(value) || 0
  if (number < 1024) return `${number.toFixed(0)} B`
  const units = ['KB', 'MB', 'GB', 'TB', 'PB']
  let size = number
  let index = -1
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024
    index += 1
  }
  return `${size.toFixed(size >= 100 ? 0 : size >= 10 ? 1 : 2)} ${units[index]}`
}

export function formatDateTime(value) {
  if (!value) return '—'
  const normalized =
    typeof value === 'string' && /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(value)
      ? value.replace(' ', 'T')
      : value
  const date = new Date(normalized)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString()
}

export function initialOf(name) {
  const text = (name || 'C').trim()
  return text.slice(0, 1).toUpperCase()
}
