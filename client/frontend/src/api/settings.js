// 系统设置 API
import { get, post, put } from '../utils/request.js'
import { deploymentDefaultsTargetPath, deploymentDefaultsTargets } from '@edition/deployment-defaults'

/**
 * 获取系统设置
 * @returns {Promise}
 */
export const getSettings = () => {
  return get('/settings')
}

/**
 * 保存系统设置
 * @param {Object} data - 设置数据
 * @returns {Promise}
 */
export const saveSettings = (data) => {
  return post('/settings', data)
}

/**
 * 获取全局设置
 * @returns {Promise}
 */
export const getGlobalSettings = (options = {}) => {
  return get('/settings/global', {}, options)
}

export const getLANAddresses = () => get('/settings/lan-addresses', {}, { timeout: 4000 })

/**
 * 保存全局设置
 * @param {Object} data - 全局设置数据
 * @returns {Promise}
 */
export const saveGlobalSettings = (data) => {
  return post('/settings/global', data)
}

export const getKVSetting = (key) => {
  return get(`/settings/kv/${encodeURIComponent(key)}`)
}

export const setKVSetting = (key, value, options = {}) => {
  return post(`/settings/kv/${encodeURIComponent(key)}`, { value, ...options })
}

export const getDeploymentDefaults = (target = 'local') => {
  return get(deploymentDefaultsTargetPath(target))
}

export const updateDeploymentDefaults = (profile, target = 'local') => {
  return put(deploymentDefaultsTargetPath(target), profile)
}
export const listDeploymentDefaultTargets = deploymentDefaultsTargets

// 默认导出
export default {
  get: getSettings,
  save: saveSettings,
  getGlobal: getGlobalSettings,
  getLANAddresses,
  saveGlobal: saveGlobalSettings,
  getKVSetting,
  setKVSetting,
  getDeploymentDefaults,
  listDeploymentDefaultTargets,
  updateDeploymentDefaults
}
