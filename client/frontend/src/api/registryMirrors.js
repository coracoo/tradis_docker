import { get, post, put } from '@/utils/request.js'
import { applyEnvironmentHeaders } from '@edition/request-environment'

export function checkRegistryMirror(url, { signal, environmentId = 'local' } = {}) {
  const path = '/images/mirrors/check'
  return post(path, { url }, {
    signal,
    timeout: 8000,
    headers: applyEnvironmentHeaders(path, 'POST', {}, environmentId)
  })
}

export function getGHCRAcceleration({ signal, environmentId = 'local' } = {}) {
  const path = '/images/ghcr-acceleration'
  return get(path, {}, { signal, headers: applyEnvironmentHeaders(path, 'GET', {}, environmentId) })
}

export function saveGHCRAcceleration(config, { signal, environmentId = 'local' } = {}) {
  const path = '/images/ghcr-acceleration'
  return put(path, config, { signal, headers: applyEnvironmentHeaders(path, 'PUT', {}, environmentId) })
}
