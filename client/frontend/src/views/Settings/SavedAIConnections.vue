<template>
  <section class="saved-ai-connections" aria-label="AI 连接">
    <div class="connection-toolbar"><h4>已保存的连接</h4><ActionButton size="sm" :disabled="busy || loading" @click.prevent="edit()">添加连接</ActionButton></div>
    <p v-if="problem" class="connection-error" role="alert">{{ problem }} <ActionButton size="sm" icon="refresh" :disabled="busy" @click="reload">重新读取</ActionButton></p>
    <p v-if="loading">正在读取…</p>
    <p v-else-if="loaded && !catalog.items.length" class="connection-hint">尚未添加模型连接</p>
    <div class="connection-cards">
      <button v-for="item in catalog.items" :key="item.id" type="button" class="connection-card" :class="{ selected: draft?.id === item.id }" :aria-expanded="draft?.id === item.id" :disabled="busy" @click.prevent="toggle(item)">
        <span class="connection-card-title">{{ item.name }}<span v-if="catalog.defaultId === item.id" class="connection-badge">默认</span></span>
        <span class="connection-model">{{ item.model || '未选择模型' }}</span>
        <span class="connection-state" :class="{ verified: item.verified }">{{ item.verified ? '已测试' : '待测试' }}</span>
      </button>
    </div>
    <form v-if="draft" class="connection-editor" @submit.prevent="save">
      <div class="connection-editor-heading"><h4>{{ draft.id ? draft.name : '添加连接' }}</h4><ActionButton size="sm" :disabled="busy" @click.prevent="close">收起</ActionButton></div>
      <div class="connection-field"><label for="saved-ai-preset">服务商</label><select id="saved-ai-preset" v-model="selectedPreset" :disabled="busy" @change="prefill(selectedPreset)"><option value="custom">自定义连接</option><option v-for="preset in presets" :key="preset.id" :value="preset.id">{{ preset.name }}</option></select></div>
      <div class="connection-field"><label for="saved-ai-name">连接名称</label><input id="saved-ai-name" v-model="draft.name" :disabled="busy" maxlength="120" placeholder="例如：日常助手" required /></div>
      <div class="connection-field"><label for="saved-ai-url">服务地址</label><input id="saved-ai-url" v-model="draft.baseUrl" :disabled="busy" placeholder="https://…/v1" required /></div>
      <div class="connection-field"><label for="saved-ai-protocol">接口协议</label><select id="saved-ai-protocol" v-model="draft.protocol" :disabled="busy"><option v-for="item in AI_PROTOCOLS" :key="item.value" :value="item.value">{{ item.label }}</option></select></div>
      <div class="connection-field"><label for="saved-ai-key">API Key（可选）</label><SecretInput id="saved-ai-key" v-model="draft.apiKey" type="password" :disabled="busy || draft.clearKey" :placeholder="draft.apiKeySet ? '留空保留已保存密钥' : '无需认证可留空'" @input="keyOrigin = aiKeyOrigin(draft.baseUrl)" /><SwitchToggle v-if="draft.apiKeySet" v-model="draft.clearKey" label="清除已保存密钥" :disabled="busy" /></div>
      <div class="connection-field"><label>主模型</label><SearchableSelect v-model="draft.model" :disabled="busy" :options="modelOptions" placeholder="选择或输入模型 ID" search-placeholder="搜索或输入模型 ID" /></div>
      <div class="connection-field"><label>轻量任务模型</label><SearchableSelect v-model="draft.utilityModel" :disabled="busy" :options="modelOptions" placeholder="使用主模型" search-placeholder="搜索或输入模型 ID" clearable /></div>
      <div class="connection-grid"><div class="connection-field"><label for="saved-ai-temperature">Temperature</label><input id="saved-ai-temperature" v-model.number="draft.temperature" :disabled="busy" type="number" min="0" max="2" step="0.1" /></div><div class="connection-field"><label for="saved-ai-output">单次最大输出</label><input id="saved-ai-output" v-model.number="draft.maxTokens" :disabled="busy" type="number" min="1" :max="2097152" step="1" /></div></div>
      <div class="connection-actions"><ActionButton type="primary" :disabled="busy || !loaded" :loading="operation === 'save'" @click.prevent="save">保存连接</ActionButton><ActionButton :disabled="busy || !loaded || !draft.baseUrl" :loading="operation === 'models'" @click.prevent="fetchModels">获取模型</ActionButton><ActionButton :disabled="busy || !loaded || !draft.baseUrl || !draft.model" :loading="operation === 'test'" @click.prevent="test">测试连接</ActionButton><ActionButton v-if="draft.id && draft.id !== catalog.defaultId" :disabled="busy || dirty || !savedItem?.verified" @click.prevent="setDefault">设为默认</ActionButton><ActionButton v-if="draft.id && draft.id !== catalog.defaultId" type="danger" :disabled="busy" @click.prevent="removeOpen = true">删除</ActionButton></div>
      <p v-if="result" class="connection-result" :class="{ 'connection-error': !result.ok }" role="status">{{ result.message }}</p>
    </form>
    <Modal v-model:visible="removeOpen" title="删除连接？" :show-close="!busy" :close-on-esc="!busy"><p>删除后，使用此连接的对话需要重新选择模型。</p><template #footer><ActionButton :disabled="busy" @click.prevent="removeOpen = false">取消</ActionButton><ActionButton type="danger" :disabled="busy" @click.prevent="remove">删除</ActionButton></template></Modal>
  </section>
</template>

<script setup>
import SecretInput from '@/components/forms/SecretInput.vue'
// Public Full/Community. Credentials remain in memory until an explicit save.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import api from '@/api/aiConnections.js'
import { getModelCatalog } from '@/api/aiFree.js'
import ActionButton from '@/components/ui/ActionButton.vue'
import SwitchToggle from '@/components/ui/SwitchToggle.vue'
import SearchableSelect from '@/components/ui/SearchableSelect.vue'
import Modal from '@/components/feedback/Modal.vue'
import { AI_PROTOCOLS, aiKeyOrigin, buildModelSelectOptions } from './aiModelPicker.js'

const emit = defineEmits(['changed'])
const catalog = ref({ revision: '', defaultId: '', items: [] }), presets = ref([]), draft = ref(null), original = ref(''), models = ref([])
const operation = ref(''), loading = ref(false), loaded = ref(false), problem = ref(''), result = ref(null), removeOpen = ref(false), keyOrigin = ref(''), selectedPreset = ref('custom')
const busy = computed(() => Boolean(operation.value))
const dirty = computed(() => draft.value && JSON.stringify(draft.value) !== original.value)
const savedItem = computed(() => catalog.value.items.find(item => item.id === draft.value?.id))
const modelOptions = computed(() => buildModelSelectOptions(models.value, [draft.value?.model, draft.value?.utilityModel]))
const abort = new AbortController()
const options = { signal: abort.signal }
let disposed = false
watch(() => JSON.stringify(draft.value), () => { result.value = null }, { flush: 'sync' })
watch(() => [draft.value?.baseUrl, draft.value?.protocol, draft.value?.apiKey, draft.value?.clearKey], () => { models.value = [] }, { flush: 'sync' })
const blank = () => ({ id: '', name: '', baseUrl: '', protocol: 'openai-chat', model: '', utilityModel: '', temperature: 0.7, maxTokens: 8192, apiKey: '', apiKeySet: false, clearKey: false })
function edit(item) { if (busy.value) return; draft.value = { ...blank(), ...item, apiKey: '', clearKey: false }; original.value = JSON.stringify(draft.value); models.value = []; problem.value = ''; result.value = null; keyOrigin.value = ''; selectedPreset.value = 'custom' }
function toggle(item) { if (draft.value?.id === item.id) close(); else edit(item) }
function close() { if (!busy.value) { draft.value = null; models.value = []; result.value = null } }
function prefill(id) { if (id === 'custom') return; const preset = presets.value.find(value => value.id === id); if (!preset) return; edit(); selectedPreset.value = id; Object.assign(draft.value, { name: preset.name, baseUrl: preset.baseUrl, protocol: preset.protocol, model: preset.model || '', utilityModel: preset.utilityModel || '', maxTokens: preset.maxTokens || 8192 }); original.value = '' }
async function load() {
  loading.value = true; problem.value = ''
  try { const value = await api.list(options); if (disposed) return; catalog.value = value; loaded.value = true }
  catch { if (!disposed) { loaded.value = false; problem.value = '读取模型连接失败' } }
  finally { if (!disposed) loading.value = false }
}
async function reload() { close(); await load() }
function draftPayload() {
  if (!draft.value || !loaded.value) throw new Error('请重新读取连接')
  if (draft.value.id && draft.value.id !== 'legacy' && (!savedItem.value || savedItem.value.revision !== draft.value.revision)) throw new Error('连接已更改，请重新打开')
  if (!draft.value.clearKey && draft.value.apiKey && keyOrigin.value !== aiKeyOrigin(draft.value.baseUrl)) throw new Error('服务地址已更换，请重新填写密钥')
  if (draft.value.apiKeySet && !draft.value.apiKey && !draft.value.clearKey && aiKeyOrigin(savedItem.value?.baseUrl) !== aiKeyOrigin(draft.value.baseUrl)) throw new Error('服务地址已更换，请重新填写或清除密钥')
  const { id, revision, name, baseUrl, protocol, model, utilityModel, temperature, maxTokens, apiKey, clearKey } = draft.value
  return { id, revision, name, baseUrl, protocol, model, utilityModel, temperature, maxTokens,
    ...(apiKey || clearKey || !id ? { apiKey: clearKey ? '' : apiKey } : {}) }
}
async function persist() {
  const payload = { ...draftPayload(), expectedRevision: catalog.value.revision }
  if (!dirty.value && draft.value.id && draft.value.id !== 'legacy') return draft.value.id
  const previousIDs = new Set(catalog.value.items.map(item => item.id))
  const value = await api.save(payload, options)
  if (disposed) return ''
  const record = value.items.find(item => item.id === payload.id) || value.items.find(item => !previousIDs.has(item.id))
  if (!record) throw new Error('连接保存失败，请重新打开设置')
  catalog.value = value; draft.value = { ...record, apiKey: '', clearKey: false }; original.value = JSON.stringify(draft.value); keyOrigin.value = ''; emit('changed')
  return record.id
}
async function perform(name, action) {
  if (busy.value || disposed) return
  operation.value = name; problem.value = ''; result.value = null
  try { await action() } catch (error) { if (!disposed) problem.value = error?.message || '操作失败，请重试' }
  finally { if (!disposed) operation.value = '' }
}
const save = () => perform('save', async () => { await persist(); if (!disposed) result.value = { ok: true, message: '已保存' } })
const fetchModels = () => perform('models', async () => {
  const value = await api.modelsDraft(draftPayload(), options)
  if (!disposed) { models.value = value.models; result.value = { ok: true, message: `已获取 ${value.models.length} 个模型` } }
})
const test = () => perform('test', async () => {
  const payload = draftPayload()
  const id = draft.value.id
  if (!id || id === 'legacy' || dirty.value) {
    const value = await api.testDraft(payload, options)
    if (!disposed) result.value = { ok: Boolean(value.inference?.verified), message: value.inference?.verified ? '连接测试通过（未保存）' : '连接测试失败，请检查服务地址、模型和密钥' }
    return
  }
  const testedRevision = draft.value.revision
  const value = await api.test(id, options)
  if (disposed) return
  const current = await api.list(options)
  if (disposed) return
  catalog.value = current
  const record = current.items.find(item => item.id === id)
  if (!record) { draft.value = null; throw new Error('连接已删除，请重新选择') }
  if (record.revision !== testedRevision || (value.inference?.verified && !record.verified)) { loaded.value = false; throw new Error('连接已更改，请重新打开并测试') }
  draft.value = { ...record, apiKey: '', clearKey: false }; original.value = JSON.stringify(draft.value)
  result.value = { ok: record.verified, message: record.verified ? record.toolsVerified ? '连接与工具调用测试通过' : '连接测试通过，工具调用未通过' : '连接测试失败，请检查服务地址、模型和密钥' }
  emit('changed')
})
const setDefault = () => perform('default', async () => { catalog.value = await api.setDefault(draft.value.id, catalog.value.revision, options); if (!disposed) { emit('changed'); result.value = { ok: true, message: '已设为默认连接' } } })
const remove = () => perform('remove', async () => { const value = await api.remove(draft.value.id, catalog.value.revision, options); if (!disposed) { catalog.value = value; draft.value = null; removeOpen.value = false; emit('changed') } })
onMounted(() => { void load(); void getModelCatalog({}, options).then(value => { if (!disposed) presets.value = value.presets || [] }).catch(() => {}) })
onBeforeUnmount(() => { disposed = true; abort.abort(); draft.value = null })
</script>

<style scoped>
.saved-ai-connections { display: grid; gap: 16px; }
.connection-toolbar,.connection-editor-heading,.connection-card-title { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
h4 { margin: 0; font-size: var(--text-body-size); font-weight: 600; }
.connection-cards { display: grid; grid-template-columns: repeat(auto-fill,minmax(min(100%,220px),1fr)); gap: 10px; }
.connection-card { display: grid; gap: 8px; padding: 14px; text-align: left; border: 1px solid var(--border-subtle); border-radius: var(--control-radius); background: var(--bg-elevated); color: var(--text-primary); cursor: pointer; }
.connection-card.selected { border-color: var(--color-primary-500); background: var(--bg-selected); }
.connection-card-title { font-weight: 600; overflow-wrap: anywhere; padding-bottom: 8px; border-bottom: 1px solid var(--border-subtle); color: var(--text-primary); }
.connection-card { box-shadow: var(--shadow-sm); border-inline-start: 3px solid var(--border-subtle); }
.connection-card.selected { border-inline-start-color: var(--color-primary-500); }
.connection-card:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
.connection-badge { font-size: var(--text-meta-size); color: var(--status-primary-fg); flex-shrink: 0; }
.connection-model,.connection-state,.connection-hint { color: var(--text-tertiary); font-size: 12px; overflow-wrap: anywhere; }
.connection-state.verified { color: var(--status-success-fg); }
.connection-editor { display: grid; gap: 16px; padding: 18px; border: 1px solid var(--border-subtle); border-radius: var(--panel-radius); background: var(--section-surface); }
.connection-field { min-width: 0; display: grid; gap: 7px; }
.connection-field label { font-size: var(--text-body-size); color: var(--text-secondary); }
.connection-field input,.connection-field select { width: 100%; min-width: 0; padding: 10px 12px; border: 1px solid var(--border-subtle); border-radius: var(--control-radius); background: var(--bg-primary); color: var(--text-primary); }
.connection-field input:focus,.connection-field select:focus { outline: 2px solid var(--ring-primary); border-color: var(--color-primary-500); }
.connection-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; }
.connection-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.connection-result,.connection-error { margin: 0; font-size: 12px; color: var(--text-secondary); }
.connection-error { color: var(--status-danger-fg); }
@media(max-width:600px) { .connection-grid { grid-template-columns: 1fr; } .connection-editor { padding: 12px; } }
</style>
