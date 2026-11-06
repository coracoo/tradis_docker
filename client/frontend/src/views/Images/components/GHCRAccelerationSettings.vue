<template>
  <div class="ghcr-settings">
    <label class="ghcr-settings__enabled">
      <input v-model="config.enabled" type="checkbox" data-ghcr-enabled :disabled="disabled" />
      启用 GHCR 加速
    </label>
    <div class="ghcr-settings__source">
      <input v-model="config.mirror" type="url" data-ghcr-mirror aria-label="GHCR 加速源" placeholder="https://GHCR 加速源域名" maxlength="512" :disabled="disabled" />
      <button type="button" data-save-ghcr :disabled="disabled" @click="save">{{ saving ? '保存中…' : '保存 GHCR 设置' }}</button>
    </div>
    <p>保存后用于本机手动拉取、Compose 和应用部署，无需重启 Docker。仅支持公开镜像；私有镜像请关闭加速。</p>
    <p>部署使用所选源的镜像地址，原始 Compose 文件保持不变。Dockerfile 基础镜像不受此设置影响。</p>
    <p v-if="message" role="status" :class="{ 'ghcr-settings__error': failed }">{{ message }}</p>
  </div>
</template>

<script setup>
// Public shared UI for Full and Community; settings belong to the local NAS.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { getGHCRAcceleration, saveGHCRAcceleration } from '@/api/registryMirrors.js'
import { currentEnvironmentId } from '@edition/current-environment'

const props = defineProps({ environmentId: { type: String, default: 'local' }, selectedMirror: { type: String, default: '' } })
const config = ref({ enabled: false, mirror: '' })
const loading = ref(true)
const loaded = ref(false)
const saving = ref(false)
const failed = ref(false)
const message = ref('')
const disabled = computed(() => !loaded.value || loading.value || saving.value || props.environmentId !== 'local')
let controller

watch(() => props.selectedMirror, value => { if (value) { config.value.mirror = value; message.value = '已选择加速源，保存后生效' } })
watch(() => props.environmentId, async environmentId => {
  controller?.abort()
  controller = new AbortController()
  const current = controller
  config.value = { enabled: false, mirror: '' }
  loaded.value = false
  loading.value = true
  if (environmentId !== 'local' || currentEnvironmentId() !== 'local') { loading.value = false; return }
  try {
    const value = await getGHCRAcceleration({ environmentId, signal: current.signal })
    if (current.signal.aborted || currentEnvironmentId() !== 'local') return
    config.value = { enabled: value.enabled === true, mirror: props.selectedMirror || value.mirror || '' }
    loaded.value = true
  } catch (error) {
    if (!current.signal.aborted) { message.value = error.message || '读取 GHCR 设置失败'; failed.value = true }
  } finally {
    if (controller === current) loading.value = false
  }
}, { immediate: true })
onBeforeUnmount(() => controller?.abort())

async function save() {
  if (disabled.value || currentEnvironmentId() !== 'local') return
  saving.value = true
  message.value = ''
  const current = controller
  try {
    const value = await saveGHCRAcceleration({ ...config.value }, { environmentId: 'local', signal: current.signal })
    if (current.signal.aborted || currentEnvironmentId() !== 'local') return
    config.value = value
    failed.value = false
    message.value = value.enabled ? 'GHCR 加速已保存并启用' : 'GHCR 加速已关闭'
  } catch (error) {
    if (!current.signal.aborted) { failed.value = true; message.value = error.message || '保存失败' }
  } finally { saving.value = false }
}
</script>

<style scoped>
.ghcr-settings { padding: 10px 0; font-size: var(--text-body-size); }
.ghcr-settings__enabled, .ghcr-settings__source { display: flex; align-items: center; gap: 8px; margin-bottom: 8px; }
.ghcr-settings__source input { flex: 1; min-width: 0; min-height: var(--control-height); padding: 8px 12px; border: 1px solid var(--border-subtle); border-radius: var(--control-radius); background: var(--bg-elevated); color: var(--text-primary); }
.ghcr-settings__source button { min-height: var(--control-height); padding: 0 14px; border: 1px solid var(--action-primary-bg); border-radius: var(--control-radius); background: var(--action-primary-bg); color: var(--action-primary-fg); font-size: var(--text-body-size); cursor: pointer; }
.ghcr-settings__source button:hover:not(:disabled) { background: var(--action-primary-hover); }
.ghcr-settings__source button:active:not(:disabled) { background: var(--action-primary-active); }
.ghcr-settings__source button:disabled { opacity: 0.55; cursor: not-allowed; }
.ghcr-settings p { margin: 6px 0; color: var(--text-secondary); font-size: 0.75rem; }
.ghcr-settings .ghcr-settings__error { color: var(--status-danger-fg); }
</style>
