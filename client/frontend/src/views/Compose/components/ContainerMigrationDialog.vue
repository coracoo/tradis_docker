<template>
  <Modal v-model:visible="visible" title="迁移为 Compose" width="680px" :show-close="!submitting" :close-on-esc="!submitting">
    <div class="migration-content">
      <p v-if="loading" role="status">正在读取容器配置…</p>
      <p v-else-if="error" role="alert">{{ error }}</p>
      <template v-else-if="preview">
        <FormField label="项目名称">
          <input v-model="projectName" class="form-input" maxlength="63" aria-label="项目名称" :disabled="submitting" autocomplete="off" />
        </FormField>
        <dl class="migration-summary">
          <dt>容器</dt><dd>{{ preview.name }}</dd>
          <dt>镜像</dt><dd>{{ preview.image }}</dd>
          <dt>网络</dt><dd>{{ preview.networks.join('、') || '无' }}</dd>
          <dt>端口</dt><dd>{{ preview.ports.join('、') || '无' }}</dd>
          <dt>环境变量</dt><dd :title="(preview.environment || []).join('\n')" tabindex="0" :aria-label="(preview.environment || []).join('；')">保留 {{ preview.environmentCount }} 项</dd>
        </dl>
        <ul v-if="preview.mounts.length" class="migration-mounts" aria-label="保留的挂载">
          <li v-for="(mount, index) in editableMounts" :key="index">
            <FormField label="宿主机路径"><input v-if="mount.type === 'bind'" v-model="mount.source" class="form-input" :disabled="submitting" :aria-label="`挂载 ${index + 1} 宿主机路径`" /><span v-else>{{ mount.source || '临时目录' }}</span></FormField>
            <FormField label="容器路径"><input v-model="mount.target" class="form-input" :disabled="submitting || mount.type === 'tmpfs'" :aria-label="`挂载 ${index + 1} 容器路径`" /></FormField>
            <small>{{ mount.readOnly ? '只读' : '读写' }}</small>
          </li>
        </ul>
        <p class="migration-notice">使用本机当前镜像并固定版本，保留挂载、端口及运行状态。原容器保留为停止的恢复副本。运行中的服务会短暂中断。</p>
        <p v-if="editableMounts.length" class="migration-notice">挂载路径使用绝对路径。修改宿主机路径只改变挂载来源，不会搬移原目录数据。</p>
        <label class="migration-confirm"><input v-model="acknowledged" type="checkbox" :disabled="submitting" />已确认重要数据位于挂载目录；容器内部未挂载的文件不会复制。</label>
      </template>
    </div>
    <template #footer>
      <ActionButton :disabled="submitting" @click="visible = false">取消</ActionButton>
      <ActionButton type="primary" :loading="submitting" :disabled="!ready" @click="submit">迁移为 Compose</ActionButton>
    </template>
  </Modal>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import Modal from '@/components/feedback/Modal.vue'
import ActionButton from '@/components/ui/ActionButton.vue'
import FormField from '@/components/forms/FormField.vue'
import { compose } from '@edition/api'

const props = defineProps({ visible: Boolean, project: { type: Object, default: null } })
const emit = defineEmits(['update:visible', 'started'])
const visible = computed({ get: () => props.visible, set: value => { if (!submitting.value) emit('update:visible', value) } })
const preview = ref(null)
const editableMounts = ref([])
const projectName = ref('')
const acknowledged = ref(false)
const loading = ref(false)
const submitting = ref(false)
const error = ref('')
let controller
let generation = 0
const ready = computed(() => preview.value && !error.value && !loading.value && !submitting.value && acknowledged.value && /^[a-z0-9][a-z0-9_-]{0,62}$/.test(projectName.value) && editableMounts.value.every(mount => mount.target.startsWith('/') && (mount.type !== 'bind' || mount.source.startsWith('/'))))
watch(() => [props.visible, props.project], async ([open, project]) => {
  const current = ++generation
  controller?.abort()
  preview.value = null
  editableMounts.value = []
  acknowledged.value = false
  error.value = ''
  loading.value = false
  submitting.value = false
  if (!open || !project) return
  const id = project.containers?.[0]?.Id
  if (!id) { error.value = '未找到容器，请刷新列表后重试'; return }
  controller = new AbortController()
  loading.value = true
  projectName.value = String(project.name || '').toLowerCase().replace(/[^a-z0-9_-]/g, '-').replace(/^[^a-z0-9]+/, '').slice(0, 63)
  try {
    const result = await compose.previewContainerMigration(id, { signal: controller.signal })
    if (current === generation) {
      preview.value = result
      editableMounts.value = result.mounts.map(mount => ({ ...mount, originalTarget: mount.target }))
    }
  } catch {
    if (current === generation) error.value = '无法准备迁移，请确认容器仍存在且配置支持迁移'
  } finally { if (current === generation) loading.value = false }
}, { immediate: true })

async function submit() {
  if (!ready.value) return
  const current = generation
  const project = props.project
  submitting.value = true
  try {
    const mounts = editableMounts.value.filter(mount => mount.type !== 'tmpfs').map(({ originalTarget, source, target }) => ({ originalTarget, source, target }))
    const result = await compose.migrateContainer(project.containers[0].Id, { project: projectName.value, fingerprint: preview.value.fingerprint, acknowledgeWritableLayer: true, mounts }, { signal: controller.signal })
    if (current !== generation) return
    emit('started', { taskId: result.taskId, project, name: projectName.value })
    emit('update:visible', false)
  } catch {
    if (current === generation) error.value = '暂时无法确认迁移结果，请刷新任务列表后查看'
  } finally { if (current === generation) submitting.value = false }
}
onBeforeUnmount(() => { generation++; controller?.abort() })
</script>

<style scoped>
.migration-content { display: grid; gap: var(--spacing-4, 16px); }
.migration-summary { display: grid; grid-template-columns: 88px minmax(0, 1fr); gap: 10px 16px; margin: 0; }
.migration-summary dt, .migration-notice, .migration-mounts small { color: var(--text-secondary); }
.migration-summary dd { margin: 0; overflow-wrap: anywhere; }
.migration-mounts { padding: 0; margin: 0; list-style: none; max-height: 180px; overflow: auto; }
.migration-mounts li { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto; align-items: end; gap: 12px; padding: 8px 0; overflow-wrap: anywhere; }
.migration-mounts :deep(.form-field) { min-width: 0; margin: 0; }
.migration-mounts small { flex: none; }
.migration-notice { margin: 0; font-size: var(--text-body-size, 13px); line-height: 1.6; }
.migration-confirm { display: flex; align-items: flex-start; gap: 8px; line-height: 1.6; }
.migration-confirm input { margin-top: 5px; accent-color: var(--primary-color); }
</style>
