<template>
  <Modal v-model:visible="dialogVisible" title="性能历史" width="880px">
    <div class="performance-history">
      <div class="history-controls">
        <label>时间范围
          <select v-model="days" aria-label="历史时间范围">
            <option :value="1">最近24小时</option>
            <option :value="7">最近7天</option>
            <option :value="30">最近30天</option>
          </select>
        </label>
        <span v-if="data" class="history-coverage">有效覆盖 <strong>{{ percent(data.coverage * 100) }}</strong></span>
      </div>
      <p v-if="loading" class="history-state" role="status">正在读取历史…</p>
      <p v-else-if="problem" class="history-state is-error" role="alert">{{ problem }}</p>
      <p v-else-if="!points.length" class="history-state" role="status">暂无可用历史</p>
      <template v-else>
        <div class="history-summary">
          <div><span>最近窗口 CPU 平均</span><strong>{{ percent(latestAverage) }}</strong></div>
          <div><span>CPU 最高已观测</span><strong>{{ percent(maxCPU) }}</strong></div>
          <div><span>内存最高用量</span><strong>{{ maxMemory === null ? '—' : formatBytes(maxMemory) }}</strong></div>
        </div>
        <div class="history-chart" aria-label="CPU历史，缺失记录保留空缺">
          <div class="history-chart-heading">
            <h4>CPU 负载</h4>
            <div class="history-legend"><span class="legend-average">窗口平均</span><span class="legend-peak">最高已观测</span></div>
          </div>
          <div class="history-plot">
            <div class="history-axis" aria-hidden="true"><span>100%</span><span>50%</span><span>0%</span></div>
            <svg viewBox="0 0 720 120" preserveAspectRatio="none" role="img" aria-label="CPU平均与最高已观测负载">
              <path d="M0 0H720 M0 60H720 M0 120H720" class="history-grid" aria-hidden="true" />
              <path :d="line('cpuMax')" class="history-peak" data-history-line="peak" />
              <path :d="line('cpuAverage')" class="history-average" data-history-line="average" />
            </svg>
          </div>
        </div>
        <p class="history-note">进程可见的被动采样；缺失不按空闲计算。{{ data.state === 'historical' ? '显示已保存记录，当前状态尚未核实。' : '' }}</p>
      </template>
    </div>
  </Modal>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import Modal from '@/components/feedback/Modal.vue'
import { getPerformanceHistory } from '@/api/system.js'
import { formatBytes } from '@/utils/format.js'

const props = defineProps({ visible: Boolean, environmentId: { type: String, default: 'local' } })
const emit = defineEmits(['update:visible'])
const dialogVisible = computed({ get: () => props.visible, set: value => emit('update:visible', value) })
const days = ref(1)
const data = ref(null)
const loading = ref(false)
const problem = ref('')
let revision = 0
let controller
const points = computed(() => Array.isArray(data.value?.points) ? data.value.points : [])
const numeric = value => typeof value === 'number' && Number.isFinite(value)
const percent = value => numeric(value) ? `${value.toFixed(1)}%` : '—'
const latestAverage = computed(() => [...points.value].reverse().find(point => numeric(point.cpuAverage))?.cpuAverage ?? null)
const maximum = key => {
  const values = points.value.map(point => point[key]).filter(numeric)
  return values.length ? Math.max(...values) : null
}
const maxCPU = computed(() => maximum('cpuMax'))
const maxMemory = computed(() => maximum('memoryUsedMax'))

function line(key) {
  const values = points.value
  if (!values.length) return ''
  const first = Date.parse(values[0].at)
  const last = Date.parse(values[values.length - 1].at)
  const span = Math.max((data.value?.intervalSeconds || 60) * 1000, last - first)
  let path = ''
  let previous = null
  for (const point of values) {
    const at = Date.parse(point.at)
    if (!numeric(point[key]) || point[key] < 0 || point[key] > 100 || !Number.isFinite(at)) { previous = null; continue }
    const command = previous === null || at - previous > (data.value?.intervalSeconds || 60) * 1500 ? 'M' : 'L'
    path += `${command}${((at - first) / span * 720).toFixed(1)},${(120 - point[key] * 1.2).toFixed(1)} `
    previous = at
  }
  return path.trim()
}

watch(() => [props.visible, props.environmentId, days.value], async () => {
  const current = ++revision
  controller?.abort()
  data.value = null
  problem.value = ''
  loading.value = false
  if (!props.visible) return
  const environment = props.environmentId
  controller = new AbortController()
  loading.value = true
  const until = new Date()
  const from = new Date(until.getTime() - days.value * 86400000 + 60000)
  try {
    const result = await getPerformanceHistory({ from: from.toISOString(), until: until.toISOString(), environmentId: environment }, {
      signal: controller.signal,
    })
    if (current === revision && props.visible && props.environmentId === environment) data.value = result
  } catch (error) {
    if (current === revision && !controller.signal.aborted) problem.value = '性能历史暂时无法读取，请稍后重试。'
  } finally {
    if (current === revision) loading.value = false
  }
}, { immediate: true })

onBeforeUnmount(() => { revision += 1; controller?.abort() })
</script>

<style scoped>
.performance-history { display: grid; gap: 20px; }
.history-controls, .history-controls label, .history-chart-heading, .history-legend { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.history-controls, .history-chart-heading { justify-content: space-between; }
.history-controls { padding: 12px 16px; border: 1px solid var(--border-subtle); border-radius: var(--panel-radius); background: var(--bg-elevated); box-shadow: var(--surface-shadow); }
.history-controls label { color: var(--text-secondary); font-size: var(--text-body-size); }
.history-controls select { min-height: var(--control-height); padding: 6px 10px; background: var(--bg-primary); color: var(--text-primary); border: 1px solid var(--border-default); border-radius: var(--control-radius); font: inherit; cursor: pointer; }
.history-controls select:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
.history-coverage { display: inline-flex; gap: 6px; color: var(--text-secondary); font-size: var(--text-meta-size); }
.history-coverage strong { color: var(--text-primary); font-variant-numeric: tabular-nums; }
.history-summary { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.history-summary div { display: grid; gap: 12px; padding: 16px; border: 1px solid var(--border-subtle); border-radius: var(--panel-radius); background: var(--bg-elevated); box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow); }
.history-summary span, .history-note, .history-legend { font-size: var(--text-meta-size); color: var(--text-secondary); }
.history-summary strong { font-size: var(--text-metric-size); color: var(--text-primary); font-weight: 600; font-variant-numeric: tabular-nums; }
.history-summary > div:first-child strong { color: var(--status-primary-fg); }
.history-summary > div:not(:first-child) strong { color: var(--status-warning-fg); }
.history-chart { padding: 16px; border: 1px solid var(--border-subtle); border-radius: var(--panel-radius); background: var(--bg-elevated); box-shadow: var(--surface-shadow); }
.history-chart-heading { margin-bottom: 24px; }
.history-chart-heading h4 { margin: 0; font-size: var(--text-body-size); color: var(--text-primary); font-weight: 600; }
.history-legend span { display: inline-flex; align-items: center; gap: 6px; }
.history-chart { --history-average: var(--status-primary-fg); --history-peak: var(--status-warning-fg); }
.history-legend span::before { content: ''; width: 18px; border-top: 2px solid var(--history-average); }
.history-legend .legend-peak::before { border-top: 2px dashed var(--history-peak); }
.history-plot { display: grid; grid-template-columns: 36px minmax(0, 1fr); gap: 12px; padding: 8px 0; }
.history-axis { display: flex; flex-direction: column; justify-content: space-between; margin-block: -8px; color: var(--text-tertiary); font-size: var(--text-meta-size); font-variant-numeric: tabular-nums; }
.history-chart svg { width: 100%; height: 180px; overflow: visible; }
.history-chart path { fill: none; stroke-width: 2; vector-effect: non-scaling-stroke; }
.history-chart .history-grid { stroke: var(--border-subtle); stroke-width: 1; }
.history-average { stroke: var(--history-average); }
.history-peak { stroke: var(--history-peak); stroke-dasharray: 4 4; }
.history-note { margin: 0; line-height: 1.6; }
.history-state { display: grid; place-items: center; min-height: 180px; margin: 0; padding: 24px; border: 1px solid var(--border-subtle); border-radius: var(--panel-radius); background: var(--bg-elevated); color: var(--text-secondary); text-align: center; }
.history-state.is-error { color: var(--status-danger-fg); border-color: var(--color-danger-300); }
@media (max-width: 520px) { .history-summary { grid-template-columns: 1fr; } .history-controls { padding: 12px; } .history-summary div { gap: 8px; padding: 12px; } }
</style>
