// Shared Full/Community saved user model connections.
import { get, post, del } from '@/utils/request.js'
const path = id => `/ai/connections/${encodeURIComponent(id)}`
export default {
  list: options => get('/ai/connections', {}, options),
  save: (data, options) => post('/ai/connections', data, options),
  test: (id, options) => post(`${path(id)}/test`, {}, { timeout: 95000, ...options }),
  models: (id, options) => post(`${path(id)}/models`, {}, options),
  testDraft: (data, options) => post('/ai/connections/draft/test', data, { timeout: 95000, ...options }),
  modelsDraft: (data, options) => post('/ai/connections/draft/models', data, options),
  setDefault: (id, expectedRevision, options) => post(`${path(id)}/default`, { expectedRevision }, options),
  remove: (id, expectedRevision, options) => del(path(id), { body: { expectedRevision }, ...options }),
  behaviorDefaults: options => get('/ai/behavior-defaults', {}, options)
}
