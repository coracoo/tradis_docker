import { buildApiUrl, get, post } from '../utils/request.js'

export const getCleanupEvaluation = ({ refresh = false } = {}) => (
  get('/cleanup/evaluation', refresh ? { refresh: 'true' } : {})
)

export const getCleanupReadState = ({ refresh = false, revision = '', signal } = {}) => (
  get('/cleanup/state', {
    ...(refresh ? { refresh: 'true' } : {}),
    ...(revision ? { revision } : {})
  }, { signal })
)

export const listCleanupTasks = (params = {}) => get('/cleanup/tasks', params)

export const getCleanupTask = id => get(`/cleanup/tasks/${encodeURIComponent(id)}`)

export const startCleanupTask = payload => post('/cleanup/tasks', payload)

export const getCleanupTaskEventsUrl = id => (
  buildApiUrl(`/cleanup/tasks/${encodeURIComponent(id)}/events`)
)

export default {
  getReadState: getCleanupReadState,
  getEvaluation: getCleanupEvaluation,
  listTasks: listCleanupTasks,
  getTask: getCleanupTask,
  startTask: startCleanupTask,
  getTaskEventsUrl: getCleanupTaskEventsUrl
}
