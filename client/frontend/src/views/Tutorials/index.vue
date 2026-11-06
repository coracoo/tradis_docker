<template>
  <ResourceWorkbench>
    <TutorialGate
      :checking="licenseChecking"
      :entitled="entitled"
      v-bind="tutorialGateCopy"
    >
    <div class="tutorial-page" :class="{ 'has-chat': tutorialGoActionsEnabled && selectedArticle }" role="main" aria-label="教程中心">
    <aside class="tutorial-list" aria-label="教程列表">
      <div class="list-header">
        <div>
          <h1>教程中心</h1>
          <p>{{ manifestSummary }}</p>
        </div>
        <button class="icon-btn" title="刷新" @click="loadManifest(true)">
          <DynamicIcon name="refresh" :size="16" />
        </button>
      </div>

      <div class="search-row">
        <DynamicIcon name="search" :size="16" />
        <input v-model="query" type="search" placeholder="搜索教程" />
      </div>

      <div v-if="tutorialGoActionsEnabled && customRSSConfigured" class="tutorial-actions">
        <button class="compact-action" :disabled="loading || resettingSource" @click="useOfficialTutorials">使用官方教程</button>
      </div>
      <p v-if="manifestError" class="tutorial-load-error" role="alert">{{ manifestError }}</p>

      <div class="tutorial-nav-scroll">
        <div v-if="loading && articles.length === 0" class="state">
          <DynamicIcon name="loading" :size="24" />
          <span>加载中...</span>
        </div>
        <div v-else-if="filteredArticles.length === 0 && !manifestError" class="state">
          <DynamicIcon name="book-open" :size="24" />
          <span>{{ tutorialGoActionsEnabled ? '暂无教程' : '暂无教程，请在设置中配置教程 RSS 地址' }}</span>
        </div>
        <template v-else>
          <button
            v-for="article in filteredArticles"
            :key="article.slug"
            class="article-item"
            :class="{ active: article.slug === selectedSlug }"
            @click="selectArticle(article.slug)"
          >
            <span class="article-title">{{ article.title }}</span>
            <time v-if="article.updated_at" class="article-time" :datetime="article.updated_at">
              {{ formatDate(article.updated_at) }}
            </time>
          </button>
        </template>
      </div>
    </aside>

    <section class="tutorial-detail" aria-label="教程详情">
      <div v-if="detailLoading" class="detail-state">
        <DynamicIcon name="loading" :size="28" />
        <span>加载正文...</span>
      </div>
      <div v-else-if="!selectedArticle" class="detail-state">
        <DynamicIcon name="book-open" :size="32" />
        <span>选择一篇教程开始阅读</span>
      </div>
      <article v-else class="article-detail">
        <nav v-if="headings.length" class="article-outline" aria-label="文章目录">
          <span class="outline-label">本文目录</span>
          <button v-for="heading in headings" :key="heading.id" type="button" :class="{ active: activeHeading === heading.id }" :aria-current="activeHeading === heading.id ? 'location' : undefined" :style="{ paddingInlineStart: `${8 + (heading.level - 1) * 8}px` }" @click="jumpToHeading(heading.id)">{{ heading.title }}</button>
        </nav>
        <div class="article-reading">
        <div class="article-toolbar">
          <button
            v-if="tutorialGoActionsEnabled && (summaryLoading || !activeSummary)"
            class="compact-action ai-auxiliary"
            :disabled="summaryLoading"
            @click="summarizeArticle"
          >
            <DynamicIcon :name="summaryLoading ? 'loading' : 'sparkles'" :size="14" />
            {{ summaryLoading ? '总结中...' : 'AI 总结' }}
          </button>
          <button
            v-else-if="tutorialGoActionsEnabled"
            class="compact-action summary-toggle"
            @click="toggleSummaryVisibility"
          >
            <DynamicIcon :name="summaryVisible ? 'eye-off' : 'eye'" :size="14" />
            {{ summaryVisible ? '隐藏总结' : '显示总结' }}
          </button>
          <button
            v-if="tutorialGoActionsEnabled && activeSummary && !summaryLoading"
            class="compact-action icon-only summary-refresh"
            title="重新生成 AI 总结"
            aria-label="重新生成 AI 总结"
            @click="summarizeArticle"
          >
            <DynamicIcon name="refresh" :size="14" />
          </button>
          <button v-if="tutorialGoActionsEnabled" class="compact-action is-primary" @click="sendToAI">
            <DynamicIcon name="bot" :size="14" />
            AI 部署
          </button>
          <a
            v-if="originalURL"
            class="compact-action"
            :href="originalURL"
            target="_blank"
            rel="noopener noreferrer"
          >
            <DynamicIcon name="external-link" :size="14" />
            跳转原文
          </a>
        </div>
        <section v-if="tutorialGoActionsEnabled && summaryVisible" class="ai-summary" aria-live="polite">
          <div class="ai-summary-label">
            <DynamicIcon name="sparkles" :size="15" />
            <span>AI 总结</span>
          </div>
          <div class="ai-summary-content" v-html="renderedAISummary"></div>
        </section>
        <div
          ref="markdownRoot"
          class="markdown-content"
          v-html="renderedContent"
          @click="handleMarkdownAction"
          @keydown="handleMarkdownKeydown"
        ></div>
        </div>
      </article>
    </section>
    <component :is="TutorialChat" v-if="tutorialGoActionsEnabled && selectedArticle" :key="`${selectedArticle.source_url || ''}:${selectedSlug}`" :slug="selectedSlug" :source-url="selectedArticle.source_url || ''" :title="selectedArticle.title" />
    </div>
    <div
      v-if="previewImageURL"
      class="tutorial-image-preview"
      role="dialog"
      aria-modal="true"
      aria-label="教程图片预览"
      @click.self="previewImageURL = ''"
    >
      <button class="preview-close" type="button" title="关闭" @click="previewImageURL = ''">
        <DynamicIcon name="close" :size="18" />
      </button>
      <img :src="previewImageURL" alt="教程图片预览" />
    </div>
    </TutorialGate>
  </ResourceWorkbench>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import ResourceWorkbench from '@/components/resource-workbench/ResourceWorkbench.vue'
import { getTutorialArticle, getTutorialManifest } from '@/api/tutorialsRead.js'
import settings from '@/api/settings.js'
import { renderSafeMarkdown } from '@/utils/markdown.js'
import {
  TutorialGate,
  TutorialChat,
  tutorialGateCopy,
  tutorialGoActionsEnabled,
  tutorialAccessDeniedMessage,
  loadTutorialAccess,
  checkTutorialGoFeature,
  openTutorialAgentRun,
  getCachedTutorialSummary,
  getTutorialAsset,
  getTutorialSummary
} from '@edition/tutorial-actions'
import { useToast } from '@/composables/useToast.js'
import { copyToClipboard } from '@/utils/helpers.js'
import { useTutorialAssets } from './useTutorialAssets.js'

const SUMMARY_VISIBILITY_KEY = 'tutorial_summary_visibility_v1'

const route = useRoute()
const router = useRouter()
const toast = useToast()
const licenseChecking = ref(true)
const entitled = ref(false)
const loading = ref(false)
const manifestError = ref('')
const customRSSConfigured = ref(false)
const resettingSource = ref(false)
const detailLoading = ref(false)
const query = ref('')
const articles = ref([])
const selectedSlug = ref(String(route.params.slug || ''))
const selectedArticle = ref(null)
const manifestCursor = ref('')
const summaries = ref({})
const summaryLoadingSlug = ref('')
const summaryVisibility = ref(readSummaryVisibility())
const markdownRoot = ref(null)
const previewImageURL = ref('')
const headings = ref([])
const activeHeading = ref('')
let headingObserver
let tutorialSourceRevision = 0
let articleRequest = 0
const originalURL = computed(() => {
  try {
    const url = new URL(selectedArticle.value?.original_url || '')
    return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password ? url.href : ''
  } catch { return '' }
})

function jumpToHeading(id) {
  const heading = markdownRoot.value?.querySelector(`#${id}`)
  heading?.scrollIntoView({ behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth', block: 'start' })
  activeHeading.value = id
}

async function decorateArticleOutline() {
  await nextTick()
  headingObserver?.disconnect()
  const nodes = [...(markdownRoot.value?.querySelectorAll('h1, h2, h3, h4, h5, h6') || [])]
  headings.value = nodes.map((node, index) => {
    node.id = `tutorial-heading-${index}`
    return { id: node.id, title: node.textContent.trim(), level: Number(node.tagName.slice(1)) }
  })
  activeHeading.value = headings.value[0]?.id || ''
  if (typeof IntersectionObserver !== 'undefined') {
    headingObserver = new IntersectionObserver(entries => {
      const visible = entries.filter(entry => entry.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
      if (visible[0]) activeHeading.value = visible[0].target.id
    }, { root: markdownRoot.value?.closest('.tutorial-detail'), rootMargin: '-64px 0px -60% 0px' })
    nodes.forEach(node => headingObserver.observe(node))
  }
}
onBeforeUnmount(() => {
  headingObserver?.disconnect()
  tutorialSourceRevision++
  articleRequest++
})

const filteredArticles = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return articles.value
  return articles.value.filter((item) => {
    return [item.title, item.summary, item.category, ...(item.tags || [])]
      .some(value => String(value || '').toLowerCase().includes(q))
  })
})

const manifestSummary = computed(() => {
  if (articles.value.length === 0) return tutorialGoActionsEnabled ? '官方部署文章与实战指南' : '自定义 RSS 教程'
  return `${articles.value.length} 篇教程`
})

const renderedContent = computed(() => {
  return renderSafeMarkdown(selectedArticle.value?.content || '')
})

const tutorialContentKey = computed(() => {
  const article = selectedArticle.value
  return `${selectedSlug.value}:${article?.fingerprint || ''}:${article?.content?.length || 0}`
})

const { retryTutorialAsset } = useTutorialAssets({
  root: markdownRoot,
  contentKey: tutorialContentKey,
  fetchAsset: getTutorialAsset
})

const activeSummary = computed(() => {
  return summaries.value[selectedSlug.value] || ''
})

const summaryVisible = computed(() => {
  if (!activeSummary.value) return false
  return summaryVisibility.value[selectedSlug.value] !== false
})

const renderedAISummary = computed(() => {
  return renderSafeMarkdown(activeSummary.value)
})

const summaryLoading = computed(() => {
  return summaryLoadingSlug.value === selectedSlug.value
})

function formatDate(value) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleDateString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' })
}

function readSummaryVisibility() {
  try {
    const parsed = JSON.parse(localStorage.getItem(SUMMARY_VISIBILITY_KEY) || '{}')
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : {}
  } catch {
    return {}
  }
}

function setSummaryVisibility(slug, visible) {
  if (!slug) return
  summaryVisibility.value = { ...summaryVisibility.value, [slug]: Boolean(visible) }
  localStorage.setItem(SUMMARY_VISIBILITY_KEY, JSON.stringify(summaryVisibility.value))
}

function toggleSummaryVisibility() {
  if (!activeSummary.value) return
  setSummaryVisibility(selectedSlug.value, !summaryVisible.value)
}

async function loadCachedSummary(slug, sourceRevision = tutorialSourceRevision) {
  if (!tutorialGoActionsEnabled || !slug || summaries.value[slug] || sourceRevision !== tutorialSourceRevision) return
  try {
    const response = await getCachedTutorialSummary(slug)
    if (sourceRevision !== tutorialSourceRevision) return
    const summary = String(response?.summary || '').trim()
    if (summary) summaries.value = { ...summaries.value, [slug]: summary }
  } catch {
    // 缓存不存在、过期或许可不可用时保持正文阅读，不弹出错误。
  }
}

async function loadManifest(force = false) {
  loading.value = true
  manifestError.value = ''
  try {
    const params = force ? { refresh: '1', _: Date.now().toString() } : {}
    const data = await getTutorialManifest(params)
    articles.value = Array.isArray(data?.articles) ? data.articles : []
    manifestCursor.value = data?.cursor || ''
    if (!selectedSlug.value && articles.value.length > 0) {
      await selectArticle(articles.value[0].slug)
    } else if (selectedSlug.value) {
      await selectArticle(selectedSlug.value, false)
    }
  } catch (error) {
    manifestError.value = error?.message || '获取教程列表失败，请检查 RSS 配置后重试。'
    console.error('加载教程列表失败:', error)
  } finally {
    loading.value = false
  }
}

async function useOfficialTutorials() {
  if (!tutorialGoActionsEnabled || resettingSource.value) return
  resettingSource.value = true
  try {
    await settings.saveGlobal({ tutorialRSSURL: '' })
    const saved = await settings.getGlobal()
    if (String(saved.tutorialRSSURL || '').trim()) {
      throw new Error('自定义 RSS 仍然生效，请检查容器的 TUTORIAL_RSS_URL 配置。')
    }
    customRSSConfigured.value = false
    tutorialSourceRevision++
    articleRequest++
    summaries.value = {}
    summaryLoadingSlug.value = ''
    articles.value = []
    selectedSlug.value = ''
    selectedArticle.value = null
    await loadManifest(true)
  } catch (error) {
    toast.error(error?.message || '切换官方教程失败')
  } finally { resettingSource.value = false }
}

async function selectArticle(slug, updateRoute = true) {
  if (!slug) return
  const request = ++articleRequest
  const sourceRevision = tutorialSourceRevision
  if (selectedSlug.value !== slug) selectedArticle.value = null
  selectedSlug.value = slug
  if (updateRoute && route.params.slug !== slug) {
    router.push(`/tutorials/${encodeURIComponent(slug)}`)
  }
  detailLoading.value = true
  try {
    const detail = await getTutorialArticle(slug)
    const meta = articles.value.find(item => item.slug === slug) || {}
    if (request === articleRequest && selectedSlug.value === slug) selectedArticle.value = { ...meta, ...detail }
  } catch (error) {
    console.error('加载教程正文失败:', error)
    if (request === articleRequest && selectedSlug.value === slug) {
      selectedArticle.value = articles.value.find(item => item.slug === slug) || null
    }
  } finally {
    if (request === articleRequest && selectedSlug.value === slug) detailLoading.value = false
  }
  await loadCachedSummary(slug, sourceRevision)
}

async function summarizeArticle() {
  const slug = String(selectedArticle.value?.slug || selectedSlug.value || '').trim()
  if (!slug || summaryLoadingSlug.value) return
  const sourceRevision = tutorialSourceRevision
  const entitled = await checkTutorialGoFeature().catch(() => false)
  if (sourceRevision !== tutorialSourceRevision) return
  if (!entitled) {
    toast.warning(tutorialAccessDeniedMessage)
    return
  }
  summaryLoadingSlug.value = slug
  try {
    const response = await getTutorialSummary(slug, {
      refresh: Boolean(summaries.value[slug])
    })
    if (sourceRevision !== tutorialSourceRevision) return
    const summary = String(response?.summary || '').trim()
    if (!summary) throw new Error('AI 未返回总结内容')
    summaries.value = { ...summaries.value, [slug]: summary }
    setSummaryVisibility(slug, true)
    if (response?.warning) toast.warning(String(response.warning))
  } catch (error) {
    if (sourceRevision === tutorialSourceRevision) toast.error(error?.message || 'AI 总结失败')
  } finally {
    if (sourceRevision === tutorialSourceRevision && summaryLoadingSlug.value === slug) summaryLoadingSlug.value = ''
  }
}

async function sendToAI() {
  if (!selectedArticle.value) return
  const entitled = await checkTutorialGoFeature().catch(() => false)
  if (!entitled) {
    toast.warning(tutorialAccessDeniedMessage)
    return
  }
  const slug = String(selectedArticle.value.slug || selectedSlug.value || '').trim()
  if (!slug) {
    toast.error('教程标识无效')
    return
  }
  openTutorialAgentRun({ ...selectedArticle.value, slug }, router)
}

async function decorateTutorialCodeBlocks() {
  await nextTick()
  markdownRoot.value?.querySelectorAll('pre').forEach((block) => {
    if (block.querySelector('.tutorial-code-copy')) return
    const button = document.createElement('button')
    button.type = 'button'
    button.className = 'tutorial-code-copy'
    button.dataset.tutorialAction = 'copy-code'
    button.textContent = '复制'
    block.appendChild(button)
  })
}

async function handleMarkdownAction(event) {
  const copyButton = event.target.closest?.('[data-tutorial-action="copy-code"]')
  if (copyButton) {
    const code = copyButton.closest('pre')?.querySelector('code')?.textContent || ''
    if (!code) return
    const ok = await copyToClipboard(code)
    if (ok) {
      copyButton.textContent = '已复制'
      window.setTimeout(() => { copyButton.textContent = '复制' }, 1200)
    } else {
      toast.error('复制失败')
    }
    return
  }
  const image = event.target.closest?.('img[data-tutorial-asset]')
  if (!image) return
  if (image.dataset.assetState === 'error') {
    await retryTutorialAsset(image)
    return
  }
  if (image.dataset.assetState === 'ready' && image.src) {
    previewImageURL.value = image.src
  }
}

function handleMarkdownKeydown(event) {
  if (event.key !== 'Enter' && event.key !== ' ') return
  const image = event.target.closest?.('img[data-tutorial-asset]')
  if (!image) return
  event.preventDefault()
  void handleMarkdownAction({ target: image })
}

onMounted(async () => {
  try {
    entitled.value = await loadTutorialAccess()
    if (entitled.value) {
      if (tutorialGoActionsEnabled) {
        try {
          const saved = await settings.getGlobal()
          customRSSConfigured.value = !!String(saved.tutorialRSSURL || '').trim()
        } catch { /* The tutorial request reports its own load failure. */ }
      }
      await loadManifest(false)
    }
  } catch (error) {
    toast.error(error?.message || '读取教程权限失败')
  } finally {
    licenseChecking.value = false
  }
})

watch(() => route.params.slug, (slug) => {
  const next = String(slug || '')
  if (entitled.value && next && next !== selectedSlug.value) {
    selectArticle(next, false)
  }
})

watch([tutorialContentKey, markdownRoot], async () => {
  previewImageURL.value = ''
  await decorateTutorialCodeBlocks()
  await decorateArticleOutline()
}, { flush: 'post' })
</script>

<style scoped>
.tutorial-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 0 16px 12px; }
.tutorial-load-error { margin: 0; padding: 12px 16px; color: var(--status-danger-fg); font-size: var(--text-body-size); line-height: 1.5; }
.tutorial-page {
  box-sizing: border-box;
  display: grid;
  grid-template-columns: var(--workspace-sidebar-width) minmax(0, 1fr);
  gap: 14px;
  height: 100%;
  min-height: 0;
  padding-bottom: 22px;
  overflow: hidden;
  color: var(--resource-ink);
}

.tutorial-page.has-chat { grid-template-columns: minmax(170px, 0.65fr) minmax(0, 2.8fr) minmax(280px, 1.1fr); }
.article-outline { position: sticky; top: 20px; align-self: start; max-height: calc(100vh - 220px); overflow-y: auto; padding-block: 16px; }
.outline-label { display: block; margin: 0 8px 12px; color: var(--text-tertiary); font-size: var(--text-meta-size); }
.article-outline button { display: block; width: 100%; border: 0; border-left: 2px solid var(--border-subtle); background: transparent; color: var(--text-secondary); padding: 6px 8px; text-align: left; font-size: var(--text-meta-size); line-height: 1.5; cursor: pointer; }
.article-outline button:hover { color: var(--color-primary-600); border-left-color: var(--color-primary-500); background: var(--bg-secondary); }
.article-outline button.active { color: var(--color-primary-600); border-left-color: var(--color-primary-500); background: var(--bg-selected); }
.article-reading { min-width: 0; }
.markdown-content :deep(:is(h1, h2, h3, h4, h5, h6)) { scroll-margin-top: 76px; }
@media (max-width: 1200px) { .tutorial-page.has-chat { grid-template-columns: 170px minmax(0, 1fr); } .tutorial-page.has-chat > :last-child { grid-column: 1 / -1; min-height: 460px; } .tutorial-page.has-chat { overflow-y: auto; } }
@media (max-width: 760px) { .tutorial-page.has-chat { grid-template-columns: minmax(0, 1fr); } }

.tutorial-list,
.tutorial-detail {
  background: var(--resource-panel);
  border: 1px solid var(--resource-line);
  border-radius: 12px;
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
  min-height: 0;
}

.tutorial-list {
  display: flex;
  flex-direction: column;
  overflow: hidden;
  overscroll-behavior: contain;
  background: var(--sidebar-bg);
  border-radius: var(--panel-radius);
  box-shadow: var(--surface-shadow);
}

.list-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 14px 12px 10px;
}

.list-header h1 {
  margin: 0;
  font-size: var(--text-body-size);
  line-height: 1.25;
  font-weight: 600;
  color: var(--text-primary);
}

.list-header p,
.article-time {
  color: var(--text-secondary);
}

.list-header p {
  margin: 0.28rem 0 0;
  font-size: var(--text-meta-size);
  line-height: 1.35;
}

.icon-btn {
  width: 32px;
  height: 32px;
  border: 1px solid var(--resource-line);
  border-radius: 8px;
  background: var(--bg-elevated);
  color: var(--text-secondary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background-color var(--motion-duration-quick) var(--motion-ease-out), border-color var(--motion-duration-quick) var(--motion-ease-out), color var(--motion-duration-quick) var(--motion-ease-out);
}

.icon-btn:hover {
  border-color: var(--resource-line-strong);
  background: var(--resource-row-hover);
  color: var(--text-primary);
}

.icon-btn:focus-visible,
.article-item:focus-visible,
.compact-action:focus-visible {
  outline: 3px solid color-mix(in srgb, var(--color-primary-500) 24%, transparent);
  outline-offset: 2px;
}

.search-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  height: 40px;
  padding: 0 12px;
  border: 1px solid var(--resource-line);
  border-radius: 8px;
  background: var(--bg-elevated);
  margin: 0 12px 10px;
  color: var(--text-tertiary);
  flex: 0 0 auto;
  transition: border-color var(--motion-duration-quick) var(--motion-ease-out), box-shadow var(--motion-duration-quick) var(--motion-ease-out);
}

.search-row:focus-within {
  border-color: var(--color-primary-400);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--color-primary-500) 16%, transparent);
}

.search-row input {
  width: 100%;
  border: 0;
  outline: 0;
  background: transparent;
  color: var(--resource-muted);
  font-family: var(--font-sans, Inter, ui-sans-serif, system-ui, sans-serif);
  font-size: 0.8125rem;
  font-weight: 400;
}

.search-row input::placeholder {
  color: var(--text-tertiary);
}

.tutorial-nav-scroll {
  flex: 1 1 auto;
  min-height: 0;
  padding: 0 6px 8px;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-gutter: stable;
}

.article-item {
  position: relative;
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 6px;
  margin-bottom: 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  background: transparent;
  text-align: left;
  cursor: pointer;
  transition: background-color var(--motion-duration-quick) var(--motion-ease-out), color var(--motion-duration-quick) var(--motion-ease-out);
}

.article-item:hover {
  background: var(--resource-row-hover);
}

.article-item.active {
  background: var(--sidebar-selected);
  border-color: var(--border-default);
}

.article-title {
  font-size: 0.8125rem;
  line-height: 1.5;
  font-weight: 600;
  color: var(--text-primary);
}

.article-time {
  font-size: var(--text-meta-size);
  line-height: 1.25;
}

.tutorial-detail {
  min-width: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-gutter: stable;
}

.article-detail {
  display: grid;
  grid-template-columns: minmax(100px, 140px) minmax(0, 1fr);
  gap: 20px;
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  max-width: 1200px;
  margin: 0 auto;
  padding: 0 20px 40px;
}

.article-detail:not(:has(.article-outline)) { grid-template-columns: minmax(0, 1fr); }
@media (max-width: 760px) { .article-detail { grid-template-columns: minmax(0, 1fr); } .article-outline { position: relative; top: 0; max-height: 180px; } }

.article-toolbar {
  position: sticky;
  top: 0;
  z-index: 5;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 0.4rem;
  flex-wrap: wrap;
  min-height: 58px;
  margin-bottom: 1.15rem;
  padding: 12px 0;
  border-bottom: 1px solid var(--resource-line);
  background: color-mix(in srgb, var(--resource-panel) 96%, transparent);
}

.compact-action {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 0.32rem;
  height: var(--control-height-sm);
  padding: 0 0.62rem;
  border-radius: 7px;
  border: 1px solid var(--resource-line);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: 0.75rem;
  font-weight: 560;
  text-decoration: none;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color var(--motion-duration-quick) var(--motion-ease-out), color var(--motion-duration-quick) var(--motion-ease-out), background var(--motion-duration-quick) var(--motion-ease-out);
}

.compact-action:hover:not(:disabled) {
  border-color: var(--border-default);
  background: var(--bg-tertiary);
  color: var(--text-primary);
}

.compact-action:disabled {
  cursor: wait;
  opacity: 0.65;
}

.compact-action.is-primary {
  color: var(--status-info-fg);
  background: var(--bg-elevated);
  border-color: var(--border-default);
}

.compact-action.ai-auxiliary { color: var(--status-info-fg); }
.compact-action.ai-auxiliary:hover:not(:disabled) { color: var(--status-info-fg); background: var(--status-info-bg); }

.compact-action.is-primary:hover {
  color: var(--status-info-fg);
  background: var(--status-info-bg);
  border-color: var(--color-info-200);
}

.compact-action.icon-only {
  width: 30px;
  padding-inline: 0;
  justify-content: center;
}

.ai-summary {
  padding: 0.05rem 0 1.15rem;
  margin-bottom: 1.35rem;
  border-bottom: 1px solid var(--border-subtle);
}

.ai-summary-label {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  margin-bottom: 0.55rem;
  color: var(--status-primary-fg);
  font-size: 0.75rem;
  font-weight: 700;
}

.markdown-content { min-width: 0; margin-top: 0; }

.markdown-content :deep(.tutorial-code-copy) {
  position: sticky;
  top: 0;
  float: right;
  height: 26px;
  margin: -0.25rem -0.35rem 0.35rem 0.75rem;
  padding: 0 0.5rem;
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  background: var(--bg-elevated);
  color: var(--text-tertiary);
  font-size: var(--text-meta-size);
  cursor: pointer;
}

.markdown-content :deep(img) { cursor: zoom-in; }

.markdown-content :deep(img[data-asset-state='pending']),
.markdown-content :deep(img[data-asset-state='loading']) {
  width: 100%;
  min-height: 180px;
  background: var(--bg-tertiary);
}

.markdown-content :deep(img[data-asset-state='error']) {
  width: 100%;
  min-height: 120px;
  cursor: pointer;
  background: var(--bg-tertiary);
}

.tutorial-image-preview {
  position: fixed;
  inset: 0;
  z-index: 2100;
  display: grid;
  place-items: center;
  padding: 3rem;
  background: color-mix(in srgb, #000 78%, transparent);
}

.tutorial-image-preview > img {
  max-width: min(96vw, 1600px);
  max-height: 90vh;
  object-fit: contain;
}

.preview-close {
  position: fixed;
  top: 1rem;
  right: 1rem;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border: 1px solid color-mix(in srgb, #fff 28%, transparent);
  border-radius: 7px;
  background: color-mix(in srgb, #000 55%, transparent);
  color: #fff;
  cursor: pointer;
}

.state,
.detail-state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 0.6rem;
  color: var(--text-tertiary);
}

.state {
  min-height: 10rem;
}

.detail-state {
  min-height: 24rem;
}

@media (max-width: 720px) {
  .tutorial-page {
    grid-template-columns: 1fr;
    grid-template-rows: 240px minmax(0, 1fr);
  }

  .tutorial-list {
    max-height: 240px;
  }

  .article-toolbar {
    justify-content: flex-start;
  }
}

@media (max-width: 768px) {
  .tutorial-page {
    height: auto;
    min-height: 0;
    overflow: visible;
  }

  .tutorial-list {
    max-height: 42vh;
  }

  .tutorial-detail {
    overflow: visible;
  }

  .article-detail {
    padding: 0 16px 28px;
  }

  .article-toolbar {
    min-height: 54px;
    margin-bottom: 0.9rem;
    padding: 10px 0;
  }
}

@media (prefers-reduced-motion: reduce) {
  .icon-btn,
  .article-item,
  .compact-action {
    transition: none;
  }
}
</style>
