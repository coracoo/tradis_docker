<template>
  <router-view />
  <GlobalTooltip />
  <DeployTaskFloat />
</template>

<script setup>
import { onBeforeUnmount, onMounted } from 'vue'
import GlobalTooltip from '@/components/ui/GlobalTooltip.vue'
import DeployTaskFloat from '@/components/tasks/DeployTaskFloat.vue'
import { installFadingOverflow } from '@/utils/fadingOverflow.js'
import '@/assets/css/fadingOverflow.css'

let stopOverflow
onMounted(() => { stopOverflow = installFadingOverflow() })
onBeforeUnmount(() => stopOverflow?.())
</script>
