<template>
  <section class="settings-card notification-preferences">
    <div class="card-header"><h3 class="card-title"><DynamicIcon name="bell" :size="18" /> 通知偏好</h3></div>
    <div class="card-body">
      <p v-if="preferencesLoadError" role="alert" class="form-hint">通知偏好读取失败，请重试。<ActionButton @click="loadPreferences">重试</ActionButton></p>
      <div class="form-group">
        <label class="form-label">系统内通知</label>
        <div class="checkbox-grid">
          <AnimatedCheckbox v-for="item in notificationCategoryOptions" :key="item.value" v-model="inAppCategories" :value="item.value" :label="item.label" :disabled="!preferencesLoaded" />
        </div>
        <p class="form-hint">选择在面板中保留的通知，历史记录不受影响。</p>
      </div>
      <div class="form-group">
        <label class="form-label">外部通知默认分类</label>
        <div class="checkbox-grid">
          <AnimatedCheckbox v-for="item in notificationCategoryOptions" :key="item.value" v-model="externalCategories" :value="item.value" :label="item.label" :disabled="!preferencesLoaded" />
        </div>
        <p class="form-hint">新通道默认使用这些分类；已自定义的通道保持各自选择，与系统内通知独立。</p>
      </div>
      <ActionButton type="primary" :loading="notificationSaving" :disabled="!preferencesLoaded" @click="saveNotificationSettings">保存通知偏好</ActionButton>
      <div class="notification-channels">
        <div class="notification-channels-header">
          <label class="form-label">外部通知通道</label>
          <ActionButton :disabled="channelLoadError || !preferencesLoaded" @click="openNotificationChannelDialog()">添加通道</ActionButton>
        </div>
        <p v-if="channelLoadError" role="alert" class="form-hint">通道读取失败。<ActionButton @click="loadNotificationChannels">重试</ActionButton></p>
        <p v-if="channelLoading" class="form-hint">正在读取通道…</p>
        <div v-else class="notification-channel-list">
          <div v-for="row in notificationChannelRows" :key="row.id || row.type" class="notification-channel-row">
            <div class="notification-channel-main">
              <strong>{{ row.name }}</strong>
              <span>{{ row.id ? notificationChannelTypeLabel(row.type) + ' · ' + (row.useDefaultCategories ? '使用默认分类' : notificationCategorySummary(row.categories)) : '尚未配置' }}</span>
            </div>
            <div class="notification-channel-actions">
              <SwitchToggle :model-value="!!row.enabled" :aria-label="row.name + '启用状态'" :disabled="!row.id || channelUpdating === row.id" @update:model-value="toggleNotificationChannel(row, $event)" />
              <template v-if="row.id">
                <ActionButton :disabled="channelUpdating === row.id" @click="openCustomCategories(row)">自定义通知</ActionButton>
                <button class="table-btn info" title="测试通知" :disabled="notificationChannelTesting === row.id" @click="testNotificationChannel(row)"><DynamicIcon name="send" :size="14" /></button>
                <button class="table-btn info" title="编辑" @click="openNotificationChannelDialog(row)"><DynamicIcon name="edit" :size="14" /></button>
                <button class="table-btn info" title="投递记录" @click="openNotificationDeliveryDialog(row)"><DynamicIcon name="list" :size="14" /></button>
                <button class="table-btn danger" title="删除" @click="removeNotificationChannel(row)"><DynamicIcon name="trash-2" :size="14" /></button>
              </template>
              <ActionButton v-else :disabled="channelLoadError || !preferencesLoaded" @click="openNotificationChannelDialog(null, row.type)">配置</ActionButton>
            </div>
          </div>
        </div>
      </div>
    </div>
  <Modal v-model:visible="notificationChannelDialogVisible" :title="editingNotificationChannel ? '编辑通知通道' : '添加通知通道'" width="520px">
    <div class="form-group">
      <label class="form-label">名称</label>
      <input v-model.trim="notificationChannelForm.name" class="form-input" placeholder="例如：手机通知" />
    </div>
    <div class="form-group">
      <label class="form-label">通道类型</label>
      <select v-model="notificationChannelForm.type" class="form-input">
        <option value="webhook">Webhook</option>
        <option value="wecom">企业微信机器人</option>
        <option value="ntfy">ntfy</option>
        <option value="gotify">Gotify</option>
        <option value="bark">Bark</option>
        <option value="pushplus">PushPlus（微信/企业微信）</option>
      </select>
    </div>
    <div class="form-group">
      <SwitchToggle v-model="notificationChannelForm.enabled" label="启用此通道" />
    </div>
    <template v-if="notificationChannelForm.type === 'webhook'">
      <div class="form-group"><label class="form-label">Webhook 地址</label><input v-model.trim="notificationChannelForm.url" class="form-input" placeholder="https://example.com/tradis" /></div>
      <div class="form-group"><label class="form-label">签名密钥</label><SecretInput v-model="notificationChannelForm.signingSecret" type="password" class="form-input" :placeholder="notificationChannelSecretPlaceholder" /></div>
    </template>
    <template v-else-if="notificationChannelForm.type === 'wecom'">
      <div class="form-group">
        <label class="form-label">机器人 Key</label>
        <SecretInput v-model="notificationChannelForm.wecomKey" type="password" class="form-input" :placeholder="notificationChannelSecretPlaceholder" />
        <p class="form-hint">从完整机器人 URL 中填写 key= 后的值。</p>
      </div>
      <div class="form-group"><label class="form-label">服务地址（可选，默认官方）</label><input v-model.trim="notificationChannelForm.server" class="form-input" placeholder="https://qyapi.weixin.qq.com" /></div>
    </template>
    <template v-else-if="notificationChannelForm.type === 'ntfy'">
      <div class="form-group"><label class="form-label">服务地址</label><input v-model.trim="notificationChannelForm.server" class="form-input" placeholder="https://ntfy.sh" /></div>
      <div class="form-group"><label class="form-label">Topic</label><input v-model.trim="notificationChannelForm.topic" class="form-input" placeholder="tradis" /></div>
      <div class="form-group"><label class="form-label">访问 Token</label><SecretInput v-model="notificationChannelForm.token" type="password" class="form-input" :placeholder="notificationChannelSecretPlaceholder" /></div>
    </template>
    <template v-else-if="notificationChannelForm.type === 'gotify'">
      <div class="form-group"><label class="form-label">服务地址</label><input v-model.trim="notificationChannelForm.server" class="form-input" placeholder="https://gotify.example" /></div>
      <div class="form-group"><label class="form-label">应用 Token</label><SecretInput v-model="notificationChannelForm.token" type="password" class="form-input" :placeholder="notificationChannelSecretPlaceholder" /></div>
    </template>
    <template v-else-if="notificationChannelForm.type === 'bark'">
      <div class="form-group"><label class="form-label">服务地址</label><input v-model.trim="notificationChannelForm.server" class="form-input" placeholder="https://api.day.app" /></div>
      <div class="form-group"><label class="form-label">设备密钥</label><SecretInput v-model="notificationChannelForm.deviceKey" type="password" class="form-input" :placeholder="notificationChannelSecretPlaceholder" /></div>
    </template>
    <template v-else-if="notificationChannelForm.type === 'pushplus'">
      <div class="form-group"><label class="form-label">Token</label><SecretInput v-model="notificationChannelForm.token" type="password" class="form-input" :placeholder="notificationChannelSecretPlaceholder" /></div>
      <div class="form-group"><label class="form-label">推送渠道（可选）</label>
        <select v-model.trim="notificationChannelForm.pushChannel" class="form-input">
          <option value="">微信公众号（默认）</option>
          <option value="cp">企业微信应用</option>
          <option value="webhook">企业微信群机器人</option>
        </select>
      </div>
      <div v-if="pushPlusOptionRequired(notificationChannelForm.pushChannel)" class="form-group">
        <label class="form-label">{{ pushPlusOptionLabel(notificationChannelForm.pushChannel) }}</label>
        <input v-model.trim="notificationChannelForm.pushOption" class="form-input" :placeholder="pushPlusOptionLabel(notificationChannelForm.pushChannel)" />
        <p class="form-hint">
          <template v-if="!notificationChannelForm.pushOption">需要补充{{ pushPlusOptionLabel(notificationChannelForm.pushChannel) }}；</template>该编码在 PushPlus 个人中心维护，不是机器人 Key 或 URL。
        </p>
      </div>
      <div class="form-group"><label class="form-label">服务地址（可选，默认官方）</label><input v-model.trim="notificationChannelForm.server" class="form-input" placeholder="https://www.pushplus.plus" /></div>
    </template>
    <div class="form-group">
      <SwitchToggle v-model="notificationChannelForm.useDefaultCategories" label="使用外部通知默认分类" />
      <div v-if="!notificationChannelForm.useDefaultCategories" class="checkbox-grid">
        <AnimatedCheckbox
          v-for="item in notificationCategoryOptions"
          :key="item.value"
          v-model="notificationChannelForm.categories"
          :value="item.value"
          :label="item.label"
        />
      </div>
    </div>
    <div v-if="editingNotificationChannel?.secretSet" class="form-group">
      <SwitchToggle v-model="notificationChannelForm.clearSecrets" label="清除已保存的密钥" />
    </div>
    <template #footer>
      <ActionButton :disabled="notificationChannelSaving" @click="notificationChannelDialogVisible = false">取消</ActionButton>
      <ActionButton
        type="primary"
        :loading="notificationChannelSaving"
        :disabled="notificationChannelSaving || notificationChannelSaveBlocked"
        :title="notificationChannelSaveBlocked ? '请先补充 PushPlus 渠道编码' : ''"
        @click="saveNotificationChannel"
      >保存通道</ActionButton>
    </template>
  </Modal>

  <Modal v-model:visible="notificationDeliveryDialogVisible" :title="`${notificationDeliveryChannel?.name || ''} · 投递记录`" width="680px">
    <div v-if="notificationDeliveries.length" class="notification-delivery-list">
      <div v-for="delivery in notificationDeliveries" :key="delivery.id" class="notification-delivery-row">
        <div>
          <strong>{{ notificationDeliveryStatusLabel(delivery.status) }}</strong>
          <span>{{ notificationCategorySummary([delivery.eventCategory]) }} · {{ delivery.eventType || 'general' }} · {{ delivery.attempts }} 次尝试</span>
          <small v-if="delivery.lastError">{{ delivery.lastError }}</small>
        </div>
        <time>{{ delivery.createdAt ? formatTime(delivery.createdAt) : '-' }}</time>
      </div>
    </div>
    <p v-else class="form-hint">暂无投递记录。</p>
    <template #footer><ActionButton @click="notificationDeliveryDialogVisible = false">关闭</ActionButton></template>
  </Modal>
    <Modal v-model:visible="customCategoriesVisible" :title="(customChannel?.name || '') + ' · 自定义通知'" width="520px">
      <SwitchToggle v-model="customUseDefault" label="使用外部通知默认分类" />
      <p v-if="customUseDefault" class="form-hint">{{ notificationCategorySummary(externalCategories) }}</p>
      <div v-else class="checkbox-grid">
        <AnimatedCheckbox v-for="item in notificationCategoryOptions" :key="item.value" v-model="customCategories" :value="item.value" :label="item.label" />
      </div>
      <template #footer>
        <ActionButton @click="customCategoriesVisible = false">取消</ActionButton>
        <ActionButton type="primary" :disabled="!!channelUpdating" @click="saveCustomCategories">保存</ActionButton>
      </template>
    </Modal>
  </section>
</template>

<script setup>
import SecretInput from '@/components/forms/SecretInput.vue'
// Shared public notification UI; NAS categories are only included in Full builds.
import { computed, onMounted, ref } from 'vue'
import system from '@/api/system.js'
import settings from '@/api/settings.js'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import ActionButton from '@/components/ui/ActionButton.vue'
import SwitchToggle from '@/components/ui/SwitchToggle.vue'
import AnimatedCheckbox from '@/components/ui/AnimatedCheckbox.vue'
import Modal from '@/components/feedback/Modal.vue'
import { useToast } from '@/composables/useToast.js'
import { useUiStore } from '@/stores/ui.js'
import { formatTime } from '@/utils/format.js'
import { buildPushPlusConfig, normalizePushPlusChannel, pushPlusOptionLabel, pushPlusOptionMissing, pushPlusOptionRequired } from './notificationChannelForm.js'
const toast = useToast()
const uiStore = useUiStore()
const isFullEdition = __TRADIS_EDITION__ === 'full'
const defaultNotificationCategories = ['deploy_task', 'git_task', 'navigation_task', 'volume_backup_task', ...(isFullEdition ? ['app_protection_task', 'nas_butler_task'] : []), 'system']
const notificationCategoryOptions = [
  { value: 'deploy_task', label: '部署任务' },
  { value: 'git_task', label: 'Git 任务' },
  { value: 'navigation_task', label: '导航任务' },
  { value: 'volume_backup_task', label: '卷备份任务' },
  ...(isFullEdition ? [{ value: 'app_protection_task', label: '应用保护任务' }, { value: 'nas_butler_task', label: 'NAS 管家' }] : []),
  { value: 'system', label: '系统通知' }
]

const notificationChannelTypeOptions = {
  webhook: 'Webhook',
  wecom: '企业微信机器人',
  ntfy: 'ntfy',
  gotify: 'Gotify',
  bark: 'Bark',
  pushplus: 'PushPlus'
}

function createNotificationChannelForm(channel = null) {
  const config = channel?.config || {}
  const rawPushChannel = String(config.channel || '').trim()
  return {
    name: channel?.name || '',
    type: channel?.type || 'webhook',
    useDefaultCategories: channel ? channel.useDefaultCategories === true : true,
    enabled: typeof channel?.enabled === 'boolean' ? channel.enabled : true,
    categories: Array.isArray(channel?.categories)
      ? [...channel.categories]
      : [...defaultNotificationCategories],
    url: config.url || '',
    server: config.server || '',
    topic: config.topic || '',
    token: '',
    signingSecret: '',
    wecomKey: '',
    deviceKey: '',
    // 历史无效渠道值由 normalizePushPlusChannel 归一化为 webhook；
    // 其编码语义已失效，必须重新填写，不回填。
    pushChannel: normalizePushPlusChannel(rawPushChannel),
    pushOption: rawPushChannel === 'cpwebhook' ? '' : (config.option || ''),
    clearSecrets: false,
    originalType: channel?.type || 'webhook'
  }
}


const notificationSaving = ref(false)
const notificationChannels = ref([])
const notificationChannelDialogVisible = ref(false)
const editingNotificationChannel = ref(null)
const notificationChannelSaving = ref(false)
const notificationChannelTesting = ref('')
const notificationChannelForm = ref(createNotificationChannelForm())

// cp/webhook 渠道的编码是投递硬依赖，缺失时禁止保存，避免保存出必失败的通道。
const notificationChannelSaveBlocked = computed(() =>
  notificationChannelForm.value.type === 'pushplus' &&
  pushPlusOptionMissing(notificationChannelForm.value)
)
const notificationDeliveryDialogVisible = ref(false)
const notificationDeliveryChannel = ref(null)
const notificationDeliveries = ref([])

const notificationChannelSecretPlaceholder = computed(() => (
  editingNotificationChannel.value?.secretSet ? '留空表示保留已保存的密钥' : '可选'
))


const saveNotificationSettings = async () => {
  notificationSaving.value = true
  try {
    await settings.saveGlobal({
      notificationEnabledCategories: inAppCategories.value,
      notificationExternalCategories: externalCategories.value
    })
    toast.success('通知偏好已保存')
  } catch (error) {
    console.error('保存失败:', error)
    toast.error('保存失败: ' + (error.message || '未知错误'))
  } finally {
    notificationSaving.value = false
  }
}

const notificationChannelTypeLabel = (type) => notificationChannelTypeOptions[type] || type || '未知类型'

const notificationCategorySummary = (categories) => {
  const labels = (Array.isArray(categories) ? categories : [])
    .map((category) => notificationCategoryOptions.find((item) => item.value === category)?.label)
    .filter(Boolean)
  return labels.length ? labels.join('、') : '不接收任何分类'
}

const loadNotificationChannels = async () => {
  channelLoading.value = true
  try {
    const result = await system.getNotificationChannels()
    notificationChannels.value = Array.isArray(result) ? result : []
    channelLoadError.value = false
  } catch (error) {
    console.error('加载外部通知通道失败:', error)
    channelLoadError.value = true
    toast.error('加载外部通知通道失败: ' + (error.message || '未知错误'))
  } finally {
    channelLoading.value = false
  }
}

const openNotificationChannelDialog = (channel = null, type = 'webhook') => {
  editingNotificationChannel.value = channel
  notificationChannelForm.value = createNotificationChannelForm(channel)
  if (!channel) Object.assign(notificationChannelForm.value, { type, originalType: type, name: notificationChannelTypeLabel(type), categories: [...externalCategories.value] })
  notificationChannelDialogVisible.value = true
}

const buildNotificationChannelPayload = () => {
  const form = notificationChannelForm.value
  const config = {}
  const secrets = {}
  if (form.type === 'webhook') {
    config.url = form.url.trim()
    if (form.signingSecret.trim()) secrets.signing_secret = form.signingSecret.trim()
  } else if (form.type === 'wecom') {
    config.server = form.server.trim()
    if (form.wecomKey.trim()) secrets.key = form.wecomKey.trim()
  } else if (form.type === 'ntfy') {
    config.server = form.server.trim() || 'https://ntfy.sh'
    config.topic = form.topic.trim()
    if (form.token.trim()) secrets.token = form.token.trim()
  } else if (form.type === 'gotify') {
    config.server = form.server.trim()
    if (form.token.trim()) secrets.token = form.token.trim()
  } else if (form.type === 'bark') {
    config.server = form.server.trim() || 'https://api.day.app'
    if (form.deviceKey.trim()) secrets.device_key = form.deviceKey.trim()
  } else if (form.type === 'pushplus') {
    Object.assign(config, buildPushPlusConfig(form))
    if (form.token.trim()) secrets.token = form.token.trim()
  }
  const payload = {
    name: form.name.trim(),
    type: form.type,
    enabled: form.enabled,
    categories: [...form.categories],
    useDefaultCategories: form.useDefaultCategories,
    config,
    clearSecrets: form.clearSecrets || (editingNotificationChannel.value && form.originalType !== form.type)
  }
  if (Object.keys(secrets).length) payload.secrets = secrets
  return payload
}

const saveNotificationChannel = async () => {
  notificationChannelSaving.value = true
  try {
    const payload = buildNotificationChannelPayload()
    if (editingNotificationChannel.value) {
      await system.updateNotificationChannel(editingNotificationChannel.value.id, payload)
    } else {
      await system.createNotificationChannel(payload)
    }
    notificationChannelDialogVisible.value = false
    await loadNotificationChannels()
    toast.success('通知通道已保存')
  } catch (error) {
    toast.error('保存通知通道失败: ' + (error.message || '未知错误'))
  } finally {
    notificationChannelSaving.value = false
  }
}

const testNotificationChannel = async (channel) => {
  notificationChannelTesting.value = channel.id
  try {
    await system.testNotificationChannel(channel.id)
    toast.success('测试通知已发送')
  } catch (error) {
    toast.error('测试通知失败: ' + (error.message || '未知错误'))
  } finally {
    notificationChannelTesting.value = ''
  }
}

const notificationDeliveryStatusLabel = (status) => ({
  succeeded: '已送达',
  failed: '发送失败',
  pending: '发送中'
}[status] || status || '未知状态')

const openNotificationDeliveryDialog = async (channel) => {
  notificationDeliveryChannel.value = channel
  notificationDeliveries.value = []
  notificationDeliveryDialogVisible.value = true
  try {
    const result = await system.getNotificationDeliveries(channel.id, { limit: 50 })
    notificationDeliveries.value = Array.isArray(result) ? result : []
  } catch (error) {
    toast.error('读取投递记录失败: ' + (error.message || '未知错误'))
  }
}

const removeNotificationChannel = async (channel) => {
  const confirmed = await uiStore.confirm({
    type: 'warning',
    title: '删除通知通道',
    message: `确定删除“${channel.name}”吗？历史投递记录会保留。`,
    confirmText: '删除'
  })
  if (!confirmed) return
  try {
    await system.deleteNotificationChannel(channel.id)
    await loadNotificationChannels()
    toast.success('通知通道已删除')
  } catch (error) {
    toast.error('删除通知通道失败: ' + (error.message || '未知错误'))
  }
}



const inAppCategories = ref([...defaultNotificationCategories])
const externalCategories = ref([...defaultNotificationCategories])
const preferencesLoaded = ref(false)
const preferencesLoadError = ref(false)
const channelLoadError = ref(false)
const channelLoading = ref(true)
const channelUpdating = ref('')
const customCategoriesVisible = ref(false)
const customChannel = ref(null)
const customUseDefault = ref(true)
const customCategories = ref([])
const notificationChannelRows = computed(() => Object.entries(notificationChannelTypeOptions).flatMap(([type, name]) => {
  const channels = notificationChannels.value.filter(channel => channel.type === type)
  return channels.length ? channels : [{ type, name }]
}))
async function loadPreferences() {
  preferencesLoaded.value = false
  preferencesLoadError.value = false
  try {
    const saved = await settings.getGlobal()
    inAppCategories.value = Array.isArray(saved.notificationEnabledCategories) ? [...saved.notificationEnabledCategories] : [...defaultNotificationCategories]
    externalCategories.value = Array.isArray(saved.notificationExternalCategories) ? [...saved.notificationExternalCategories] : [...inAppCategories.value]
    preferencesLoaded.value = true
  } catch (error) {
    preferencesLoadError.value = true
    toast.error('读取通知偏好失败: ' + (error.message || '未知错误'))
  }
}
async function toggleNotificationChannel(channel, enabled) {
  channelUpdating.value = channel.id
  try {
    const updated = await system.updateNotificationChannel(channel.id, { enabled })
    notificationChannels.value = notificationChannels.value.map(item => item.id === channel.id ? updated : item)
  } catch (error) {
    toast.error('更新通道状态失败: ' + (error.message || '未知错误'))
  } finally { channelUpdating.value = '' }
}
function openCustomCategories(channel) {
  customChannel.value = channel
  customUseDefault.value = channel.useDefaultCategories === true
  customCategories.value = [...(channel.useDefaultCategories ? externalCategories.value : channel.categories || [])]
  customCategoriesVisible.value = true
}
async function saveCustomCategories() {
  channelUpdating.value = customChannel.value.id
  try {
    const updated = await system.updateNotificationChannel(customChannel.value.id, {
      useDefaultCategories: customUseDefault.value,
      categories: [...customCategories.value]
    })
    notificationChannels.value = notificationChannels.value.map(item => item.id === updated.id ? updated : item)
    customCategoriesVisible.value = false
    toast.success('通知分类已保存')
  } catch (error) {
    toast.error('保存通知分类失败: ' + (error.message || '未知错误'))
  } finally { channelUpdating.value = '' }
}
onMounted(() => Promise.all([loadPreferences(), loadNotificationChannels()]))
defineExpose({ refresh: () => Promise.all([loadPreferences(), loadNotificationChannels()]) })

</script>

<style scoped>
.notification-preferences { border: 1px solid var(--border-default); border-radius: var(--radius-lg); background: var(--bg-elevated); overflow: hidden; }
.card-header { padding: 16px 20px; border-bottom: 1px solid var(--border-subtle); }
.card-title { display: flex; align-items: center; gap: 8px; margin: 0; font-size: var(--text-section-size); color: var(--text-primary); }
.card-body { padding: 20px; }
.form-group { margin-bottom: 16px; }
.form-label { display: block; margin-bottom: 8px; color: var(--text-primary); font-size: var(--text-body-size); font-weight: 500; }
.form-hint { margin: 8px 0; color: var(--text-tertiary); font-size: var(--text-meta-size); line-height: 1.5; }
.form-input { width: 100%; border: 1px solid var(--border-default); border-radius: var(--radius-md); padding: 8px 12px; background: var(--bg-primary); color: var(--text-primary); }
.checkbox-grid { display: flex; flex-wrap: wrap; gap: 12px 20px; margin: 12px 0; }
.notification-channels {
  margin-top: 20px;
  padding-top: 16px;
  border-top: 1px solid var(--border-subtle);
}

.notification-channels-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.notification-channels-header .form-label {
  margin-bottom: 0;
}

.notification-add-btn {
  flex: 0 0 auto;
  height: 32px;
  padding: 0 10px;
  gap: 6px;
  font-size: var(--text-body-size);
}

.notification-channel-list {
  display: grid;
  gap: 8px;
  margin-top: 12px;
}

.notification-channel-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-width: 0;
  gap: 12px;
  padding: 10px 11px;
  border: 1px solid var(--border-subtle);
  border-radius: 7px;
  background: color-mix(in srgb, var(--bg-secondary) 82%, transparent);
}

.notification-channel-main {
  display: grid;
  min-width: 0;
  gap: 3px;
}

.notification-channel-main strong {
  overflow: hidden;
  color: var(--text-primary);
  font-size: var(--text-body-size);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.notification-channel-main span {
  overflow: hidden;
  color: var(--text-tertiary);
  font-size: var(--text-meta-size);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.notification-channel-actions {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 5px;
}

.notification-channel-state {
  color: var(--status-success-fg);
  font-size: var(--text-meta-size);
  white-space: nowrap;
}

.notification-channel-state.muted {
  color: var(--text-tertiary);
}

.notification-channel-empty {
  margin-bottom: 0;
  padding: 10px 0 0;
}

.notification-delivery-list {
  display: grid;
  gap: 8px;
}

.notification-delivery-row {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  padding: 10px 0;
  border-bottom: 1px solid var(--border-subtle);
}

.notification-delivery-row:last-child {
  border-bottom: 0;
}

.notification-delivery-row > div {
  display: grid;
  min-width: 0;
  gap: 3px;
}

.notification-delivery-row strong {
  color: var(--text-primary);
  font-size: var(--text-body-size);
}

.notification-delivery-row span,
.notification-delivery-row small,
.notification-delivery-row time {
  color: var(--text-tertiary);
  font-size: var(--text-meta-size);
}

.notification-delivery-row small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.notification-delivery-row time {
  flex: 0 0 auto;
  white-space: nowrap;
}


@media (max-width: 840px) {
  .notification-channel-row { flex-wrap: wrap; }
  .notification-channel-actions { flex-wrap: wrap; gap: 8px; }
}
</style>
