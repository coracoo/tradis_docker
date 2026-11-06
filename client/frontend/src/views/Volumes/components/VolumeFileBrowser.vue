<template>
  <section class="volume-browser" aria-label="卷内文件浏览器">
    <aside class="browser-directory" aria-label="目录内容">
      <header class="browser-toolbar">
        <strong>{{ volumeName }}</strong><span v-if="readOnly" class="readonly-label">只读</span>
        <ActionButton :disabled="loading || ended || working" aria-label="刷新目录" @click="loadDirectory(directory)"><DynamicIcon name="refresh" :size="16" /></ActionButton>
      </header>
      <nav class="browser-path" aria-label="当前目录">
        <button type="button" :disabled="directory === '/' || ended || working" @click="loadDirectory(parentDirectory)"><DynamicIcon name="arrow-up" :size="15" /></button>
        <span :title="directory">{{ directory }}</span>
      </nav>
      <div class="browser-tools">
        <SearchInput v-model="query" placeholder="筛选当前目录..." />
        <input ref="uploadInput" class="upload-input" type="file" aria-label="选择上传文件" @change="uploadFile" />
        <ActionButton v-if="canWrite" :disabled="working" @click="uploadInput.click()">上传</ActionButton>
        <ActionButton v-if="canWrite" :disabled="working" @click="openOperation('mkdir')">新建文件夹</ActionButton>
      </div>
      <p v-if="uploadingName" class="browser-upload-status" role="status">正在上传 {{ uploadingName }} <button type="button" @click="writeController?.abort()">停止</button></p>
      <p v-if="directoryError" class="browser-error" role="alert">{{ directoryError }} <button v-if="!ended" type="button" :disabled="working || loading" @click="loadDirectory(requestedDirectory)">重试</button></p>
      <div class="browser-files" :aria-busy="loading">
        <p v-if="loading" class="browser-state" role="status">正在读取目录…</p>
        <p v-else-if="!filteredEntries.length" class="browser-state">{{ query ? '没有匹配的文件' : '此目录为空' }}</p>
        <div v-for="entry in shownEntries" :key="entry.name" class="browser-file" :class="{ selected: selected?.name === entry.name }">
          <button type="button" class="browser-open" :disabled="working || ended || loading" @click="openEntry(entry)"><DynamicIcon :name="entry.directory ? 'folder' : fileIcon(entry.name)" :size="19" /><FileNameText class="browser-file-name" :name="entry.name" :preserve-extension="!entry.directory" /><small>{{ entry.directory ? '文件夹' : formatSize(entry.size) }}</small></button>
          <button v-if="entry.directory && canWrite" type="button" class="folder-manage" :disabled="working || loading" :aria-label="`管理文件夹 ${entry.name}`" @click="selectDirectoryEntry(entry)"><DynamicIcon name="more-vertical" :size="16" /></button>
        </div>
        <ActionButton v-if="shownEntries.length < filteredEntries.length" class="show-more" @click="shownCount += 200">显示更多（{{ shownEntries.length }}/{{ filteredEntries.length }}）</ActionButton>
      </div>
    </aside>
    <article class="browser-preview" aria-label="文件预览">
      <header class="browser-toolbar preview-toolbar">
        <strong><FileNameText v-if="selected" :name="selected.name" :preserve-extension="!selected.directory" /><template v-else>文件预览</template></strong>
        <div v-if="selected" class="browser-file-actions">
          <a v-if="!selected.directory" :href="fileURL(true)" download class="browser-download" title="下载"><DynamicIcon name="download" :size="16" />下载</a>
          <ActionButton v-if="canEdit && !editing" :disabled="working" @click="editing = true">编辑</ActionButton>
          <template v-if="editing"><ActionButton :disabled="working" @click="cancelEditing">取消</ActionButton><ActionButton type="primary" :loading="working" :disabled="!dirty || !canEdit" @click="saveText">保存</ActionButton></template>
          <template v-else-if="canWrite">
            <ActionButton :disabled="working" @click="openOperation('rename')">重命名</ActionButton>
            <ActionButton :disabled="working" @click="openOperation('move')">移动</ActionButton>
            <ActionButton type="danger" :disabled="working" @click="deleteFile">删除</ActionButton>
          </template>
        </div>
      </header>
      <div class="browser-preview-body">
        <p v-if="!selected" class="browser-state">选择文件，在此预览、播放或管理</p>
        <p v-else-if="previewLoading" class="browser-state" role="status">正在读取文件…</p>
        <p v-else-if="previewError && !editing" class="browser-error" role="alert">{{ previewError }}</p>
        <video v-else-if="kind === 'video'" :key="selectedPath" ref="media" :src="fileURL()" controls playsinline preload="metadata" @error="mediaError" />
        <audio v-else-if="kind === 'audio'" :key="selectedPath" ref="media" :src="fileURL()" controls preload="metadata" @error="mediaError" />
        <img v-else-if="kind === 'image'" :key="selectedPath" :src="fileURL()" :alt="selected.name" @error="previewError = '图片无法预览，可下载查看'" />
        <textarea v-else-if="kind === 'text' && editing" v-model="draft" class="browser-editor" :disabled="working" :readonly="ended" spellcheck="false" aria-label="编辑文件内容" />
        <pre v-else-if="kind === 'text'" class="browser-text">{{ draft }}</pre>
        <div v-else-if="selected.directory" class="browser-state"><ActionButton @click="openEntry(selected)">打开文件夹</ActionButton></div>
        <p v-else class="browser-state">此文件请下载后打开 <a :href="fileURL(true)" download>下载文件</a></p>
      </div>
    </article>
    <Modal :visible="!!operation" :title="operationTitle" width="480px" :close-on-overlay="!working" :close-on-esc="!working" @update:visible="value => { if (!value && !working) operation = '' }">
      <FormField :label="operation === 'move' ? '目标目录' : operation === 'mkdir' ? '文件夹名称' : '新名称'" :hint="operation === 'move' ? '使用卷内路径，例如 /media/；同名文件不会覆盖。' : ''"><input v-model="operationValue" class="form-input" :disabled="working" @keydown="handleOperationKeydown" /></FormField>
      <template #footer><ActionButton :disabled="working" @click="operation = ''">取消</ActionButton><ActionButton type="primary" :loading="working" @click="applyOperation">确定</ActionButton></template>
    </Modal>
  </section>
</template>

<script setup>
// Public / Community shared. This UI never receives the helper's credentials.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import ActionButton from '@/components/ui/ActionButton.vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import SearchInput from '@/components/ui/SearchInput.vue'
import FileNameText from '@/components/ui/FileNameText.vue'
import FormField from '@/components/forms/FormField.vue'
import Modal from '@/components/feedback/Modal.vue'
import { useUiStore } from '@/stores/ui.js'
import { post } from '@/utils/request.js'
import { isComposingEvent } from '@/utils/keyboard.js'
import { BROWSER_TEXT_LIMIT, browserFilePath, browserFileURL, browserPreviewKind, normalizeBrowserDirectory, normalizeBrowserEntries, listBrowserFiles, readBrowserText, writeBrowserText, createBrowserDirectory, moveBrowserFile, removeBrowserFile, uploadBrowserFile } from '../volumeBrowser.js'

const props = defineProps({ sessionId: { type: String, required: true }, volumeName: String, readOnly: Boolean, environmentId: { type: String, default: 'local' } })
const ui = useUiStore()
const directory = ref('/'), entries = ref([]), query = ref(''), shownCount = ref(200)
const requestedDirectory = ref('/')
const selected = ref(null), selectedPath = ref(''), draft = ref(''), saved = ref(''), version = ref({})
const loading = ref(false), previewLoading = ref(false), working = ref(false), editing = ref(false), ended = ref(false)
const directoryError = ref(''), previewError = ref(''), operation = ref(''), operationValue = ref(''), media = ref(null)
const uploadInput = ref(null), uploadingName = ref('')
let disposed = false, directoryTicket = 0, previewTicket = 0, selectionTicket = 0, heartbeatTimer, heartbeatFailures = 0
let directoryController, previewController, writeController, heartbeatController
const dirty = computed(() => editing.value && draft.value !== saved.value)
const canWrite = computed(() => !props.readOnly && !ended.value)
const canEdit = computed(() => canWrite.value && kind.value === 'text' && !previewLoading.value && !previewError.value && !!(version.value.etag || version.value.lastModified))
const kind = computed(() => selected.value?.directory ? 'directory' : selected.value ? browserPreviewKind(selected.value.name) : '')
const filteredEntries = computed(() => entries.value.filter(row => row.name.toLowerCase().includes(query.value.toLowerCase())))
const shownEntries = computed(() => filteredEntries.value.slice(0, shownCount.value))
const parentDirectory = computed(() => normalizeBrowserDirectory(directory.value.split('/').filter(Boolean).slice(0, -1).join('/')))
const operationTitle = computed(() => ({ rename: '重命名', move: '移动到其他目录', mkdir: '新建文件夹' })[operation.value] || '')
const options = controller => ({ signal: controller.signal, environmentId: props.environmentId })
const active = ticket => !disposed && !ended.value && ticket === previewTicket
const fileURL = (download = false) => browserFileURL(props.sessionId, selectedPath.value, download)
function fileIcon(name) { return ({ video: 'play', audio: 'play', image: 'image', text: 'file-text' })[browserPreviewKind(name)] || 'file' }
function formatSize(value) { const size = Number(value) || 0; return size >= 1048576 ? `${(size / 1048576).toFixed(1)} MB` : size >= 1024 ? `${(size / 1024).toFixed(1)} KB` : `${size} B` }
function stopMedia() { if (media.value) { media.value.pause(); media.value.removeAttribute('src'); media.value.load() } }
async function confirmLeave() {
  if (working.value) { ui.toastInfo('文件操作正在进行，请稍后关闭'); return false }
  return !dirty.value || await ui.confirm({ title: '放弃未保存的修改', message: '当前文件有未保存的修改，确定放弃吗？', confirmText: '放弃修改', type: 'warning' })
}
function clearPreview() {
  previewTicket++; previewController?.abort(); stopMedia()
  selected.value = null; selectedPath.value = ''; draft.value = ''; saved.value = ''; version.value = {}; editing.value = false; previewError.value = ''; previewLoading.value = false
}
async function loadDirectory(path, ask = true, preservePreview = false) {
  const intent = ++selectionTicket
  if (ask && !await confirmLeave() || disposed || intent !== selectionTicket || ended.value) return
  let target
  try { target = normalizeBrowserDirectory(path) } catch (error) { ui.toastError(error.message); return }
  const ticket = ++directoryTicket
  directoryController?.abort(); directoryController = new AbortController()
  if (!preservePreview) clearPreview()
  loading.value = true; directoryError.value = ''
  requestedDirectory.value = target
  try {
    const data = await listBrowserFiles(props.sessionId, target, options(directoryController))
    if (disposed || ticket !== directoryTicket) return
    entries.value = normalizeBrowserEntries(data); directory.value = target; query.value = ''; shownCount.value = 200
  } catch (error) {
    if (!disposed && ticket === directoryTicket && !directoryController.signal.aborted) directoryError.value = error.message || '目录读取失败，请重试'
  } finally { if (!disposed && ticket === directoryTicket) loading.value = false }
}
async function openEntry(entry) {
  if (working.value || ended.value) return
  if (entry.directory) return loadDirectory(browserFilePath(directory.value, entry.name))
  const intent = ++selectionTicket
  if (!await confirmLeave() || disposed || intent !== selectionTicket) return
  clearPreview(); selected.value = entry; selectedPath.value = browserFilePath(directory.value, entry.name)
  if (kind.value !== 'text') return
  if (entry.size > BROWSER_TEXT_LIMIT) { previewError.value = '文本超过 1 MB，请下载查看'; return }
  const ticket = ++previewTicket
  previewController = new AbortController(); previewLoading.value = true
  try {
    const data = await readBrowserText(props.sessionId, selectedPath.value, options(previewController))
    if (active(ticket)) { draft.value = data.content; saved.value = data.content; version.value = data }
  } catch (error) { if (active(ticket)) previewError.value = error.message || '文件读取失败' }
  finally { if (active(ticket)) previewLoading.value = false }
}
async function selectDirectoryEntry(entry) {
  const intent = ++selectionTicket
  if (!await confirmLeave() || disposed || intent !== selectionTicket) return
  clearPreview(); selected.value = entry; selectedPath.value = normalizeBrowserDirectory(browserFilePath(directory.value, entry.name))
}
async function cancelEditing() {
  const intent = ++selectionTicket, path = selectedPath.value
  if (await confirmLeave() && !disposed && intent === selectionTicket && path === selectedPath.value) { draft.value = saved.value; editing.value = false }
}
async function saveText() {
  if (!canEdit.value || !dirty.value || working.value) return
  if (new TextEncoder().encode(draft.value).byteLength > BROWSER_TEXT_LIMIT) { ui.toastError('在线编辑上限为 1 MB'); return }
  const path = selectedPath.value
  const headers = version.value.etag ? { 'If-Match': version.value.etag } : { 'If-Unmodified-Since': version.value.lastModified }
  const entry = selected.value, text = draft.value
  const ok = await mutate(async controller => { await writeBrowserText(props.sessionId, path, text, { ...options(controller), headers }); saved.value = text; editing.value = false }, '文件已保存', false)
  if (ok && !disposed && path === selectedPath.value) await openEntry(entry)
}
function openOperation(action) { if (working.value) return; operation.value = action; operationValue.value = action === 'rename' ? selected.value?.name || '' : action === 'move' ? directory.value : '' }
function handleOperationKeydown(event) {
  if (event.key !== 'Enter' || isComposingEvent(event)) return
  event.preventDefault()
  applyOperation()
}
async function applyOperation() {
  if (!canWrite.value || working.value) return
  let target
  try {
    target = operation.value === 'move' ? browserFilePath(operationValue.value, selected.value.name) : browserFilePath(directory.value, operationValue.value.trim())
    if (selected.value?.directory && operation.value !== 'mkdir') target = normalizeBrowserDirectory(target)
    if (operation.value !== 'mkdir' && target === selectedPath.value) throw new Error('请选择其他名称或目录')
    if (operation.value !== 'move' && entries.value.some(row => row.name === operationValue.value.trim())) throw new Error('同名文件或文件夹已存在')
  } catch (error) { ui.toastError(error.message); return }
  const action = operation.value, from = selectedPath.value
  await mutate(controller => action === 'mkdir' ? createBrowserDirectory(props.sessionId, target, options(controller)) : moveBrowserFile(props.sessionId, from, target, options(controller)), action === 'mkdir' ? '文件夹已创建' : '文件已移动', true, action === 'mkdir')
}
async function deleteFile() {
  const entry = selected.value, path = selectedPath.value
  if (!entry || !canWrite.value || working.value) return
  const ok = await ui.confirm({ type: 'danger', title: entry.directory ? '删除文件夹' : '删除文件', message: `确定删除“${entry.name}”${entry.directory ? '及其中内容' : ''}吗？`, confirmText: '删除' })
  if (!ok || disposed || ended.value || path !== selectedPath.value) return
  await mutate(controller => removeBrowserFile(props.sessionId, path, options(controller)), '文件已删除')
}
async function uploadFile(event) {
  const file = event.target.files?.[0]
  event.target.value = ''
  if (!file || !canWrite.value || working.value) return
  const intent = ++selectionTicket, targetDirectory = directory.value
  if (!await confirmLeave() || disposed || ended.value || intent !== selectionTicket || targetDirectory !== directory.value) return
  let target
  try { target = browserFilePath(targetDirectory, file.name) } catch (error) { ui.toastError(error.message); return }
  if (entries.value.some(entry => entry.name === file.name)) { ui.toastError('同名文件已存在，请先重命名后再上传'); return }
  uploadingName.value = file.name
  await mutate(controller => uploadBrowserFile(props.sessionId, target, file, options(controller)), '文件已上传', false)
  uploadingName.value = ''
  if (!disposed && !ended.value) await loadDirectory(directory.value, false)
}
async function mutate(action, message, refresh = true, preservePreview = false) {
  working.value = true; writeController = new AbortController()
  try {
    await action(writeController)
    if (disposed) return false
    operation.value = ''; ui.toastSuccess(message)
    if (refresh) await loadDirectory(directory.value, false, preservePreview)
    return true
  } catch (error) {
    if (!disposed) {
      if (writeController.signal.aborted) ui.toastInfo('操作已中断，请刷新核对结果；上传可能留下不完整文件')
      else ui.toastError(error.status === 412 ? '文件或目标已变化，请刷新后重试' : error.message || '文件操作失败')
    }
    return false
  }
  finally { if (!disposed) working.value = false }
}
function mediaError() { previewError.value = '无法播放此文件，可能是浏览器不支持该编码；可下载后播放' }
async function heartbeat() {
  if (disposed || ended.value) return
  heartbeatController = new AbortController()
  try {
    await post(`/volumes/browse/${encodeURIComponent(props.sessionId)}/heartbeat`, {}, { ...options(heartbeatController), timeout: 10000 })
    if (!disposed) { heartbeatFailures = 0; heartbeatTimer = setTimeout(heartbeat, 25000) }
  } catch (error) {
    if (disposed) return
    // Network hiccups do not invalidate a still-authorized session. Retry only
    // the heartbeat; file mutations are never replayed automatically.
    if (![401, 403, 404].includes(error.status) && ++heartbeatFailures < 3) {
      heartbeatTimer = setTimeout(heartbeat, 5000)
      return
    }
    ended.value = true; directoryController?.abort(); previewController?.abort(); writeController?.abort(); stopMedia()
    loading.value = false; previewLoading.value = false; previewError.value = '文件会话已断开，请重新打开'
    directoryError.value = error.status === 401 || error.status === 403 ? '登录已失效，请重新登录后打开' : '文件会话已断开，请关闭后重新打开'
  }
}
onMounted(() => { loadDirectory('/', false); heartbeat() })
onBeforeUnmount(() => {
  disposed = true; selectionTicket++; directoryTicket++; previewTicket++
  clearTimeout(heartbeatTimer); directoryController?.abort(); previewController?.abort(); writeController?.abort(); heartbeatController?.abort(); stopMedia()
})
defineExpose({ confirmLeave })
</script>

<style scoped>
.volume-browser { display: grid; grid-template-columns: minmax(280px, 40%) minmax(0, 1fr); height: 100%; min-height: 0; color: var(--text-primary); }
.browser-directory, .browser-preview { display: flex; flex-direction: column; min-width: 0; min-height: 0; overflow: hidden; background: var(--bg-primary); }
.browser-directory { border-right: 1px solid var(--border-subtle); }
.browser-toolbar { display: flex; align-items: center; gap: 8px; min-height: var(--resource-toolbar-height, 68px); flex-shrink: 0; padding: 10px 12px; border-bottom: 1px solid var(--border-subtle); box-sizing: border-box; }
.browser-toolbar > strong { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--text-body-size); }
.readonly-label { color: var(--text-secondary); font-size: var(--text-meta-size); }
.browser-path { display: flex; align-items: center; gap: 8px; padding: 8px 12px; }
.browser-path span { overflow: auto; white-space: nowrap; font-size: var(--text-meta-size); }
.browser-path button { display: grid; place-items: center; padding: 6px; background: var(--action-secondary-bg); color: var(--text-primary); border: 1px solid var(--border-subtle); border-radius: var(--control-radius); cursor: pointer; }
.browser-path button:disabled { opacity: .4; cursor: default; }
.browser-tools { display: flex; align-items: center; gap: 6px; padding: 0 12px 10px; }
.browser-tools :deep(.search-input-wrapper) { flex: 1; min-width: 0; width: auto; }
.upload-input { display: none; }
.browser-upload-status { margin: 0 12px 8px; font-size: var(--text-meta-size); color: var(--text-secondary); overflow-wrap: anywhere; }
.browser-upload-status button { color: var(--status-danger-fg); cursor: pointer; }
.browser-files { flex: 1; min-height: 0; overflow: auto; padding: 4px 8px 12px; }
.browser-file { display: flex; align-items: center; gap: 4px; width: 100%; min-height: 44px; border-radius: var(--control-radius); }
.browser-open { display: flex; flex: 1; align-items: center; gap: 8px; min-width: 0; min-height: 44px; padding: 8px; background: transparent; color: var(--text-primary); border: 0; text-align: left; cursor: pointer; font: inherit; font-size: var(--text-body-size); }
.folder-manage { flex-shrink: 0; border: 0; border-radius: var(--control-radius); background: var(--action-secondary-bg); color: var(--text-primary); padding: 6px; cursor: pointer; }
.browser-file:hover { background: var(--bg-hover); }
.browser-file.selected { background: var(--bg-selected); }
.browser-open:disabled { opacity: .5; cursor: default; }
.browser-file-name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.browser-file small { flex-shrink: 0; color: var(--text-secondary); font-size: var(--text-meta-size); }
.browser-state { margin: auto; padding: 24px; color: var(--text-secondary); text-align: center; font-size: var(--text-body-size); }
.browser-error { margin: 8px 12px; color: var(--status-danger-fg); font-size: var(--text-body-size); }
.browser-file-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; }
.preview-toolbar { flex-wrap: wrap; }
.browser-download { display: inline-flex; align-items: center; gap: 5px; padding: 8px; color: var(--text-primary); border-radius: var(--control-radius); background: var(--action-secondary-bg); text-decoration: none; font-size: var(--text-body-size); }
.browser-preview-body { display: flex; flex: 1; min-height: 0; overflow: auto; padding: 12px; }
.browser-preview-body video, .browser-preview-body img { display: block; max-width: 100%; max-height: 100%; object-fit: contain; margin: auto; }
.browser-preview-body video { width: 100%; }
.browser-preview-body audio { width: min(100%, 640px); margin: auto; }
.browser-text, .browser-editor { flex: 1; min-width: 0; min-height: 100%; margin: 0; padding: 10px; border: 1px solid var(--border-subtle); border-radius: var(--control-radius); background: var(--bg-secondary); color: var(--text-primary); font: 13px/1.6 var(--font-mono, monospace); tab-size: 2; }
.browser-text { white-space: pre-wrap; overflow-wrap: anywhere; }
.browser-editor { resize: none; outline-color: var(--color-primary-500); }
.show-more { margin-top: 12px; }
@media (max-width: 760px) { .volume-browser { grid-template-columns: 1fr; grid-template-rows: minmax(160px, 40%) minmax(0, 1fr); } .browser-directory { border-right: 0; border-bottom: 1px solid var(--border-subtle); } .browser-toolbar { padding: 8px; } .browser-file-actions { gap: 4px; } }
</style>
