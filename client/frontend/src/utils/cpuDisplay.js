// Shared by local/remote resource views in both editions. Missing or partial
// observations are not measurements of zero; multicore values may exceed 100%.
export function formatCPUPercent(stats) {
  if (!stats || stats.cpu_sample_ready === false || stats.partial === true) return '-'
  const value = stats.cpu_percent
  if (value === null || value === undefined || value === '' || typeof value === 'boolean') return '-'
  const percent = Number(value)
  if (!Number.isFinite(percent) || percent < 0) return '-'
  return `${percent.toFixed(percent >= 10 ? 0 : 1)}%`
}
