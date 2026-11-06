<template>
  <aside
    class="sidebar"
    :class="{
      'sidebar-collapsed': collapsed,
      'sidebar-hidden': hidden
    }"
    role="navigation"
    aria-label="主导航"
  >
    <!-- Logo 区域 -->
    <div class="sidebar-header">
      <div
        v-if="!collapsed"
        class="logo"
        @click="goHome"
        @keydown.enter="goHome"
        @keydown.space.prevent="goHome"
        tabindex="0"
        role="button"
        aria-label="返回首页"
      >
        <div class="logo-icon">
          <img src="/tradis-logo.png" alt="" aria-hidden="true" draggable="false" />
        </div>
        <span class="logo-text">TRADIS</span>
      </div>

      <button
        v-else
        type="button"
        class="sidebar-expand-btn"
        title="展开"
        aria-label="展开侧边栏"
        :aria-expanded="false"
        @click="toggleCollapse"
      >
        <DynamicIcon name="chevron-right" :size="14" />
      </button>
    </div>

    <button
      v-if="!collapsed"
      type="button"
      class="collapse-btn"
      @click="toggleCollapse"
      title="收起"
      aria-label="收起侧边栏"
      :aria-expanded="true"
    >
      <DynamicIcon name="chevron-left" :size="14" />
    </button>

    <!-- 导航菜单 -->
    <nav class="sidebar-nav" aria-label="侧边导航菜单">
      <SlidingSelectionIndicator active-selector=".nav-item[aria-current='page']" />
      <div v-for="section in sidebarPreferences.visibleCatalog" :key="section.key" class="nav-section">
        <div class="nav-section-title" v-show="!collapsed">{{ section.title }}</div>
        <ul class="nav-list">
          <li
            v-for="item in section.items"
            :key="item.path"
            class="nav-item"
            :class="item.remoteRestricted ? navItemClass(item.path) : { 'nav-item-active': isActive(item.path) }"
            @click="navigate(item.path)"
            @keydown.enter="navigate(item.path)"
            @keydown.space.prevent="navigate(item.path)"
            tabindex="0"
            role="link"
            :aria-current="isActive(item.path) ? 'page' : null"
            :aria-label="item.ariaLabel"
            :aria-disabled="item.remoteRestricted ? isRemoteNavigationDisabled(item.path) : undefined"
            :title="item.remoteRestricted ? remoteNavigationReason(item.path) || undefined : undefined"
          >
            <div class="nav-icon"><DynamicIcon :name="item.icon" :size="20" /></div>
            <span v-show="!collapsed" class="nav-label">{{ item.label }}</span>
          </li>
        </ul>
      </div>
    </nav>

    <!-- 版本信息 -->
    <div class="sidebar-footer" v-show="!collapsed">
      <div class="footer-status">
        <button v-if="isFullEdition" class="version-info" type="button" :title="versionHint" :aria-label="versionHint" @click="updateDrawerVisible = true">
          <span class="version-cell">
            <span class="version-label">本地</span>
            <span class="version-value">{{ localVersionText }}</span>
          </span>
          <span class="version-cell" :class="{ 'has-update': showNewVersion }">
            <span class="version-label">服务端</span>
            <span class="version-value">{{ serverVersionText }}</span>
          </span>
        </button>
        <span v-else class="edition-label">Community 本地版</span>
      </div>
    </div>
  </aside>

  <UpdateDrawer
    v-if="isFullEdition"
    v-model:visible="updateDrawerVisible"
    :status="versionStatus"
    :refreshing="versionRefreshing"
    @refresh="refreshVersionStatus"
  />

  <!-- 移动端遮罩 -->
  <div
    v-if="!hidden"
    class="sidebar-overlay"
    @click="closeSidebar"
    aria-hidden="true"
  ></div>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useEnvironmentContext } from '@/composables/useEnvironmentContext.js'
import { useUiStore } from '@/stores/ui.js'
import { useSidebarPreferencesStore } from '@/stores/sidebarPreferences.js'
import { UpdateDrawer, loadSidebarVersionStatus, checkSidebarVersionStatus } from '@edition/sidebar-update'
import { remoteTargetNavigationReason } from '@edition/remote-navigation'
import DynamicIcon from '../ui/DynamicIcon.vue'
import SlidingSelectionIndicator from '../ui/SlidingSelectionIndicator.vue'
import { useToast } from '@/composables/useToast.js'

const props = defineProps({
  collapsed: {
    type: Boolean,
    default: false
  },
  hidden: {
    type: Boolean,
    default: false
  }
})

const emit = defineEmits(['toggle-collapse', 'close'])

const route = useRoute()
const router = useRouter()
const uiStore = useUiStore()
const sidebarPreferences = useSidebarPreferencesStore()
const isFullEdition = __TRADIS_EDITION__ === 'full'
const { isRemoteEnvironment } = useEnvironmentContext()
// 版本信息
const localVersion = ref('')
const serverVersion = ref('')
const hasNewVersion = ref(false)
const versionStatus = ref({})
const updateDrawerVisible = ref(false)
const versionRefreshing = ref(false)
let versionTimer = null

const localVersionText = computed(() => {
  const v = String(localVersion.value || '').trim()
  if (!v) return 'v0.9.9' // x-release-please-version
  return v.startsWith('v') ? v : `v${v}`
})

const serverVersionText = computed(() => {
  const v = (serverVersion.value || '').trim()
  if (!v) return '—'
  return v.startsWith('v') ? v : `v${v}`
})

const showNewVersion = computed(() => {
  const local = String(localVersion.value || '').trim()
  const server = String(serverVersion.value || '').trim()
  if (!local || !server) return false
  return hasNewVersion.value
})

const versionHint = computed(() => showNewVersion.value
  ? `有新版本 ${serverVersionText.value}，本地 ${localVersionText.value}，查看更新内容`
  : `本地 ${localVersionText.value}，服务端 ${serverVersionText.value}，查看版本与更新内容`)

// 判断是否激活
function isActive(path) {
  const currentPath = route.path
  if (path === '/') {
    return currentPath === '/'
  }
  if (path === '/containers') {
    return currentPath.startsWith('/containers')
  }
  if (path === '/compose') {
    return currentPath.startsWith('/compose')
  }
  return currentPath === path || currentPath.startsWith(path + '/')
}

function remoteNavigationReason(path) {
	return remoteTargetNavigationReason(path, isRemoteEnvironment.value)
}

function isRemoteNavigationDisabled(path) {
	return remoteNavigationReason(path) !== ''
}

function navItemClass(path) {
	return {
		'nav-item-active': isActive(path),
		'nav-item-disabled': isRemoteNavigationDisabled(path)
	}
}

// 导航
function navigate(path) {
	const reason = remoteNavigationReason(path)
	if (reason) {
		uiStore.toastInfo(reason)
		return
	}
  router.push(path)
  if (props.hidden === false) {
    emit('close')
  }
}

// 返回首页
function goHome() {
  router.push('/')
}

// 切换折叠
function toggleCollapse() {
  emit('toggle-collapse')
}

// 关闭侧边栏（移动端）
function closeSidebar() {
  emit('close')
}

// 加载版本信息
const loadVersionStatusFromDB = async () => {
  if (!isFullEdition) return
  try {
    const status = await loadSidebarVersionStatus()
    localVersion.value = status && status.localVersion ? String(status.localVersion) : ''
    serverVersion.value = status && status.serverVersion ? String(status.serverVersion) : ''
    hasNewVersion.value = !!(status && status.hasNewVersion)
    versionStatus.value = status || {}
  } catch (e) {
    localVersion.value = ''
    serverVersion.value = ''
    hasNewVersion.value = false
    versionStatus.value = {}
  }
}

const refreshVersionStatus = async () => {
  if (!isFullEdition) return
  if (versionRefreshing.value) return
  versionRefreshing.value = true
  try {
    const status = await checkSidebarVersionStatus()
    localVersion.value = status?.localVersion ? String(status.localVersion) : ''
    serverVersion.value = status?.serverVersion ? String(status.serverVersion) : ''
    hasNewVersion.value = !!status?.hasNewVersion
    versionStatus.value = status || {}
  } catch (err) {
    useToast().error(err.message || '发布记录刷新失败，保留上次结果')
  } finally {
    versionRefreshing.value = false
  }
}

watch(updateDrawerVisible, visible => { if (visible) refreshVersionStatus() })

// 生命周期
onMounted(() => {
  sidebarPreferences.load()
  if (isFullEdition) {
    loadVersionStatusFromDB()
    versionTimer = setInterval(loadVersionStatusFromDB, 60000)
  }
})

onUnmounted(() => {
  if (versionTimer) clearInterval(versionTimer)
})
</script>

<style scoped>
.sidebar {
  position: fixed;
  left: 0;
  top: 0;
  bottom: 0;
  width: 260px;
  background: var(--sidebar-bg);
  border-right: 1px solid var(--sidebar-line);
  color: var(--sidebar-ink);
  font-family: var(--font-sans);
  display: flex;
  flex-direction: column;
  z-index: 100;
  transition:
    width var(--shell-transition-duration) ease,
    transform var(--shell-transition-duration) ease;
}

.sidebar-collapsed {
  width: 72px;
}

.sidebar-hidden {
  transform: translateX(-100%);
}

/* Logo 区域 */
.sidebar-header {
  height: var(--shell-header-height);
  flex: 0 0 var(--shell-header-height);
  display: flex;
  align-items: center;
  justify-content: flex-start;
  padding: 0 16px;
  background: transparent;
  color: var(--sidebar-ink);
}

.sidebar-collapsed .sidebar-header {
  justify-content: center;
  padding-inline: 0;
}

.logo {
  display: flex;
  align-items: center;
  gap: 12px;
  cursor: pointer;
  padding: 4px 6px;
  border-radius: 10px;
  transition: background-color var(--motion-duration-quick) var(--motion-ease-out);
}

.logo:hover {
  background-color: var(--sidebar-hover);
}

.logo:focus-visible,
.nav-item:focus-visible,
.version-info:focus-visible {
  outline: 2px solid var(--sidebar-focus);
  outline-offset: 2px;
}

.logo-icon {
  width: 36px;
  height: 36px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.logo-icon img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: contain;
}

.logo-text {
  font-size: 18px;
  font-weight: 700;
  line-height: 1.1;
  color: var(--sidebar-ink);
  letter-spacing: 0;
}

.sidebar-expand-btn {
  width: 28px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 1px solid var(--sidebar-line);
  border-radius: 8px;
  color: var(--sidebar-muted);
  background: var(--bg-elevated);
  box-shadow: var(--surface-shadow);
  cursor: pointer;
  transition:
    border-color 0.16s ease,
    background-color 0.16s ease,
    color 0.16s ease;
}

.sidebar-expand-btn:hover {
  border-color: var(--border-default);
  background: var(--bg-hover);
  color: var(--sidebar-ink);
}

.sidebar-expand-btn:focus-visible {
  outline: none;
  box-shadow: 0 0 0 3px var(--sidebar-focus);
}

.collapse-btn {
  position: absolute;
  top: 72px;
  right: -11px;
  z-index: 4;
  width: 22px;
  height: 34px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--sidebar-line);
  border-radius: 0 7px 7px 0;
  color: var(--sidebar-muted);
  background: var(--sidebar-hover);
  box-shadow: 0 2px 8px color-mix(in srgb, var(--sidebar-ink) 12%, transparent);
  cursor: pointer;
  transition:
    border-color 0.16s ease,
    background-color 0.16s ease,
    color 0.16s ease,
    box-shadow 0.16s ease;
  flex-shrink: 0;
}

.collapse-btn:hover {
  border-color: var(--sidebar-muted);
  background-color: var(--sidebar-hover);
  color: var(--sidebar-ink);
}

.collapse-btn:focus-visible {
  outline: none;
  border-color: var(--sidebar-muted);
  box-shadow:
    0 2px 8px color-mix(in srgb, var(--sidebar-ink) 12%, transparent),
    0 0 0 3px var(--sidebar-focus);
}

/* 导航菜单 */
.sidebar-nav {
  --selection-indicator-bg: var(--sidebar-selected);
  position: relative;
  isolation: isolate;
  flex: 1;
  overflow-y: auto;
  padding: 12px 0;
}

.nav-section {
  position: relative;
  z-index: 1;
  margin-bottom: 10px;
}

.nav-section-title {
  padding: 12px 20px 7px;
  font-size: var(--text-meta-size);
  font-weight: 700;
  color: var(--sidebar-muted);
  text-transform: uppercase;
  letter-spacing: 0;
}

.nav-list {
  list-style: none;
  padding: 0 12px;
  margin: 0;
}

.nav-item {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 40px;
  padding: 0 10px;
  border: 1px solid transparent;
  border-radius: var(--control-radius);
  color: var(--sidebar-ink);
  cursor: pointer;
  transition: background-color var(--motion-duration-quick) var(--motion-ease-out), color var(--motion-duration-quick) var(--motion-ease-out), border-color var(--motion-duration-quick) var(--motion-ease-out);
  margin-bottom: 4px;
  position: relative;
  user-select: none;
}

.nav-item:hover {
  background: var(--sidebar-hover);
  color: var(--sidebar-ink);
  transform: none;
  box-shadow: none;
}

.nav-item:active:not(.nav-item-active) {
  background-color: var(--sidebar-hover);
}

.nav-item-active {
  border-color: transparent;
  background: transparent;
  color: var(--sidebar-selected-fg, var(--sidebar-ink));
  font-weight: 600;
}

.nav-item-active:hover {
  border-color: transparent;
  background: transparent;
  color: var(--sidebar-selected-fg, var(--sidebar-ink));
}

.nav-item-disabled,
.nav-item-disabled:hover,
.nav-item-disabled:focus-visible,
.nav-item-disabled:active {
	border-color: transparent;
	background: transparent;
	color: var(--sidebar-muted);
	cursor: not-allowed;
	opacity: 0.5;
	transform: none;
	box-shadow: none;
}

.nav-icon {
  width: 20px;
  height: 20px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.nav-label {
  font-size: 0.875rem;
  font-weight: 500;
  line-height: 1.35;
  flex: 1;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.nav-item-active .nav-label { font-weight: 600; }

/* 底部状态 */
.sidebar-footer {
  flex: 0 0 auto;
  padding: 12px 14px 14px;
  border-top: 0;
  background: transparent;
}

.footer-status {
  padding: 0;
  border-top: 0;
  background: transparent;
  font-size: 0.75rem;
  color: var(--sidebar-muted);
}

.edition-label {
  display: block;
  margin-top: 8px;
  color: var(--text-secondary);
  font-size: var(--text-meta-size);
  border-radius: 6px;
  background: transparent;
}

.version-info {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  width: 100%;
  padding: 8px;
  margin: 0;
  border: 0;
  border-radius: 8px;
  color: var(--text-primary);
  background: color-mix(in srgb, var(--sidebar-hover) 45%, var(--sidebar-bg));
  text-align: left;
  cursor: pointer;
  transition: background-color var(--motion-duration-quick) var(--motion-ease-out);
}

.version-info:hover {
  background: var(--sidebar-hover);
}

.version-cell {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.version-cell + .version-cell {
  padding-left: 8px;
  border-left: 1px solid var(--border-subtle);
}

.version-label {
  color: var(--text-secondary);
  font-size: 12px;
}

.version-value {
  overflow: hidden;
  color: var(--text-primary);
  font-family: 'JetBrains Mono', monospace;
  font-size: 12px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.version-cell.has-update .version-label,
.version-cell.has-update .version-value {
  color: var(--status-danger-fg);
}

/* 移动端遮罩 */
.sidebar-overlay {
  display: none;
}

/* 响应式 */
@media (max-width: 768px) {
  .sidebar {
    transform: translateX(-100%);
    transition: transform var(--shell-transition-duration) ease;
  }

  .sidebar:not(.sidebar-hidden) {
    transform: translateX(0);
  }

  .collapse-btn {
    display: none;
  }

  .sidebar-expand-btn {
    display: none;
  }

  .sidebar-overlay {
    display: block;
    position: fixed;
    inset: 0;
    background: var(--overlay-bg);
    z-index: 99;
    animation: overlayFadeIn 0.25s ease forwards;
  }

  /* P0: 遮罩层淡入动画 */
  @keyframes overlayFadeIn {
    from { opacity: 0; }
    to { opacity: 1; }
  }
}

@media (prefers-reduced-motion: reduce) {
  .sidebar,
  .collapse-btn,
  .sidebar-expand-btn,
  .nav-item {
    transition: none;
  }
}
</style>
