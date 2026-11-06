<template>
  <Modal v-model:visible="dialogVisible" title="Docker 设置" width="700px">
    <!-- 自定义 Tabs -->
    <div class="tabs">
      <SegmentedTabs v-model="activeTab" class="tab-headers" :options="tabs.map(tab => ({ value: tab.key, label: tab.label }))" aria-label="Docker 设置分类" />
      
      <!-- 注册表 -->
      <div v-if="activeTab === 'registry'" class="tab-content">
        <div class="section-header">
          <button class="btn btn-primary" @click="addRegistry">添加注册表</button>
        </div>
        
        <div class="registry-table">
          <table>
            <thead>
              <tr>
                <th>名称</th>
                <th>地址</th>
                <th>用户名</th>
                <th>密码</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(reg, registryKey) in registryForm.registries" :key="registryKey">
                <td>
                  <input 
                    v-model="reg.name" 
                    class="form-input" 
                    placeholder="名称"
                    :disabled="registryKey === 'docker.io'"
                  />
                </td>
                <td>
                  <input 
                    v-model="reg.url" 
                    class="form-input" 
                    placeholder="地址"
                    :disabled="registryKey === 'docker.io'"
                  />
                </td>
                <td>
                  <input v-model="reg.username" class="form-input" placeholder="可选" />
                </td>
                <td>
                  <SecretInput v-model="reg.password" type="password" class="form-input" :placeholder="reg.passwordSet ? '已保存，留空保留' : '可选'" />
                  <label v-if="reg.passwordSet" class="form-hint"><SwitchToggle v-model="reg.clearPassword" aria-label="清除仓库密码" />清除已保存密码</label>
                </td>
                <td>
                  <button 
                    v-if="registryKey !== 'docker.io'"
                    class="btn btn-text danger"
                    @click="removeRegistry(registryKey)"
                  >
                    删除
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        
        <div class="form-actions">
          <button class="btn btn-primary" @click="saveRegistries">保存注册表</button>
        </div>
      </div>
      
      <!-- 镜像加速 -->
      <div v-if="activeTab === 'mirrors'" class="tab-content">
        <p v-if="loadError" class="proxy-error" role="alert">{{ loadError }}</p>
        <div class="form-group">
          <label class="form-label">Docker Hub 加速地址</label>
          <textarea
            v-model="mirrorForm.mirrors"
            rows="4"
            class="form-textarea"
            data-tour="mirror-input"
            placeholder="每行一个 Docker Hub 加速地址"
          />
        </div>
        
        <RegistryMirrorList v-if="dialogVisible" :hub-mirrors="mirrorForm.mirrors"
          :environment-id="environmentId" @add="addMirror" />
        
        <div class="form-actions">
          <p v-if="proxyMetadata.platform === 'qnap' && proxyMetadata.can_update_mirrors === false" class="proxy-notice">此设备的镜像加速配置需在 Container Station 中管理。</p>
          <button class="btn btn-primary" :disabled="!proxyReady || proxyMetadata.can_update_mirrors === false" @click="saveMirrors">保存 Docker Hub 配置</button>
        </div>
      </div>
      
      <!-- 代理设置 -->
      <div v-if="activeTab === 'proxy'" class="tab-content">
        <p v-if="proxyMetadata.platform === 'qnap'" class="proxy-notice" role="status">
          QNAP Container Station · {{ proxyMetadata.pending_restart ? '配置已保存，等待重启生效' : '保存后需重启 Container Station 生效' }}
        </p>
        <p v-if="loadError" class="proxy-error" role="alert">{{ loadError }}</p>
        <div class="form-group">
          <SwitchToggle v-model="proxyForm.enabled" label="启用代理" :disabled="!proxyReady || proxyLoading || proxySaving" />
        </div>
        
        <template v-if="proxyForm.enabled">
          <FormField label="HTTP 代理">
            <input v-model="proxyForm.http" :disabled="!proxyReady || proxySaving" autocomplete="off" placeholder="例如: http://192.168.1.1:7890" />
          </FormField>
          <FormField label="HTTPS 代理">
            <input v-model="proxyForm.https" :disabled="!proxyReady || proxySaving" autocomplete="off" placeholder="例如: http://192.168.1.1:7890" />
          </FormField>
          <FormField label="不代理的地址">
            <input v-model="proxyForm.no" :disabled="!proxyReady || proxySaving" placeholder="例如: localhost,127.0.0.1,.local" />
          </FormField>
        </template>
        
        <div class="form-actions">
          <ActionButton v-if="loadError" icon="refresh" :loading="proxyLoading" @click="loadSettings">重试</ActionButton>
          <ActionButton type="primary" icon="save" :loading="proxySaving" :disabled="!proxyReady || proxyLoading" @click="saveProxy">保存</ActionButton>
        </div>
      </div>
    </div>
  </Modal>
</template>

<script setup>
import SecretInput from '@/components/forms/SecretInput.vue'
import SwitchToggle from '@/components/ui/SwitchToggle.vue'
import { ref, computed, watch, onBeforeUnmount } from 'vue'
import ActionButton from '@/components/ui/ActionButton.vue'
import FormField from '@/components/forms/FormField.vue'
import { api } from '@/utils/request.js'
import { getRegistries, updateRegistries } from '@/api/imageRegistry.js'
import Modal from '@/components/feedback/Modal.vue'
import SegmentedTabs from '@/components/ui/SegmentedTabs.vue'
import { useUiStore } from '@/stores/ui.js'
import { useEnvironmentContext } from '@/composables/useEnvironmentContext.js'
import RegistryMirrorList from './RegistryMirrorList.vue'

const props = defineProps({
  modelValue: {
    type: Boolean,
    default: false
  },
  initialTab: {
    type: String,
    default: 'registry',
    validator: (value) => ['registry', 'mirrors', 'proxy'].includes(value)
  }
})

const emit = defineEmits(['update:modelValue'])
const uiStore = useUiStore()
const { environmentId } = useEnvironmentContext()

const dialogVisible = computed({
  get: () => props.modelValue,
  set: (val) => emit('update:modelValue', val)
})

const tabs = [
  { key: 'registry', label: '注册表' },
  { key: 'mirrors', label: '镜像加速' },
  { key: 'proxy', label: '代理设置' }
]

const activeTab = ref(props.initialTab)

// 注册表
const registryForm = ref({
  registries: {
    'docker.io': {
      name: 'Docker Hub',
      url: 'docker.io',
      username: '',
      password: ''
    }
  }
})

const mirrorForm = ref({
  mirrors: ''
})

const proxyForm = ref({
  enabled: false,
  http: '',
  https: '',
  no: ''
})
const proxyMetadata = ref({})
const proxyReady = ref(false)
const proxyLoading = ref(false)
const proxySaving = ref(false)
const loadError = ref('')
let requestScope = 0
let requestController = null
const requestOptions = () => ({ environmentId: environmentId.value, signal: requestController?.signal, timeout: 55000 })

// 添加镜像到列表
const addMirror = (url) => {
  const current = mirrorForm.value.mirrors
    .split('\n')
    .map(line => line.trim())
    .filter(line => line)
  if (!current.includes(url)) {
    current.push(url)
    mirrorForm.value.mirrors = current.join('\n')
    uiStore.toastSuccess('已添加')
  } else {
    uiStore.toastWarning('该镜像已存在')
  }
}

// 添加注册表
const addRegistry = () => {
  const key = 'registry-' + Date.now()
  registryForm.value.registries[key] = {
    name: '',
    url: '',
    username: '',
    password: ''
  }
}

// 删除注册表
const removeRegistry = (key) => {
  if (key === 'docker.io') {
    uiStore.toastWarning('不能删除默认仓库')
    return
  }
  delete registryForm.value.registries[key]
}

// 保存注册表
const saveRegistries = async () => {
  try {
    // 验证
    for (const [key, reg] of Object.entries(registryForm.value.registries)) {
      if (!reg.name.trim()) {
        uiStore.toastWarning('注册表名称不能为空')
        return
      }
      if (!reg.url.trim()) {
        uiStore.toastWarning('注册表地址不能为空')
        return
      }
    }
    
    await updateRegistries({ registries: registryForm.value.registries })
    uiStore.toastSuccess('注册表配置已保存')
    dialogVisible.value = false
  } catch (error) {
    console.error('保存注册表失败:', error)
    uiStore.toastError('保存失败: ' + (error.message || '未知错误'))
  }
}

// 加载配置
const loadSettings = async () => {
  requestController?.abort()
  requestController = new AbortController()
  const scope = ++requestScope
  proxyReady.value = false
  proxyLoading.value = true
  proxySaving.value = false
  proxyMetadata.value = {}
  proxyForm.value = { enabled: false, http: '', https: '', no: '' }
  loadError.value = ''
  try {
    // 加载代理和镜像加速配置
    const proxyData = await api.images.getProxy(requestOptions())
    if (scope !== requestScope || !dialogVisible.value) return
    if (proxyData) {
      proxyMetadata.value = proxyData
      // 镜像加速
      if (proxyData['registry-mirrors']) {
        mirrorForm.value.mirrors = proxyData['registry-mirrors'].join('\n')
      }
      // 代理
      proxyForm.value.enabled = proxyData.enabled || false
      proxyForm.value.http = proxyData['HTTP Proxy'] || ''
      proxyForm.value.https = proxyData['HTTPS Proxy'] || ''
      proxyForm.value.no = proxyData['No Proxy'] || (!proxyData.enabled ? proxyData.default_no_proxy : '') || ''
      proxyReady.value = proxyData.can_update_proxy !== false
      if (!proxyReady.value) loadError.value = proxyData.message || '设备暂不可用，请恢复连接后重试'
    }
  } catch (error) {
    if (scope === requestScope && !requestController?.signal.aborted) loadError.value = error.message || '读取代理配置失败，请重试'
  } finally {
    if (scope === requestScope) proxyLoading.value = false
  }
  if (scope !== requestScope || !dialogVisible.value) return
  // 加载注册表配置
  try {
    const registriesData = await getRegistries()
    if (scope !== requestScope || !dialogVisible.value) return
    if (registriesData && registriesData.registries) {
      // 确保默认仓库存在
      if (!registriesData.registries['docker.io']) {
        registriesData.registries['docker.io'] = {
          name: 'Docker Hub',
          url: 'docker.io',
          username: '',
          password: ''
        }
      }
      registryForm.value.registries = registriesData.registries
    }
  } catch {
    // Keep the default registry until the configuration is available.
  }
}

// 保存镜像加速
const saveMirrors = async () => {
  try {
    const mirrors = mirrorForm.value.mirrors
      .split('\n')
      .map(line => line.trim())
      .filter(line => line)
    
    await api.images.updateProxy({ 
      'registry-mirrors': mirrors 
    })
    uiStore.toastSuccess('镜像加速配置已保存，请重启 Docker 服务以生效')
    dialogVisible.value = false
  } catch (error) {
    console.error('保存失败:', error)
    uiStore.toastError('保存失败: ' + (error.message || '未知错误'))
  }
}

// 保存代理设置
const saveProxy = async () => {
  if (!proxyReady.value || proxyLoading.value || proxySaving.value) return
  const scope = requestScope
  proxySaving.value = true
  try {
    const config = {
      enabled: proxyForm.value.enabled,
      'HTTP Proxy': proxyForm.value.enabled ? proxyForm.value.http : '',
      'HTTPS Proxy': proxyForm.value.enabled ? proxyForm.value.https : '',
      'No Proxy': proxyForm.value.enabled ? proxyForm.value.no : ''
    }
    if (proxyMetadata.value.revision) config.revision = proxyMetadata.value.revision
    const result = await api.images.updateProxy(config, requestOptions())
    if (scope !== requestScope || !dialogVisible.value) return
    uiStore.toastSuccess(result?.message || '代理配置已保存，请重启 Docker 服务以生效')
    dialogVisible.value = false
  } catch (error) {
    if (scope === requestScope && !requestController?.signal.aborted) {
      uiStore.toastError('保存失败: ' + (error.message || '未知错误'))
      if (error.status === 409) { proxyReady.value = false; loadError.value = error.message }
    }
  } finally {
    if (scope === requestScope) proxySaving.value = false
  }
}

watch([dialogVisible, environmentId], ([val]) => {
  if (val) {
    activeTab.value = props.initialTab
    loadSettings()
  } else {
    requestScope++
    requestController?.abort()
  }
}, { immediate: true })
onBeforeUnmount(() => { requestScope++; requestController?.abort() })
</script>

<style scoped>
.proxy-notice, .proxy-error { font-size: var(--text-body-size); margin-bottom: var(--space-4, 16px); }
.proxy-notice { color: var(--text-secondary); }
.proxy-error { color: var(--status-danger-fg); }
/* Tabs */
.tabs {
  margin-top: -16px;
}

.tab-headers {
  display: flex;
  margin-bottom: 20px;
}

.tab-content {
  padding: 4px 0;
}

/* 表单 */
.form-group {
  margin-bottom: 16px;
}

.form-label {
  display: block;
  font-size: 0.8125rem;
  font-weight: 500;
  color: var(--text-primary);
  margin-bottom: 6px;
}

.form-input,
.form-textarea {
  width: 100%;
  padding: 10px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  background: var(--bg-secondary);
  color: var(--text-primary);
  font-size: 0.875rem;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

.form-input:focus,
.form-textarea:focus {
  outline: none;
  border-color: var(--color-primary-500);
  box-shadow: 0 0 0 3px var(--ring-primary);
}

.form-textarea {
  resize: vertical;
  min-height: 100px;
  font-family: 'JetBrains Mono', monospace;
}

.checkbox-label {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 0.875rem;
  color: var(--text-primary);
  cursor: pointer;
}

.checkbox-label input[type="checkbox"] {
  width: 16px;
  height: 16px;
}

/* 按钮 */
.btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: var(--control-height);
  padding: 0 16px;
  border-radius: 8px;
  font-size: 0.875rem;
  font-weight: 500;
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
  border: none;
}

.btn-primary {
  background: var(--action-primary-bg);
  color: var(--action-primary-fg);
}

.btn-primary:hover {
  background: var(--action-primary-hover);
}

.btn-primary:active { background: var(--action-primary-active); }

.btn-text {
  background: transparent;
  color: var(--text-secondary);
  padding: 4px 8px;
  height: auto;
}

.btn-text:hover {
  color: var(--status-danger-fg);
}

.btn-text.danger {
  color: var(--status-danger-fg);
}

.btn-text.danger:hover {
  background: var(--color-danger-100);
}

/* 区域头部 */
.section-header {
  display: flex;
  justify-content: flex-end;
  margin-bottom: 16px;
}

/* 表格 */
.registry-table {
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  overflow: hidden;
  margin-bottom: 16px;
}

.registry-table table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.875rem;
}

.registry-table th {
  box-sizing: border-box;
  height: var(--table-header-height);
  background: var(--bg-tertiary);
  padding: 10px 12px;
  text-align: left;
  font-weight: 600;
  font-size: var(--text-body-size);
  line-height: 1.5;
  color: var(--text-secondary);
  border-bottom: 1px solid var(--border-subtle);
}

.registry-table td {
  padding: 8px 12px;
  border-bottom: 1px solid var(--border-subtle);
}

.registry-table tr:last-child td {
  border-bottom: none;
}

.registry-table .form-input {
  height: 32px;
  padding: 0 8px;
  font-size: 0.8125rem;
}

/* 操作按钮 */
.form-actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 20px;
  padding-top: 16px;
  border-top: 1px solid var(--border-subtle);
}

</style>
