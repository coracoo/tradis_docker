<template>
  <div class="app-description-tooltip">
    <FadingScrollText
      as="p"
      class="app-description-tooltip__trigger"
      :tabindex="hasDescription ? 0 : undefined"
      :data-tooltip="hasDescription ? text : undefined"
    >
      {{ displayText }}
    </FadingScrollText>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import FadingScrollText from '@/components/ui/FadingScrollText.vue'

const props = defineProps({
  text: {
    type: String,
    default: ''
  },
  fallback: {
    type: String,
    default: '暂无描述'
  }
})

const hasDescription = computed(() => Boolean(props.text?.trim()))
const displayText = computed(() => hasDescription.value ? props.text : props.fallback)
</script>

<style scoped>
.app-description-tooltip {
  position: relative;
  flex: 1;
  min-width: 0;
}

.app-description-tooltip__trigger {
  --fading-text-height: 4.5em;
  margin: 0;
  color: var(--resource-muted);
  font-size: var(--text-meta-size);
  line-height: 1.5;
  overflow-wrap: anywhere;
}

.app-description-tooltip__trigger:focus-visible {
  border-radius: 4px;
  outline: 2px solid color-mix(in srgb, var(--resource-accent) 45%, transparent);
  outline-offset: 2px;
}

</style>
