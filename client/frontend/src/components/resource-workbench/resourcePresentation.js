// Community shared: presentation helpers for local Docker resource views.
import { formatTime } from '@/utils/format.js'

export function formatResourceTime(value) {
  const formatted = formatTime(value)
  const match = /^(\d{4})-(\d{2})-(\d{2}) (\d{2}:\d{2})$/.exec(formatted)
  return match ? `${match[1].slice(2)}${match[2]}${match[3]}-${match[4]}` : '—'
}

export function formatCountEmoji(value) {
  const count = Math.max(0, Math.floor(Number(value) || 0))
  return String(count).split('').map(digit => `${digit}\uFE0F\u20E3`).join('')
}
