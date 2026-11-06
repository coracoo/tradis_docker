<template>
  <span class="file-name-text" :title="name"><span class="file-name-text__stem">{{ parts.stem }}</span><span v-if="parts.extension" class="file-name-text__extension">{{ parts.extension }}</span></span>
</template>

<script setup>
// Public / Community shared; the complete original remains readable and copyable.
import { computed } from 'vue'
import { splitFileName } from '@/utils/fileName.js'

const props = defineProps({ name: { type: String, default: '' }, preserveExtension: { type: Boolean, default: true } })
const parts = computed(() => props.preserveExtension ? splitFileName(props.name) : { stem: props.name, extension: '' })
</script>

<style scoped>
.file-name-text { display: inline-flex; min-width: 0; max-width: 100%; vertical-align: bottom; white-space: nowrap; }
.file-name-text__stem { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.file-name-text__extension { flex: 0 0 auto; }
</style>
