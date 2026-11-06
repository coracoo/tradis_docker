import { get, post } from '../utils/request.js'

export const enrichNavigation = (data) => post('/ai/navigation/enrich', data)
export const enrichNavigationByTitle = (data) => post('/ai/navigation/enrich-by-title', data)
export const enrichNavigationById = (data) => post('/ai/navigation/enrich-by-id', data)
export const generateCompose = (data, options = {}) => post('/ai/compose/generate', data, options)
export const getAILogs = (params = {}) => get('/ai/logs', params)
export const getModelCatalog = (params = {}, options = {}) => get('/ai/model-catalog', params, options)
export const listModels = (data = {}, options = {}) => post('/ai/models', data, options)
export const testAI = (data, options = {}) => post('/ai/test', data, options)

export default { enrichNavigation, enrichNavigationByTitle, enrichNavigationById, generateCompose, getLogs: getAILogs, getModelCatalog, listModels, testAI }
