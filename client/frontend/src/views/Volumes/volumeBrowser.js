// Public / Community shared: paths and bounded control requests for the existing volume proxy.
import request, { buildApiUrl } from '@/utils/request.js'

export const BROWSER_TEXT_LIMIT = 1 << 20
const nameCollator = new Intl.Collator('zh-CN', { numeric: true })
export function normalizeBrowserDirectory(value) {
  const parts = String(value || '/').split('/').filter(Boolean)
  if (parts.some(part => part === '..' || part === '.' || /[\\\u0000-\u001f\u007f]/.test(part))) throw new Error('目录路径无效')
  return '/' + (parts.length ? parts.join('/') + '/' : '')
}
export function browserFilePath(directory, name) {
  if (!name || name === '.' || name === '..' || /[/\\\u0000-\u001f\u007f]/.test(name)) throw new Error('文件名称无效')
  return normalizeBrowserDirectory(directory) + name
}
function browserRequestPath(session, file = '/') {
  if (!/^[a-zA-Z0-9-]{1,128}$/.test(session)) throw new Error('文件会话无效')
  const directory = String(file).endsWith('/')
  const parts = normalizeBrowserDirectory(file).split('/').filter(Boolean).map(encodeURIComponent)
  return `/volumes/browse/${session}/fb/${parts.join('/')}${directory && parts.length ? '/' : ''}`
}
export const browserFileURL = (session, file = '/', download = false) => buildApiUrl(browserRequestPath(session, file)) + (download ? '?download' : '')
export function browserPreviewKind(name) {
  const ext = String(name).split('.').pop().toLowerCase()
  if (['mp4', 'webm', 'ogv', 'm4v', 'mov'].includes(ext)) return 'video'
  if (['mp3', 'm4a', 'aac', 'wav', 'ogg', 'flac', 'opus'].includes(ext)) return 'audio'
  if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'avif', 'ico'].includes(ext)) return 'image'
  if (['txt', 'md', 'log', 'json', 'yaml', 'yml', 'toml', 'ini', 'conf', 'cfg', 'env', 'csv', 'xml', 'js', 'ts', 'css', 'py', 'go', 'sh', 'sql', 'dockerfile', 'gitignore'].includes(ext)) return 'text'
  return 'download'
}
export function normalizeBrowserEntries(data) {
  if (data?.kind !== undefined && data.kind !== 'Index' || !Array.isArray(data?.paths)) throw new Error('无法读取目录内容')
  return data.paths.filter(row => {
    try { browserFilePath('/', row.name); return true } catch { return false }
  }).map(row => ({ ...row, directory: ['Dir', 'SymlinkDir'].includes(row.path_type) }))
    .sort((a, b) => Number(b.directory) - Number(a.directory) || nameCollator.compare(a.name, b.name))
}
function control(session, file, options = {}) {
  // request() owns API base URL, panel authentication, timeout and AbortSignal.
  return request(browserRequestPath(session, file), { timeout: 35000, ...options })
}
export function listBrowserFiles(session, directory, options = {}) {
  const url = browserRequestPath(session, normalizeBrowserDirectory(directory)) + '?json'
  return request(url, { timeout: 125000, ...options }).catch(error => {
    if (error instanceof TypeError) throw new Error('目录连接中断，请重试')
    throw error
  })
}
export const readBrowserText = (session, file, options = {}) => control(session, file, { ...options, responseType: 'text-meta', maxResponseBytes: BROWSER_TEXT_LIMIT })
export const writeBrowserText = (session, file, text, options = {}) => control(session, file, { ...options, method: 'PUT', body: text, responseType: 'text', headers: { 'Content-Type': 'text/plain; charset=utf-8', ...options.headers } })
export const createBrowserDirectory = (session, directory, options = {}) => control(session, normalizeBrowserDirectory(directory), { ...options, method: 'MKCOL', responseType: 'text' })
export const removeBrowserFile = (session, file, options = {}) => control(session, file, { ...options, method: 'DELETE', responseType: 'text' })
export const uploadBrowserFile = (session, file, content, options = {}) => control(session, file, { ...options, method: 'PUT', body: content, responseType: 'text', timeout: 600000, headers: { 'Content-Type': content.type || 'application/octet-stream', 'If-None-Match': '*' } })
export function moveBrowserFile(session, from, to, options = {}) {
  const destination = new URL(browserFileURL(session, to), window.location.origin).toString()
  return control(session, from, { ...options, method: 'MOVE', responseType: 'text', headers: { Destination: destination, Overwrite: 'F' } })
}
