<template>
  <div class="sidebar-preferences">
    <p v-if="preferences.error" role="alert" class="form-hint">{{ preferences.error }}</p>
    <ActionButton v-if="!preferences.loaded && !preferences.loading" size="sm" @click="preferences.load">重试</ActionButton>
    <fieldset v-for="section in sidebarCatalog" :key="section.key" class="sidebar-section" :disabled="!preferences.loaded || preferences.saving">
      <legend>{{ section.title }}</legend>
      <div class="sidebar-switches">
        <div v-for="item in section.items" :key="item.path" class="sidebar-preference-row">
          <span class="sidebar-preference-name"><DynamicIcon :name="item.icon" :size="18" aria-hidden="true" />{{ item.label }}</span>
          <SwitchToggle :aria-label="item.label" :model-value="preferences.isVisible(item.path)"
            :disabled="!preferences.loaded || preferences.saving"
            @update:model-value="preferences.setVisible(item.path, $event)" />
        </div>
      </div>
    </fieldset>
  </div>
</template>

<script setup>
import { onMounted } from 'vue'
import { sidebarCatalog } from '@edition/sidebar-catalog'
import { useSidebarPreferencesStore } from '@/stores/sidebarPreferences.js'
import SwitchToggle from '@/components/ui/SwitchToggle.vue'
import ActionButton from '@/components/ui/ActionButton.vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'

const preferences = useSidebarPreferencesStore()
onMounted(() => { preferences.load() })
</script>

<style scoped>
.sidebar-preferences { display: grid; gap: 24px; }
.sidebar-section { min-width: 0; padding: 0; margin: 0; border: 0; }
.sidebar-section legend { padding: 0; margin-bottom: 12px; font-size: var(--text-body-size); font-weight: 600; color: var(--text-primary); }
.sidebar-switches { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 240px), 1fr)); gap: 8px 16px; }
.sidebar-preference-row { display: flex; align-items: center; justify-content: space-between; min-height: 48px; gap: 16px; padding: 12px 16px; border-radius: var(--radius-md); background: var(--bg-secondary); }
.sidebar-preference-name { display: inline-flex; align-items: center; gap: 10px; min-width: 0; font-size: var(--text-body-size); color: var(--text-primary); }
.sidebar-preference-name :deep(svg) { flex: none; color: var(--text-secondary); }
.sidebar-preference-row > .switch-toggle { flex: none; }
</style>
