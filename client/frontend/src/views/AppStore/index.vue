<template>
  <ResourceWorkbench>
    <template #toolbar>
      <div class="catalog-toolbar">
      <div class="toolbar category-toolbar">
        <div class="category-tabs-wrapper">
          <ScrollableTabs v-model="selectedCategory" :options="categoryFilterOptions" aria-label="分类筛选" />
        </div>
        <div class="toolbar-right">
          <span v-if="targetArchitecture" class="app-version" title="按当前目标 Docker 架构筛选">{{ targetArchitecture }}</span>
          <div class="store-status-chip" data-resource-badge="store-status" :data-status="appStoreIndicatorTone" :class="`is-${appStoreIndicatorTone}`" :title="appStoreTooltip" :aria-label="appStoreTooltip">
            <StatusIndicator :status="appStoreIndicatorTone" />
            <span class="store-status-text">商城 {{ appStoreIndicatorLabel }}</span>
          </div>
          <div class="store-status-chip meta-status-chip" data-resource-badge="store-status" :data-status="appStoreMetaTone" :class="`is-${appStoreMetaTone}`" :title="appStoreMetaTooltip" :aria-label="appStoreMetaTooltip">
            <StatusIndicator :status="appStoreMetaTone" />
            <span class="store-status-text">模板 {{ appStoreMetaLabel }}</span>
          </div>
          <button v-ripple class="refresh-btn resource-refresh-btn" :class="{ 'is-spinning': loading }" :disabled="loading" title="强制刷新应用列表" @click="refreshAppStore">
            <DynamicIcon class="resource-refresh-icon" name="refresh" :size="18" />
          </button>
        </div>
      </div>
      <div class="toolbar filter-toolbar workbench-toolbar">
        <div class="toolbar-left workbench-toolbar-left">
        <SearchInput
          v-model="searchQuery"
          placeholder="搜索应用名称或描述..."
          @search="onSearch"
        />
        <!-- 排序控件 -->
        <div class="sort-control custom-select" v-click-outside="() => sortDropdownOpen = false">
          <div class="select-trigger" @click="sortDropdownOpen = !sortDropdownOpen">
            <span>{{ sortLabel }}</span>
            <svg 
              xmlns="http://www.w3.org/2000/svg" 
              width="16" 
              height="16" 
              viewBox="0 0 24 24" 
              fill="none" 
              stroke="currentColor" 
              stroke-width="2" 
              stroke-linecap="round" 
              stroke-linejoin="round"
              :class="{ 'is-open': sortDropdownOpen }"
            >
              <polyline points="6 9 12 15 18 9"/>
            </svg>
          </div>
          <div v-show="sortDropdownOpen" class="select-dropdown">
            <div 
              v-for="opt in sortOptionsList" 
              :key="opt.value"
              class="select-option"
              :class="{ active: sortValue === opt.value }"
              @click="handleSortSelect(opt.value)"
            >
              <span class="option-label">{{ opt.label }}</span>
              <span v-if="sortValue === opt.value" class="option-check">
                <svg xmlns="http://www.w3.org/2000/svg" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="20 6 9 17 4 12"/></svg>
              </span>
            </div>
          </div>
        </div>
        </div>
      </div>
      </div>
    </template>

    <div class="appstore-page" role="main" aria-label="应用商店">

    <!-- 应用网格 -->
    <div v-if="loading" class="loading-grid">
      <div v-for="i in 12" :key="i" class="app-card skeleton">
        <div class="app-card-heading">
          <div class="app-skeleton-logo"></div>
          <div class="app-heading-content">
            <div class="app-skeleton-title"></div>
            <div class="app-card-meta"><div class="app-skeleton-category"></div></div>
          </div>
        </div>
        <div class="app-content">
          <div class="app-skeleton-description">
            <span></span>
            <span></span>
            <span class="short"></span>
          </div>
        </div>
        <div class="app-card-actions"><div class="app-card-versions"><div class="app-skeleton-version"></div></div><div class="app-skeleton-deploy"></div></div>
      </div>
    </div>

    <div v-else-if="filteredApps.length === 0" class="empty-state-wrapper">
      <EmptyState
        icon="sparkles"
        title="暂无应用"
        :description="emptyMessage"
      />
    </div>

    <div v-else class="apps-grid-container motion-reveal" @scroll="handleScroll">
      <div class="apps-grid">
        <div
          v-for="(app, index) in filteredApps"
          :key="app.id"
          class="app-card"
          @click="handleOpenAppDetail(app)"
        >
          <img v-if="appScreenshot(app) && !failedScreenshots[app.id]" class="app-card-cover" :src="appScreenshot(app)" alt="" loading="lazy" aria-hidden="true" @error="failedScreenshots[app.id] = true" />
          <div class="app-card-heading">
            <DynamicAppIcon
              :name="app.name"
              :src="catalogIconSource(app.logo)"
              prefer-bundled
              fallback-image="/app-art/tradis-app-default.png"
              size="xl"
              rounded="10px"
            />
            <div class="app-heading-content">
              <FadingScrollText as="h3" class="app-name" :title="app.name">{{ app.name }}</FadingScrollText>
              <div class="app-card-meta">
              <span v-if="shouldShowDeployCount(app)" class="deploy-count" title="官方模板部署量">
                <DynamicIcon name="download" :size="12" />
                {{ formatDeployCount(app.deployment_count) }}
              </span>
              <span class="app-category">{{ getCategoryCN(app.category) }}</span>
              </div>
            </div>
          </div>
          <div class="app-content">
            <AppDescriptionTooltip :text="app.description" />
          </div>
          <footer class="app-card-actions">
            <div class="app-card-versions">
              <span class="app-version">{{ app.version || 'latest' }}</span>
              <span v-if="app.architectures?.length" class="app-version">{{ containerPlatformLabel(app.architectures) }}</span>
            </div>
            <button class="yaml-btn" :aria-label="`查看 ${app.name} YAML`" @click.stop="openYaml(app)">YAML</button>
            <button class="deploy-btn" :class="{ 'is-loading': deployingAppId === app.id }" :disabled="!!deployingAppId" :data-tour="index === 0 ? 'appstore-deploy' : undefined" @click.stop="goToDeploy(app)">
              <span v-if="deployingAppId === app.id" class="btn-spinner"></span>
              {{ deployingAppId === app.id ? '加载' : '部署' }}
            </button>
          </footer>
        </div>
      </div>
      
      <!-- 加载更多 -->
      <div v-if="hasMore || loadingMore" class="load-more">
        <button v-if="!loadingMore" class="load-more-btn" @click="loadMore">
          加载更多 ({{ filteredApps.length }} / {{ sortedApps.length }})
        </button>
        <div v-else class="loading-spinner">
          <span class="spinner"></span>
          <span>加载中...</span>
        </div>
      </div>
      
      <!-- 已加载全部 -->
      <div v-else-if="sortedApps.length > pageSize" class="load-more all-loaded">
        已加载全部 {{ sortedApps.length }} 个应用
      </div>
    </div>

    <Modal v-model:visible="showYamlModal" :title="`${yamlAppName} · YAML`" width="900px">
      <div v-if="yamlLoading" class="yaml-message" role="status">正在加载 YAML…</div>
      <div v-else-if="yamlError" class="yaml-message" role="alert">{{ yamlError }}</div>
      <pre v-else class="yaml-preview" tabindex="0" aria-label="完整 Compose YAML"><code>{{ yamlContent }}</code></pre>
      <template #footer><button class="btn btn-secondary" @click="showYamlModal = false">关闭</button></template>
    </Modal>

    <!-- 应用详情对话框 -->
    <Modal
      v-model:visible="showDetailModal"
      :title="detailLoading ? '加载中...' : (selectedApp?.name || '应用详情')"
      width="800px"
    >
      <!-- Loading 状态 -->
      <div v-if="detailLoading" class="detail-loading">
        <div class="detail-skeleton">
          <div class="skeleton-header">
            <div class="skeleton-logo"></div>
            <div class="skeleton-info">
              <div class="skeleton-title"></div>
              <div class="skeleton-meta"></div>
            </div>
          </div>
          <div class="skeleton-body">
            <div class="skeleton-line"></div>
            <div class="skeleton-line"></div>
            <div class="skeleton-line short"></div>
          </div>
        </div>
      </div>
      
      <div v-else-if="selectedApp" class="app-detail">
        <div class="detail-header">
          <div class="header-left">
            <DynamicAppIcon 
              :name="selectedApp.name" 
              :src="catalogIconSource(selectedApp.logo)"
              prefer-bundled
              fallback-image="/app-art/tradis-app-default.png"
              size="xl" 
              rounded="12px"
            />
            <div class="detail-info">
              <div class="info-row">
                <h2>{{ selectedApp.name }}</h2>
                <span class="category-badge">{{ getCategoryCN(selectedApp.category) }}</span>
                <span class="version">{{ selectedApp.version || 'latest' }}</span>
                <span v-if="shouldShowDeployCount(selectedApp)" class="deploy-count">
                  <DynamicIcon name="download" :size="14" />
                  {{ formatDeployCount(selectedApp.deployment_count) }}
                </span>
                <a v-if="externalUrl(selectedApp.website)" :href="externalUrl(selectedApp.website)" target="_blank" rel="noopener noreferrer" class="link-btn">
                  <DynamicIcon name="globe" :size="14" />
                  官网
                </a>
                <a v-if="externalUrl(selectedApp.tutorial)" :href="externalUrl(selectedApp.tutorial)" target="_blank" rel="noopener noreferrer" class="link-btn">
                  <DynamicIcon name="book" :size="14" />
                  文档
                </a>
              </div>
            </div>
          </div>
          <button class="btn btn-primary btn-deploy" :disabled="containerPlatformCompatibility(targetArchitecture, selectedApp.architectures) === 'unsupported'" :title="containerPlatformCompatibility(targetArchitecture, selectedApp.architectures) === 'unsupported' ? '应用与当前目标 Docker 架构不兼容' : ''" @click="goToDeploy(selectedApp)">
            <DynamicIcon name="rocket" :size="18" />
            立即部署
          </button>
        </div>

        <div class="detail-body">
          <div class="detail-description">
            <h4>应用介绍</h4>
            <p>{{ selectedApp.description || '暂无介绍' }}</p>
          </div>

          <!-- 截图展示 -->
          <div v-if="appScreenshots(selectedApp).length" class="detail-screenshots">
            <h4>截图预览</h4>
            <div class="screenshot-list">
              <img
                v-for="(url, idx) in appScreenshots(selectedApp)"
                :key="idx"
                :src="url"
                @click="previewImage(url)"
              />
            </div>
          </div>
        </div>
      </div>

      <template #footer>
        <button class="btn btn-secondary" @click="showDetailModal = false">关闭</button>
      </template>
    </Modal>

    <!-- 图片预览 -->
    <Teleport to="body">
      <div
        v-if="previewImageUrl"
        class="image-preview-overlay"
        :style="{ zIndex: previewOverlayZIndex }"
        role="dialog"
        aria-modal="true"
        aria-label="应用截图预览"
        @click="closeImagePreview"
      >
        <div ref="previewPanelRef" class="image-preview-panel" tabindex="-1" @click.stop>
          <img :src="previewImageUrl" alt="应用截图预览" />
          <button class="close-preview" aria-label="关闭图片预览" @click="closeImagePreview">
            <DynamicIcon name="x" :size="24" />
          </button>
        </div>
      </div>
    </Teleport>
    </div>
  </ResourceWorkbench>
</template>

<script setup>
import { externalUrl } from '@/utils/externalUrl.js'
import { ref, onMounted, computed } from 'vue'
import { containerPlatformCompatibility, containerPlatformLabel } from '@/utils/containerPlatform.js'
import { useRouter } from 'vue-router'
import SearchInput from '@/components/ui/SearchInput.vue'
import ScrollableTabs from '@/components/ui/ScrollableTabs.vue'
import Modal from '@/components/feedback/Modal.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import DynamicAppIcon from '@/components/ui/DynamicAppIcon.vue'
import { catalogIconSource, catalogImageSource } from '@/utils/appIcons.js'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import StatusIndicator from '@/components/ui/StatusIndicator.vue'
import ResourceWorkbench from '@/components/resource-workbench/ResourceWorkbench.vue'
import FadingScrollText from '@/components/ui/FadingScrollText.vue'
import AppDescriptionTooltip from './components/AppDescriptionTooltip.vue'
import { useAppStore } from '@/composables/useAppStore.js'
import { getAppDetail } from '@/api/appstore.js'
import { formatTime } from '@/utils/format.js'
import { useOverlayController } from '@/composables/useOverlayController.js'

const router = useRouter()
const previewPanelRef = ref(null)
const previewImageUrl = ref(null)
const failedScreenshots = ref({})
const showYamlModal = ref(false)
const yamlAppName = ref('应用')
const yamlContent = ref('')
const yamlLoading = ref(false)
const yamlError = ref('')
let yamlRequest = 0

function appScreenshots(app) {
  return (Array.isArray(app.screenshots) ? app.screenshots : [])
    .map(catalogImageSource)
    .filter(source => /^(https?:\/\/|\/(?!\/))/i.test(source))
}

function appScreenshot(app) { return appScreenshots(app)[0] || '' }

async function openYaml(app) {
  const request = ++yamlRequest
  yamlAppName.value = app.name
  yamlContent.value = ''
  yamlError.value = ''
  yamlLoading.value = true
  showYamlModal.value = true
  try {
    const detail = await getAppDetail(app.id)
    if (request !== yamlRequest) return
    yamlContent.value = detail?.compose || ''
    if (!yamlContent.value.trim()) yamlError.value = '此模板未提供 Compose YAML。'
  } catch {
    if (request === yamlRequest) yamlError.value = '无法加载 YAML，请关闭后重试。'
  } finally {
    if (request === yamlRequest) yamlLoading.value = false
  }
}

function closeImagePreview() {
  previewImageUrl.value = null
}

const { overlayZIndex: previewOverlayZIndex } = useOverlayController({
  visible: computed(() => Boolean(previewImageUrl.value)),
  containerRef: previewPanelRef,
  closeOnEscape: true,
  onClose: closeImagePreview
})

// 使用 useAppStore composable
const {
  // 状态
  loading,
  appStoreStatus,
  statusLoading,
  appStoreMetaStatus,
  metaStatusLoading,
  selectedCategory,
  selectedApp,
  detailLoading,
  lastFetchAt,
  targetArchitecture,
  // 分页
  pageSize,
  hasMore,
  loadingMore,
  sortedApps,
  // 排序
  sortValue,
  sortOptionsList,
  sortLabel,
  // 计算属性
  categories,
  filteredApps,
  emptyMessage,
  // 方法
  getCategoryCN,
  fetchStatus,
  fetchMetaStatus,
  fetchApps,
  openAppDetail,
  loadMore,
  handleSortChange,
  handleSearch,
  formatDeployCount
} = useAppStore()

// 页面状态
const showDetailModal = ref(false)
const deployingAppId = ref(null)
const sortDropdownOpen = ref(false)
const searchQuery = ref('')

const categoryFilterOptions = computed(() =>
  categories.value.map(cat => ({ value: cat.id, label: cat.name, count: cat.count }))
)

const appStoreIndicatorTone = computed(() => {
  const status = appStoreStatus.value
  if (!status) return 'neutral'
  if (status.connected === false && status.cdnConfigured === false && status.originConfigured === false) return 'neutral'
  return status.level || (status.connected ? 'success' : 'error')
})

const appStoreIndicatorLabel = computed(() => {
  if (!appStoreStatus.value) return '未知'
  if (appStoreStatus.value.connected === false && appStoreStatus.value.cdnConfigured === false && appStoreStatus.value.originConfigured === false) return '未配置'
  if (appStoreStatus.value?.connected && appStoreStatus.value?.cdnConfigured) return 'CDN'
  if (appStoreStatus.value?.originConfigured) return '源站'
  if (appStoreStatus.value?.connected) return '缓存'
  return '离线'
})

const appStoreTooltip = computed(() => {
  const parts = [
    `状态：${appStoreStatus.value?.label || '未知'}`,
    `模式：${appStoreStatus.value?.modeLabel || '未知'}`
  ]
  if (appStoreStatus.value?.summary) parts.push(`详情：${appStoreStatus.value.summary}`)
  if (appStoreStatus.value?.cache?.listAppCount > 0) parts.push(`列表缓存：${appStoreStatus.value.cache.listAppCount} 项`)
  if (appStoreStatus.value?.cache?.cachedDetailFileCount > 0) parts.push(`详情缓存：${appStoreStatus.value.cache.cachedDetailFileCount} 项`)
  if (statusLoading.value) parts.push('状态刷新中...')
  return parts.join('\n')
})

function shouldShowDeployCount(app) {
  if (!app || Number(app.deployment_count || 0) <= 0) return false
  if (app.show_deployment_count === false) return false
  if (app.show_deployment_count === true) return true
  const source = String(app.source || app.template_source || '').trim().toLowerCase()
  const uid = String(app.template_uid || app.source_template_id || '').trim().toLowerCase()
  if (source !== 'official') return false
  if (uid.startsWith('custom:') || uid.startsWith('local:') || uid.startsWith('remote:')) return false
  return true
}

const appStoreMetaTone = computed(() => {
  if (metaStatusLoading.value) return 'info'
  const state = appStoreMetaStatus.value?.state
  if (state === 'synced') return 'success'
  if (!state || state === 'empty' || state === 'unknown') return 'neutral'
  if (appStoreMetaStatus.value?.needsRefresh || state === 'missing_local') return 'info'
  if (state === 'cache_only') return 'warning'
  return 'error'
})

const appStoreMetaLabel = computed(() => {
  switch (appStoreMetaStatus.value?.state) {
    case 'synced':
      return '已同步'
    case 'outdated':
      return '有更新'
    case 'missing_local':
      return '待缓存'
    case 'cache_only':
      return '仅缓存'
    case 'empty':
      return '无数据'
    case 'unknown':
      return '未获取'
    default:
      return '未知'
  }
})

const appStoreMetaTooltip = computed(() => {
  const local = appStoreMetaStatus.value?.local
  const remote = appStoreMetaStatus.value?.remote
  const parts = [
    `状态：${appStoreMetaLabel.value}`,
    `说明：${appStoreMetaStatus.value?.summary || '尚未获取模板版本信息'}`
  ]
  if (local?.fetched_at || local?.fetchedAt || lastFetchAt.value) {
    parts.push(`本地更新时间：${formatTime(local?.fetched_at || local?.fetchedAt || lastFetchAt.value)}`)
  }
  if (remote?.generated_at || remote?.generatedAt) {
    parts.push(`远端生成时间：${formatTime(remote.generated_at || remote.generatedAt)}`)
  }
  if (metaStatusLoading.value) {
    parts.push('模板状态刷新中...')
  }
  return parts.join('\n')
})

// 排序选择处理
function handleSortSelect(value) {
  sortDropdownOpen.value = false
  handleSortChange(value)
}

// v-click-outside 指令
const vClickOutside = {
  mounted(el, binding) {
    el._clickOutside = (e) => {
      if (!el.contains(e.target)) binding.value()
    }
    document.addEventListener('click', el._clickOutside)
  },
  unmounted(el) {
    document.removeEventListener('click', el._clickOutside)
  }
}

// 滚动加载
function handleScroll(e) {
  const container = e.target
  const scrollBottom = container.scrollTop + container.clientHeight
  const threshold = container.scrollHeight - 100
  
  if (scrollBottom >= threshold && !loadingMore.value && hasMore.value) {
    loadMore()
  }
}

// 打开应用详情
async function handleOpenAppDetail(app) {
  if (await openAppDetail(app)) showDetailModal.value = true
}

// 跳转到部署页面
function goToDeploy(app) {
  if (deployingAppId.value) return
  
  // 先关闭弹窗（如果打开的话），然后立即跳转
  showDetailModal.value = false
  deployingAppId.value = app.id
  
  // 使用 nextTick 确保弹窗关闭后再跳转，避免闪烁
  router.push(`/appstore/deploy/${app.id}`)
}

// 图片预览
function previewImage(url) {
  previewImageUrl.value = url
}

// 搜索处理
function onSearch() {
  handleSearch(searchQuery.value)
}

async function refreshAppStore() {
  await Promise.allSettled([fetchStatus(), fetchApps({ force: true })])
  await fetchMetaStatus({ force: true })
}

async function initializeAppStore() {
  await Promise.allSettled([fetchStatus(), fetchApps()])
  await fetchMetaStatus()
}

onMounted(() => {
  initializeAppStore()
})
</script>

<style scoped>
.appstore-page {
  box-sizing: border-box;
  height: 100%;
  display: flex;
  flex-direction: column;
  min-height: 0;
  gap: 14px;
  padding-bottom: 22px;
  color: var(--resource-ink);
}

/* 工具栏 */
.toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin: 0;
}

.catalog-toolbar { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; min-width: 0; width: 100%; }
.category-toolbar {
  min-height: var(--resource-rail-height, 68px);
  padding: 8px 10px;
  background: var(--resource-surface);
  border: 1px solid var(--resource-line);
  border-radius: var(--panel-radius);
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
}
.filter-toolbar { min-height: var(--resource-toolbar-height, 68px); }
.yaml-message { padding: 24px; color: var(--resource-muted); }
.yaml-preview {
  max-height: 60vh;
  overflow: auto;
  margin: 0;
  padding: 16px;
  border: 1px solid var(--resource-line);
  border-radius: 8px;
  background: var(--bg-secondary);
  color: var(--resource-ink);
  font-family: var(--font-mono);
  font-size: var(--text-meta-size);
  line-height: 1.6;
  white-space: pre;
}

.store-status-chip {
  display: flex;
  align-items: center;
  gap: 7px;
}

.store-status-chip.is-success {
  color: var(--status-success-fg);
}

.store-status-chip.is-warning {
  color: var(--status-warning-fg);
}

.store-status-chip.is-error {
  color: var(--status-danger-fg);
}

.store-status-chip.is-info { color: var(--status-info-fg); }
.store-status-chip.is-neutral { color: var(--status-neutral-fg); }

.store-status-text {
  color: var(--text-primary);
  font-size: var(--text-meta-size);
  font-weight: 700;
  white-space: nowrap;
}

.toolbar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  flex: 1;
  min-width: 0;
}

.toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 0 0 auto;
}

.refresh-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  border-radius: 10px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  color: var(--text-secondary);
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

.refresh-btn:hover {
  background: var(--bg-secondary);
  color: var(--text-primary);
}

.refresh-btn svg {
  stroke: currentColor;
  fill: none;
  stroke-width: 2;
}

.refresh-btn.is-spinning svg {
  animation: resource-refresh-spin 0.75s linear infinite;
}

/* 分类标签 */
/* 排序控件 - 自定义下拉 */
.sort-control {
  position: relative;
}

.sort-control.custom-select .select-trigger {
  width: 100%;
  min-width: 0;
  min-height: 36px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  color: var(--text-primary);
  font-size: 0.8125rem;
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
  justify-content: space-between;
}

.sort-control.custom-select .select-trigger:hover {
  color: var(--resource-ink);
  background: transparent;
}

.sort-control.custom-select .select-trigger svg {
  transition: transform var(--motion-duration-quick) var(--motion-ease-out);
  color: var(--text-tertiary);
}

.sort-control.custom-select .select-trigger svg.is-open {
  transform: rotate(180deg);
}

.select-dropdown {
  position: absolute;
  top: calc(100% + 4px);
  left: 0;
  min-width: 140px;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  box-shadow: var(--shadow-md);
  z-index: 100;
  padding: 4px;
}

.select-option {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  border-radius: 6px;
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
  font-size: 0.875rem;
  color: var(--text-secondary);
}

.select-option:hover {
  background: var(--bg-secondary);
  color: var(--text-primary);
}

.select-option.active {
  color: var(--status-primary-fg);
  font-weight: 500;
}

.option-check {
  display: flex;
  align-items: center;
  justify-content: center;
}

.category-tabs-wrapper {
  position: relative;
  flex: 1;
  min-width: 0;
  overflow: hidden;
}

/* 加载骨架屏 */
.loading-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: 14px;
}

.app-card.skeleton {
  cursor: default;
  animation: none;
}

.app-card.skeleton:hover,
.app-card.skeleton:active {
  transform: none;
  border-color: var(--border-subtle);
  box-shadow: none;
}

.app-skeleton-logo {
  width: 56px;
  height: 56px;
  border-radius: 12px;
  flex-shrink: 0;
}

.app-skeleton-deploy {
  width: 56px;
  height: 28px;
  border-radius: 8px;
}

.app-skeleton-title {
  width: min(42%, 130px);
  height: 15px;
  border-radius: 4px;
}

.app-skeleton-version {
  width: 42px;
  height: 12px;
  border-radius: 4px;
}

.app-skeleton-category {
  width: 38px;
  height: 20px;
  border-radius: 4px;
}

.app-skeleton-description {
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding-top: 3px;
}

.app-skeleton-description span {
  width: 100%;
  height: 10px;
  border-radius: 4px;
}

.app-skeleton-description span.short {
  width: 68%;
}

.app-skeleton-logo,
.app-skeleton-deploy,
.app-skeleton-title,
.app-skeleton-version,
.app-skeleton-category,
.app-skeleton-description span {
  background: linear-gradient(90deg, var(--bg-tertiary) 25%, var(--border-subtle) 50%, var(--bg-tertiary) 75%);
  background-size: 200% 100%;
  animation: shimmer 1.5s cubic-bezier(0.4, 0, 0.2, 1) infinite;
}

/* P2: 骨架屏元素交错动画 */
.skeleton-logo,
.skeleton-title,
.skeleton-desc,
.skeleton-meta,
.skeleton-line {
  animation: shimmer 1.5s cubic-bezier(0.4, 0, 0.2, 1) infinite;
}

.loading-grid .skeleton:nth-child(3n + 2) [class^='app-skeleton'] { animation-delay: 100ms; }
.loading-grid .skeleton:nth-child(3n) [class^='app-skeleton'] { animation-delay: 200ms; }

/* 空状态 */
.empty-state-wrapper {
  padding: 80px 20px;
}

/* 应用网格 */
.apps-grid-container {
  flex: 1;
  overflow-y: auto;
  padding: 0;
  scrollbar-gutter: stable;
}

.apps-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(var(--catalog-grid-min-width), 1fr));
  align-content: start;
  gap: var(--catalog-grid-gap);
  padding: 2px 4px 16px 2px;
}

/* 骨架屏也使用相同布局 */
.loading-grid {
  flex: 1;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(var(--catalog-grid-min-width), 1fr));
  gap: var(--catalog-grid-gap);
  align-content: start;
  padding: 2px 4px 16px 2px;
  overflow-y: auto;
  scrollbar-gutter: stable;
  min-height: 0;
}

/* 加载更多 */
.load-more {
  display: flex;
  justify-content: center;
  align-items: center;
  padding: 24px 0;
}

.load-more-btn {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 24px;
  background: var(--action-secondary-bg);
  border: 1px solid var(--action-secondary-border);
  border-radius: 8px;
  color: var(--text-secondary);
  font-size: 0.875rem;
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

.load-more-btn:hover {
  background: var(--action-secondary-hover);
  border-color: var(--border-default);
  color: var(--text-primary);
}

.loading-spinner {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--text-secondary);
  font-size: 0.875rem;
}

.spinner {
  width: 16px;
  height: 16px;
  border: 2px solid var(--border-subtle);
  border-top-color: var(--color-primary-500);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

.all-loaded {
  color: var(--resource-muted);
  font-size: var(--text-meta-size);
}

.app-card {
  position: relative;
  isolation: isolate;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: var(--catalog-card-padding);
  background: var(--resource-surface);
  border: 1px solid var(--resource-line);
  border-radius: 10px;
  color: var(--resource-ink);
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
  min-height: var(--catalog-card-min-height);
  height: var(--catalog-card-min-height);
  /* P1: 列表交错动画 */
  animation: cardSlideUp var(--motion-duration-slow) var(--motion-ease-out) backwards;
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
}

.app-card-cover {
  position: absolute;
  inset: 0;
  z-index: -1;
  width: 100%;
  height: 100%;
  object-fit: cover;
  border-radius: inherit;
  opacity: 0.14;
  pointer-events: none;
  mask-image: linear-gradient(to bottom, black, transparent 85%);
}

.app-card-heading { display: flex; align-items: flex-start; gap: 12px; min-width: 0; }
.app-card-heading > :deep(.dynamic-app-icon) { flex: 0 0 56px; width: 56px; height: 56px; }
.app-card-heading :deep(.generated-icon .icon-white) { width: 34px; height: 34px; font-size: 34px; }
.app-heading-content { display: grid; grid-template-columns: minmax(0, 1fr) fit-content(55%); align-items: start; gap: 8px; flex: 1; min-width: 0; text-align: left; }
.app-card-meta { display: flex; justify-content: flex-end; align-items: center; gap: 8px; min-width: 0; }
.app-card-meta .app-category { margin-left: 0; min-width: 0; max-width: 8em; flex-shrink: 1; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.app-card-actions { display: flex; align-items: center; gap: 8px; margin-top: auto; padding-top: 10px; border-top: 1px solid var(--resource-line); }
.app-card-versions { display: flex; flex-wrap: wrap; gap: 4px; flex: 1; min-width: 0; overflow: hidden; }
.app-card-versions .app-version { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.yaml-btn { min-height: var(--control-height-sm); padding: 6px 10px; border: 1px solid var(--action-secondary-border); border-radius: 8px; color: var(--resource-muted); background: var(--action-secondary-bg); font-size: var(--text-meta-size); cursor: pointer; }
.yaml-btn:hover { color: var(--resource-ink); background: var(--action-secondary-hover); }

/* 交错延迟 - 基于索引的动画延迟 */
.app-card:nth-child(1) { animation-delay: 0ms; }
.app-card:nth-child(2) { animation-delay: 30ms; }
.app-card:nth-child(3) { animation-delay: 60ms; }
.app-card:nth-child(4) { animation-delay: 90ms; }
.app-card:nth-child(5) { animation-delay: 120ms; }
.app-card:nth-child(6) { animation-delay: 150ms; }
.app-card:nth-child(7) { animation-delay: 180ms; }
.app-card:nth-child(8) { animation-delay: 210ms; }
.app-card:nth-child(9) { animation-delay: 240ms; }
.app-card:nth-child(10) { animation-delay: 270ms; }
.app-card:nth-child(11) { animation-delay: 300ms; }
.app-card:nth-child(12) { animation-delay: 330ms; }

@keyframes cardSlideUp {
  from {
    opacity: 0;
    transform: translateY(20px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

@media (prefers-reduced-motion: reduce) {
  .app-card {
    animation: none;
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
}
}

.app-card:hover,
.app-card:focus-within {
  z-index: 2;
  border-color: var(--border-default);
  background: var(--bg-elevated);
  box-shadow: var(--surface-hover-shadow);
}

.app-card:active {
  background: var(--bg-tertiary);
  transition-duration: var(--motion-duration-micro);
}

/* 左侧：Icon + 部署按钮 */
.app-left {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
  width: 52px;
}

/* 部署按钮在 icon 下面 */
.app-left .deploy-btn {
  width: 52px;
  padding: 6px 0;
  font-size: var(--text-meta-size);
  min-width: auto;
  white-space: nowrap;
  overflow: hidden;
}

.app-left .deploy-btn .btn-text {
  flex-shrink: 0;
}

/* 右侧内容区 */
.app-content {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.app-content :deep(.app-description-tooltip__trigger) {
  --fading-text-height: 4.5em;
}

/* 头部：左侧自适应 + 类型置顶右 */
.app-header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
  min-height: 24px;
  min-width: 0;
}

/* 左侧：名字、版本、下载数 自适应（保留详情页使用） */
.header-left {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: 1;
  min-width: 0;
  overflow: hidden;
}

.app-name {
  --fading-text-height: 2.7em;
  line-height: 1.35;
  color: var(--resource-ink);
  font-size: 1rem;
  font-weight: 700;
  margin: 0;
  flex: 1 1 100%;
  min-width: 0;
}

.app-category {
  padding: 3px 6px;
  border-radius: 5px;
  background: var(--ops-muted-soft);
  color: var(--resource-muted);
  font-size: var(--text-meta-size);
  flex-shrink: 0;
  margin-left: auto;
}

.app-version {
  color: var(--resource-muted);
  font-family: var(--font-mono, 'JetBrains Mono', monospace);
  font-size: var(--text-meta-size);
  flex-shrink: 0;
  padding: 1px 4px;
  border-radius: 4px;
  background: var(--ops-muted-soft);
}

.deploy-count {
  display: flex;
  align-items: center;
  gap: 1px;
  color: var(--resource-muted);
  font-size: var(--text-meta-size);
  flex-shrink: 0;
}

.deploy-count svg {
  stroke: currentColor;
  fill: none;
  stroke-width: 2;
}

.deploy-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 8px 16px;
  min-height: var(--control-height-sm);
  background: var(--action-primary-bg);
  color: var(--action-primary-fg);
  border: none;
  border-radius: 8px;
  font-size: 0.8125rem;
  font-weight: 700;
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
  min-width: 72px;
  white-space: nowrap;
  user-select: none;
}

.deploy-btn:hover:not(:disabled) {
  background: var(--action-primary-hover);
}

/* P2: 按钮 active 态微反馈 */
.deploy-btn:active:not(:disabled) {
  background: var(--action-primary-active);
  transition-duration: var(--motion-duration-micro);
}

.deploy-btn:disabled {
  opacity: 0.7;
  cursor: not-allowed;
}

.deploy-btn.is-loading {
  background: var(--action-primary-bg);
}

.btn-spinner {
  width: 14px;
  height: 14px;
  border: 2px solid color-mix(in srgb, currentColor 30%, transparent);
  border-top-color: currentColor;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

/* 详情弹窗 */
.detail-loading {
  padding: 24px;
}

.detail-skeleton {
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.skeleton-header {
  display: flex;
  gap: 16px;
  align-items: flex-start;
}

.skeleton-header .skeleton-logo {
  width: 80px;
  height: 80px;
  border-radius: 16px;
}

.skeleton-info {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.skeleton-title {
  height: 24px;
  width: 40%;
  border-radius: 4px;
  background: linear-gradient(90deg, var(--bg-tertiary) 25%, var(--border-subtle) 50%, var(--bg-tertiary) 75%);
  background-size: 200% 100%;
  animation: shimmer 1.5s infinite;
}

.skeleton-meta {
  height: 16px;
  width: 60%;
  border-radius: 4px;
  background: linear-gradient(90deg, var(--bg-tertiary) 25%, var(--border-subtle) 50%, var(--bg-tertiary) 75%);
  background-size: 200% 100%;
  animation: shimmer 1.5s infinite;
}

.skeleton-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.skeleton-line {
  height: 14px;
  width: 100%;
  border-radius: 4px;
  background: linear-gradient(90deg, var(--bg-tertiary) 25%, var(--border-subtle) 50%, var(--bg-tertiary) 75%);
  background-size: 200% 100%;
  animation: shimmer 1.5s infinite;
}

.skeleton-line.short {
  width: 60%;
}

.app-detail {
  padding: 8px;
}

.detail-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 20px;
  margin-bottom: 24px;
  padding: 16px;
  background: var(--bg-secondary);
  border-radius: 12px;
  border: 1px solid var(--border-subtle);
}

.header-left {
  display: flex;
  gap: 20px;
  align-items: center;
  flex: 1;
}

.detail-header .dynamic-app-icon {
  flex-shrink: 0;
}

.detail-info {
  flex: 1;
  min-width: 0;
}

.info-row {
  display: flex;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
}

.info-row > * {
  flex-shrink: 0;
}

.info-row h2 {
  font-size: var(--text-dialog-size);
  font-weight: 600;
  margin: 0;
  color: var(--text-primary);
}

.category-badge {
  padding: 4px 12px;
  background: var(--color-primary-100);
  color: var(--status-primary-fg);
  border-radius: 6px;
  font-size: 0.75rem;
  font-weight: 500;
}

.version {
  font-size: 0.875rem;
  color: var(--text-tertiary);
  font-family: monospace;
  padding: 2px 8px;
  background: var(--bg-tertiary);
  border-radius: 4px;
}

.btn-deploy {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 12px 24px;
  font-size: var(--text-body-size);
  font-weight: 600;
  white-space: nowrap;
}

.link-btn {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  background: var(--bg-secondary);
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  color: var(--text-secondary);
  font-size: 0.8125rem;
  text-decoration: none;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

.link-btn:hover {
  background: var(--bg-tertiary);
  color: var(--text-primary);
}

.link-btn svg {
  stroke: currentColor;
  fill: none;
  stroke-width: 2;
}

.btn-deploy {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 10px 20px;
  min-height: var(--control-height);
  background: var(--action-primary-bg);
  border: none;
  border-radius: 8px;
  color: var(--action-primary-fg);
  font-size: var(--text-body-size);
  font-weight: 500;
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

.btn-deploy:hover {
  background: var(--action-primary-hover);
}

.btn-deploy:active { background: var(--action-primary-active); }

.detail-body {
  border-top: 1px solid var(--border-subtle);
  padding-top: 20px;
}

.detail-description {
  margin-bottom: 24px;
}

.detail-description h4 {
  font-size: var(--text-section-size);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0 0 12px;
}

.detail-description p {
  font-size: 0.9375rem;
  color: var(--text-secondary);
  line-height: 1.7;
  margin: 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.detail-screenshots h4 {
  font-size: var(--text-section-size);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0 0 12px;
}

.screenshot-list {
  display: flex;
  gap: 12px;
  overflow-x: auto;
  padding-bottom: 8px;
}

.screenshot-list img {
  width: 200px;
  height: 120px;
  object-fit: cover;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  cursor: zoom-in;
  transition: transform var(--motion-duration-quick) var(--motion-ease-out);
}

.screenshot-list img:hover {
  transform: scale(1.02);
}

/* 按钮 */
.btn {
  padding: 10px 20px;
  border-radius: 8px;
  font-size: 0.875rem;
  font-weight: 500;
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
  border: none;
}

.btn-secondary {
  background: var(--action-secondary-bg);
  color: var(--text-primary);
  border: 1px solid var(--action-secondary-border);
}

.btn-secondary:hover {
  background: var(--action-secondary-hover);
}

.btn-primary {
  background: var(--action-primary-bg);
  color: var(--action-primary-fg);
}

.btn-primary:hover {
  background: var(--action-primary-hover);
}

.btn-primary:active { background: var(--action-primary-active); }

/* 图片预览 */
.image-preview-overlay {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  background: rgba(0, 0, 0, 0.9);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 40px;
}

.image-preview-panel {
  position: relative;
  max-width: 100%;
  max-height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  outline: none;
}

.image-preview-panel img {
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
  border-radius: 8px;
}

.close-preview {
  position: absolute;
  top: 20px;
  right: 20px;
  width: 40px;
  height: 40px;
  border-radius: 50%;
  background: rgba(255, 255, 255, 0.1);
  border: none;
  color: white;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

.close-preview:hover {
  background: rgba(255, 255, 255, 0.2);
}

.close-preview:focus-visible {
  outline: 2px solid var(--text-inverse);
  outline-offset: 2px;
}

.close-preview svg {
  stroke: currentColor;
  fill: none;
  stroke-width: 2;
}

/* 响应式 */
@media (max-width: 768px) {
  .appstore-page {
    height: auto;
    min-height: 100%;
    overflow: visible;
  }
  
  .toolbar {
    position: relative;
    align-items: stretch;
  }
  
  .catalog-toolbar .filter-toolbar .toolbar-left {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 112px;
    align-items: center;
    gap: 8px;
    min-width: 0;
    width: 100%;
  }

  .catalog-toolbar .filter-toolbar .toolbar-left > .search-input-wrapper,
  .catalog-toolbar .filter-toolbar .toolbar-left > .sort-control {
    width: 100%;
    min-width: 0;
    max-width: 100%;
    min-height: 38px;
  }
  
  .category-tabs-wrapper {
    order: 0;
    flex: 1 1 100px;
    width: auto;
    min-width: 0;
    margin: 0;
  }

  .catalog-toolbar .category-toolbar {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .catalog-toolbar .category-toolbar .toolbar-right { width: auto; gap: 4px; margin-left: 0; }
  .category-toolbar .store-status-chip { width: 24px; height: 28px; padding: 0; justify-content: center; }
  .category-toolbar .store-status-text { display: none; }
  
  .apps-grid,
  .loading-grid {
    grid-template-columns: 1fr;
  }
  
  .detail-header {
    flex-direction: column;
    gap: 16px;
  }
  
  .info-row h2 {
    font-size: var(--text-dialog-size);
  }
  
  .image-preview-overlay {
    padding: 20px;
  }
}
</style>
