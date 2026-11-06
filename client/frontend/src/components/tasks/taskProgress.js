// Public / Community shared: presentation of existing local task state only.
const ACTIONS = {
  deploy: '部署', compose_up: '部署', compose_create: '部署',
  update: '更新', compose_update: '更新', container_update: '容器更新',
  'safe-update': '安全更新', safe_update: '安全更新',
  'git-import': 'Git 导入', compose_git_import: 'Git 导入', compose_git_sync: 'Git 同步',
  'project-migration': '迁移', project_migration: '迁移',
  'container-migration': '容器迁移', container_migration: '容器迁移',
  start: '启动', compose_start: '启动', stop: '停止', compose_stop: '停止',
  'force-stop': '强制停止', restart: '重启', compose_restart: '重启',
  down: '下线', compose_down: '下线', remove: '删除', compose_destroy: '删除', compose_build: '构建'
}

export function taskActionLabel(action) { return ACTIONS[action] || '任务' }

export function taskStatusKind(status) {
  const value = String(status || '').toLowerCase()
  if (['success', 'completed'].includes(value)) return 'success'
  if (['failed', 'error'].includes(value)) return 'error'
  if (['cancelled', 'canceled'].includes(value)) return 'cancelled'
  if (value === 'pending' || value === 'queued') return 'pending'
  return 'running'
}

export function taskIsTerminal(status) {
  return ['success', 'error', 'cancelled'].includes(taskStatusKind(status))
}

export function taskStatusLabel(status) {
  return { success: '已完成', error: '未完成', cancelled: '已取消', pending: '等待执行', running: '进行中' }[taskStatusKind(status)]
}

export function taskFailureLabel(error) {
  const text = String(error || '').slice(0, 4096)
  if (/端口.*(?:占用|冲突)|port.*(?:already allocated|already in use|conflict)/i.test(text)) return '目标端口已占用，请调整端口后重试'
  if (/同名项目|project.*already exists/i.test(text)) return '目标设备已有同名项目，请检查目标配置'
  if (/空间不足|no space left|insufficient.*(?:disk|space)/i.test(text)) return '存储空间不足，请清理空间后重试'
  if (/权限不足|permission denied|unauthorized|authentication required/i.test(text)) return '设备访问权限不足，请检查连接授权'
  if (/拉取镜像失败|pull.*(?:failed|denied)|manifest unknown/i.test(text)) return '镜像获取失败，请检查镜像地址和仓库连接'
  if (/连接中断|connection refused|connection reset|dial tcp|network is unreachable/i.test(text)) return '设备连接中断，请检查连接后重试'
  return '操作未完成，请在对应页面查看详情'
}

// Logs may contain paths, arguments and provider output. Only classify known
// stages here; their original text never appears in the global task surface.
export function taskPhaseLabel(task) {
  const kind = taskStatusKind(task.status)
  if (kind === 'success') return '任务已完成'
  if (kind === 'error') return task.failureReason || taskFailureLabel()
  if (kind === 'cancelled') return '任务已取消'
  if (task.connectionUnavailable) return '暂时无法获取进度，正在重连'
  if (kind === 'pending') return '等待执行'
  const line = String(task.latestLog || '').slice(0, 2048)
  if (/\b(pulling|downloading|download complete)\b|拉取镜像|下载镜像/i.test(line)) return '正在拉取镜像'
  if (/\b(building|build started)\b|构建镜像/i.test(line)) return '正在构建镜像'
  if (/\b(verifying|healthcheck)\b|核验|健康检查/i.test(line)) return '正在核验运行状态'
  if (/\b(starting|started|creating|created)\b|启动容器|创建容器/i.test(line)) return '正在创建或启动容器'
  if (/\bpreflight\b|目标检查|预检/i.test(line)) return '正在检查目标'
  return `正在${taskActionLabel(task.action) === '任务' ? '执行任务' : taskActionLabel(task.action)}`
}
