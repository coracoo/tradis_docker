// Public, Community-shared: status semantics never depend on the selected brand theme.
const tones = {
  success: ['running', 'online', 'connected', 'healthy', 'success', 'completed', 'used'],
  info: ['info', 'connecting', 'checking', 'loading', 'queued', 'pending', 'created', 'update', 'processing', 'deploying', 'downloading', 'health-starting', 'primary'],
  warning: ['paused', 'restarting', 'retrying', 'reconnecting', 'partial', 'degraded', 'warning', 'removing'],
  danger: ['danger', 'failed', 'error', 'unhealthy', 'disconnected', 'offline', 'dead'],
  neutral: ['neutral', 'stopped', 'exited', 'unused', 'unknown', 'not-configured', 'disabled', 'default', 'secondary', 'accent', 'idle', 'closed', 'ended', 'system', 'custom']
}

const statusTones = new Map(Object.entries(tones).flatMap(([tone, statuses]) => statuses.map(status => [status, tone])))

export function statusTone(status) {
  return statusTones.get(String(status ?? '').trim().toLowerCase()) || 'neutral'
}
