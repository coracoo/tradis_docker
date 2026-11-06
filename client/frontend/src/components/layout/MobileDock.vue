<template>
  <nav class="mobile-dock" role="navigation" aria-label="移动端底部导航">
    <div class="dock-items">
      <SlidingSelectionIndicator active-selector=".dock-item[aria-current='page']" />
      <button
        v-for="item in dockItems"
        :key="item.path"
        type="button"
        class="dock-item"
        :class="{ 'dock-item-active': isActive(item.path) }"
        :aria-label="item.label"
        :aria-current="isActive(item.path) ? 'page' : null"
        @click="navigate(item.path)"
      >
        <div class="dock-icon">
          <DynamicIcon :name="item.icon" :size="22" />
        </div>
        <span class="dock-label">{{ item.label }}</span>
      </button>
    </div>
  </nav>
</template>

<script setup>
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { sidebarCatalog } from '@edition/sidebar-catalog'
import DynamicIcon from '../ui/DynamicIcon.vue'
import SlidingSelectionIndicator from '../ui/SlidingSelectionIndicator.vue'

const route = useRoute()
const router = useRouter()
const primaryDockPaths = new Set(['/', '/containers', '/compose', '/appstore'])
const moreRoutePrefixes = sidebarCatalog.flatMap(section => section.items.map(item => item.path))
  .filter(path => !primaryDockPaths.has(path))

// Dock 项目 - 统一显示容器+Compose，无项目页面
const dockItems = computed(() => [
  { path: '/', label: '概览', icon: 'dashboard' },
  { path: '/containers', label: '容器', icon: 'container' },
  { path: '/compose', label: 'Compose', icon: 'compose' },
  { path: '/appstore', label: '商店', icon: 'store' },
  { path: '/more', label: '更多', icon: 'more-vertical' }
])

function isActive(path) {
  if (path === '/') {
    return route.path === '/'
  }
  if (path === '/more') {
    return [...moreRoutePrefixes, '/settings'].some(prefix => route.path.startsWith(prefix))
  }
  return route.path.startsWith(path)
}

function navigate(path) {
  if (path === '/more') {
    // 可以展开更多菜单
    return
  }
  router.push(path)
}
</script>

<style scoped>
.mobile-dock {
  position: fixed;
  bottom: 0;
  left: 0;
  right: 0;
  height: 64px;
  background: var(--sidebar-bg);
  border-top: 1px solid var(--sidebar-line);
  box-shadow: var(--surface-shadow);
  z-index: 100;
  display: none;
}

.dock-items {
  --selection-indicator-bg: var(--sidebar-selected);
  position: relative;
  isolation: isolate;
  display: flex;
  align-items: center;
  justify-content: space-around;
  height: 100%;
  padding: 0 8px;
  padding-bottom: env(safe-area-inset-bottom, 0);
}

.dock-item {
  position: relative;
  z-index: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 8px 12px;
  border-radius: var(--control-radius);
  color: var(--sidebar-muted);
  background: transparent;
  border: none;
  cursor: pointer;
  transition: color var(--motion-duration-quick) var(--motion-ease-out), background-color var(--motion-duration-quick) var(--motion-ease-out);
  flex: 1;
  max-width: 80px;
}

.dock-item:hover:not(.dock-item-active) {
  color: var(--sidebar-ink);
  background: var(--sidebar-hover);
}

.dock-item-active {
  color: var(--sidebar-selected-fg, var(--sidebar-ink));
}

.dock-item:focus-visible {
  outline: 2px solid var(--sidebar-focus);
  outline-offset: -2px;
}

.dock-icon {
  width: 24px;
  height: 24px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.dock-label {
  font-size: var(--text-meta-size);
  font-weight: 500;
}

/* 只在移动端显示 */
@media (max-width: 768px) {
  .mobile-dock {
    display: block;
  }
}
</style>
