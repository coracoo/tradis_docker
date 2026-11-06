<template>
  <div class="deployment-default-fields">
    <div v-if="!librariesOnly" class="profile-identity-grid">
      <FormField label="默认 PUID"><input v-model.number="form.puid" type="number" min="0" class="form-input" aria-label="默认 PUID" :placeholder="optionalIdentity ? '按镜像默认' : ''" :disabled="disabled" /></FormField>
      <FormField label="默认 PGID"><input v-model.number="form.pgid" type="number" min="0" class="form-input" aria-label="默认 PGID" :placeholder="optionalIdentity ? '按镜像默认' : ''" :disabled="disabled" /></FormField>
    </div>
    <FormField v-if="!librariesOnly" label="默认时区"><input v-model.trim="form.timezone" class="form-input" placeholder="Asia/Shanghai" aria-label="默认时区" :disabled="disabled" /></FormField>
    <div class="nas-library-grid">
      <FormField v-for="field in libraryFields" :key="field.key" :label="field.label">
        <input v-model.trim="form[field.key]" class="form-input" :placeholder="field.placeholder" :aria-label="field.label" :disabled="disabled" />
        <div v-if="candidates[field.kind]?.length" class="library-candidates">
          <label v-for="path in candidates[field.kind]" :key="path" class="library-candidate">
            <input type="checkbox" :checked="splitLibraryPaths(form[field.key]).includes(path)" :disabled="disabled" @change="togglePath(field.key, path, $event.target.checked)" />
            <span>{{ path }}</span>
          </label>
        </div>
      </FormField>
    </div>
    <p class="form-hint">每类可填写多个宿主机目录，用 ; 分隔；留空不添加映射。</p>
    <FormField v-if="!librariesOnly" label="网络" hint="仅保留模板自带的 Host 网络配置。"><SwitchToggle v-model="form.allowHost" label="自动允许 Host 网络" :disabled="disabled" /></FormField>
    <template v-if="includePorts && !librariesOnly">
      <div class="profile-identity-grid">
        <FormField label="分配端口起点"><input v-model.number="form.portStart" type="number" min="1" max="65535" class="form-input" aria-label="分配端口起点" :disabled="disabled" /></FormField>
        <FormField label="分配端口终点"><input v-model.number="form.portEnd" type="number" min="1" max="65535" class="form-input" aria-label="分配端口终点" :disabled="disabled" /></FormField>
      </div>
      <FormField label="端口分配" hint="在指定范围内选择未占用的端口。"><SwitchToggle v-model="form.autoPorts" label="自动分配端口" :disabled="disabled" /></FormField>
    </template>
  </div>
</template>

<script setup>
// Shared Full / Community presentation; persistence remains with each caller.
import FormField from '@/components/forms/FormField.vue'
import SwitchToggle from '@/components/ui/SwitchToggle.vue'
import { splitLibraryPaths } from '../nasProfile.js'
const form = defineModel({ type: Object, required: true })
defineProps({ includePorts: Boolean, disabled: Boolean, optionalIdentity: Boolean, librariesOnly: Boolean, candidates: { type: Object, default: () => ({}) } })
const libraryFields = [
  { key: 'mediaPath', kind: 'media', label: '媒体目录', placeholder: '/volume1/media' },
  { key: 'photoPath', kind: 'photo', label: '照片目录', placeholder: '/volume1/photo;/volume2/photo' },
  { key: 'musicPath', kind: 'music', label: '音乐目录', placeholder: '/volume1/music' },
  { key: 'comicPath', kind: 'comic', label: '漫画目录', placeholder: '/volume1/comic' },
  { key: 'novelPath', kind: 'novel', label: '小说目录', placeholder: '/volume1/novel' }
]
function togglePath(key, path, checked) {
  const paths = splitLibraryPaths(form.value[key]).filter(item => item !== path)
  if (checked) paths.push(path)
  form.value[key] = paths.join(';')
}
</script>

<style scoped>
.deployment-default-fields { display: grid; gap: 16px; }
.profile-identity-grid, .nas-library-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.form-hint { margin: 0; color: var(--text-secondary); font-size: var(--text-meta-size); line-height: 1.8; }
.library-candidates { display: grid; gap: 8px; margin-top: 8px; }
.library-candidate { display: flex; align-items: flex-start; gap: 8px; color: var(--text-secondary); font-size: var(--text-meta-size); line-height: 1.5; }
.library-candidate input { flex: none; accent-color: var(--primary-color); margin-top: 3px; }
.library-candidate span { min-width: 0; overflow-wrap: anywhere; }
@media (max-width: 640px) { .profile-identity-grid, .nas-library-grid { grid-template-columns: 1fr; } }
</style>
