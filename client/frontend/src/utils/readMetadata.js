import { readEnvironmentResponseMetadata } from '@edition/request-environment'

// Keep transport provenance out of serialized API payloads and business inputs.
const provenance = new WeakMap()

export function metadataFromResponse(headers, payload, receivedAt = Date.now()) {
  const header = name => headers?.get?.(name) || ''
  const environmentMeta = readEnvironmentResponseMetadata(headers)
  const mode = header('X-Tradis-Read-Cache') || environmentMeta?.source || 'unknown'
  const bodyMeta = payload && !Array.isArray(payload) && typeof payload === 'object' ? payload : {}
  const rawAge = header('X-Tradis-Cache-Age-Ms') || bodyMeta.cache_age_ms
  const age = rawAge !== undefined && rawAge !== '' && Number.isSafeInteger(Number(rawAge)) && Number(rawAge) >= 0 ? Number(rawAge) : null
  // Remote provenance remains edition-owned; local capture time uses a shared
  // read header and must not require an environment/remote marker.
  const sourceTime = environmentMeta?.capturedAt || header('X-Tradis-Read-Captured-At')
  const parsedSourceTime = sourceTime ? Date.parse(sourceTime) : NaN
  let capturedAt = Number.isFinite(parsedSourceTime) ? parsedSourceTime : null
  if (capturedAt === null && age !== null) capturedAt = receivedAt - age
  if (capturedAt === null && typeof bodyMeta.cached === 'boolean' && Number.isFinite(bodyMeta.timestamp)) capturedAt = bodyMeta.timestamp * 1000
  if (capturedAt !== null && (capturedAt < 0 || !Number.isFinite(new Date(capturedAt).getTime()))) capturedAt = null
  return {
    receivedAt, capturedAt, ageMs: age, source: mode,
    stale: mode === 'stale' || environmentMeta?.stale === true || bodyMeta.stale === true,
    partial: bodyMeta.partial === true || header('X-Tradis-Read-Partial') === 'true',
    pending: header('X-Tradis-Read-Pending') ? header('X-Tradis-Read-Pending') === 'true' : bodyMeta.read_status?.pending,
    estimatedCaptureTime: !Number.isFinite(parsedSourceTime) && age !== null
  }
}

export function attachReadMetadata(value, meta) {
  if (value !== null && typeof value === 'object' && meta) provenance.set(value, Object.freeze({ ...meta }))
  return value
}
export function readMetadataOf(value) {
  return value !== null && typeof value === 'object' ? provenance.get(value) || null : null
}
export function combineReadMetadata(...items) {
  const known = items.filter(Boolean)
  if (!known.length) return null
  const completeTime = items.every(item => Number.isFinite(item?.capturedAt))
  return {
    source: 'aggregate',
    receivedAt: Math.max(...known.map(item => item.receivedAt || 0)),
    capturedAt: completeTime ? Math.min(...known.map(item => item.capturedAt)) : null,
    stale: known.some(item => item.stale),
    partial: known.some(item => item.partial),
    pending: known.some(item => typeof item.pending === 'boolean') ? known.some(item => item.pending === true) : undefined,
    estimatedCaptureTime: known.some(item => item.estimatedCaptureTime)
  }
}
