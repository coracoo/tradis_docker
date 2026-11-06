<template>
  <section class="container-jump-game" aria-label="容器跑跑小游戏" :data-game-state="hud.status">
    <div class="runner-heading">
      <div class="runner-title"><DynamicIcon name="container" :size="17" /><h2>容器跑跑</h2><span class="runner-subtitle">鲸娘的无限跑道</span>
        <ActionButton ref="characterButton" class="runner-character-button" size="sm" :disabled="!canChooseCharacter" :aria-expanded="characterMenuOpen" aria-haspopup="menu" :aria-label="'切换角色，当前' + characterName" title="每局开始前选择角色" @click="characterMenuOpen = !characterMenuOpen"><DynamicIcon name="user" :size="14" /><span>切换角色</span></ActionButton>
      </div>
      <div class="runner-score" aria-label="游戏分数"><span>得分 <b>{{ hud.score }}</b></span><span>本地最高 <b>{{ bestScore }}</b></span></div>
    </div>
    <AnchoredMenu v-model:open="characterMenuOpen" :anchor="characterButton?.$el" align="start" :min-width="190">
      <button v-for="character in RUNNER_CHARACTERS" :key="character.id" type="button" role="menuitem" class="runner-character-option" :disabled="character.id === 'claude' && !claudeUnlocked" :aria-label="character.name" @click="chooseCharacter(character.id)"><DynamicIcon :name="character.id === selectedCharacter ? 'check' : character.id === 'claude' && !claudeUnlocked ? 'lock' : 'user'" :size="15" /><span>{{ character.name }}<small v-if="character.id === 'claude' && !claudeUnlocked">获得圣杯后解锁</small></span></button>
    </AnchoredMenu>
    <div class="runner-content" :class="{ 'has-ranking': runnerServices.ranked }">
      <div class="runner-stage">
        <div class="runner-scene">
          <canvas ref="canvas" tabindex="0" role="application"
            aria-label="容器跑跑。开始后空格、上箭头或点按跳跃，Escape 暂停。越过箱子与缺口，踩下小怪可得分。"
            @keydown="handleKeydown" @pointerdown="handlePointer">开始后使用空格、上箭头或点按跳跃。</canvas>
          <div v-if="hud.status !== 'running'" class="runner-overlay">
            <strong aria-live="polite">{{ overlayTitle }}</strong>
            <span>{{ overlayHint }}</span>
            <p v-if="!assetError" class="runner-tip" data-testid="runner-tip">{{ currentTip }}</p>
          </div>
        </div>
        <div class="runner-footer">
          <div class="runner-help"><p>空格 / ↑ / 点按跳跃 · Esc 暂停</p><span v-if="runnerServices.ranked && rankingHint" class="runner-ranked-status" role="status">{{ rankingHint }}</span></div>
          <div class="runner-actions">
            <ActionButton v-if="hud.status === 'running'" size="sm" @click="pause('已暂停')"><DynamicIcon name="pause" :size="14" />暂停</ActionButton>
            <ActionButton v-else size="sm" type="primary" :loading="starting" :disabled="!spriteReady || assetError" @click="activate"><DynamicIcon name="play" :size="14" />{{ hud.status === 'paused' ? '继续' : hud.status === 'over' ? '再来一局' : '开始' }}</ActionButton>
            <ActionButton v-if="hud.status === 'running' || hud.status === 'paused'" size="sm" :disabled="starting" aria-label="重新开始游戏" @click="restart"><DynamicIcon name="restart" :size="14" />重开</ActionButton>
          </div>
        </div>
      </div>
      <aside v-if="runnerServices.ranked" class="runner-board" aria-label="匿名积分榜">
        <div class="runner-board-heading"><strong>匿名前十</strong><button type="button" :disabled="boardLoading" aria-label="刷新排行榜" @click="loadLeaderboard"><DynamicIcon name="refresh" :size="14" /></button></div>
        <ol v-if="leaderboard.length">
          <li v-for="entry in leaderboard" :key="entry.alias"><span class="runner-place">{{ entry.rank }}</span><span class="runner-alias">{{ entry.alias }}</span><b>{{ entry.score }}</b></li>
        </ol>
        <p v-else class="runner-board-empty">{{ boardLoading ? '正在读取排行榜' : boardError ? '排行榜暂不可用' : '还没有成绩，来创造纪录吧' }}</p>
      </aside>
    </div>
    <span class="runner-sr-status" role="status" aria-live="polite">{{ rewardAnnouncement }}</span>
  </section>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import ActionButton from '@/components/ui/ActionButton.vue'
import AnchoredMenu from '@/components/ui/AnchoredMenu.vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import { isComposingEvent } from '@/utils/keyboard.js'
import { runnerServices } from '@edition/runner-services'
import { RUNNER_TIPS } from './containerRunnerTips.js'
import { RUNNER_CHARACTERS, createRunnerSpriteSheet, drawRunnerSprite } from './containerRunnerArt.js'
import { RUNNER_PHYSICS, RUNNER_VERSION, advanceRunnerGame, createRunnerGame, pauseRunnerGame, queueRunnerJump, resumeRunnerGame, runnerGroundHeight, runnerObstacleX, runnerSpriteFrame, startRunnerGame } from './containerJumpEngine.js'

const BEST_SCORE_KEY = 'tradis_container_runner_best_v3'
const CHARACTER_KEY = 'tradis_container_runner_characters_v1'
const HEIGHT = 220, GROUND = 176, U = RUNNER_PHYSICS.unit
const canvas = ref(null), spriteReady = ref(false), assetError = ref(false), bestScore = ref(0)
const starting = ref(false), pauseReason = ref('已暂停'), hud = ref({ status: 'ready', score: 0 })
const leaderboard = ref([]), boardLoading = ref(false), boardError = ref(false)
const rankingState = ref('ready'), recordedScore = ref(0), tips = ref([...RUNNER_TIPS]), tipIndex = ref(0)
const selectedCharacter = ref('docker'), claudeUnlocked = ref(false), characterMenuOpen = ref(false), characterButton = ref(null), rewardAnnouncement = ref('')
const lifetime = new AbortController()
let game = createRunnerGame(1), run = null, sprite = null, context = null
let frameId = null, previousTime = null, hudTime = 0, sceneWidth = 700, visible = true, windowFocused = true, disposed = false
let resizeObserver = null, intersectionObserver = null, tipTimer = null, generation = 0
let lastRewardID = 0

const currentTip = computed(() => tips.value[tipIndex.value % tips.value.length] || RUNNER_TIPS[0])
const characterName = computed(() => RUNNER_CHARACTERS.find(character => character.id === selectedCharacter.value)?.name || '鲸娘')
const canChooseCharacter = computed(() => !starting.value && ['ready', 'over'].includes(hud.value.status))
const overlayTitle = computed(() => assetError.value ? '当前浏览器无法绘制游戏' : starting.value ? '正在准备跑道' : hud.value.status === 'paused' ? pauseReason.value : hud.value.status === 'over' ? '休息一下，再来一局' : characterName.value + '准备出发')
const overlayHint = computed(() => hud.value.status === 'over' ? '本局 ' + hud.value.score + ' 分 · 下一次又是新跑道' : hud.value.status === 'paused' ? '点击继续，从原地出发' : '踩怪 / 顶箱 +2 · 圣杯 +50，解锁 Claude 娘')
const rankingHint = computed(() => ({ ready: '', ranked: '参与匿名排行', pending: '正在收录成绩', recorded: '已收录 ' + recordedScore.value + ' 分', local: '本地练习', failed: '成绩未收录，本地最高已保留' })[rankingState.value])

function newSeed() {
  const values = new Uint32Array(1)
  if (globalThis.crypto?.getRandomValues) globalThis.crypto.getRandomValues(values)
  else values[0] = Date.now() >>> 0
  return values[0]
}
function updateHud() { hud.value = { status: game.status, score: game.score } }
function saveCharacters() {
  try { localStorage.setItem(CHARACTER_KEY, JSON.stringify({ claudeUnlocked: claudeUnlocked.value, selected: selectedCharacter.value })) } catch { /* Cosmetic progress is optional. */ }
}
function chooseCharacter(character) {
  if (!canChooseCharacter.value || !RUNNER_CHARACTERS.some(item => item.id === character) || character === 'claude' && !claudeUnlocked.value) return
  selectedCharacter.value = character
  sprite = createRunnerSpriteSheet(character)
  characterMenuOpen.value = false; saveCharacters(); draw()
  characterButton.value?.$el?.focus({ preventScroll: true })
}
function captureRewards() {
  const latest = game.events.at(-1)
  if (game.transformed && (!claudeUnlocked.value || selectedCharacter.value !== 'claude')) {
    claudeUnlocked.value = true; selectedCharacter.value = 'claude'; sprite = createRunnerSpriteSheet('claude'); saveCharacters()
  }
  if (latest && latest.id !== lastRewardID) {
    lastRewardID = latest.id
    rewardAnnouncement.value = latest.kind === 'grail' ? '获得圣杯，+50 分，Claude 娘已解锁' : latest.kind === 'stomp' ? '踩下小怪，+2 分' : '撞破箱子，+2 分'
  }
}
function saveBestScore() {
  if (game.score <= bestScore.value) return
  bestScore.value = game.score
  try { localStorage.setItem(BEST_SCORE_KEY, String(game.score)) } catch { /* Optional local cache. */ }
}
function stopFrame() {
  if (frameId !== null) cancelAnimationFrame(frameId)
  frameId = null; previousTime = null
}
function pause(reason = '已暂停') {
  if (!pauseRunnerGame(game)) return
  pauseReason.value = reason; stopFrame(); saveBestScore(); updateHud(); draw()
}
function startFrame() {
  if (frameId === null && !disposed && game.status === 'running') frameId = requestAnimationFrame(tick)
}
function tick(timestamp) {
  frameId = null
  if (disposed || game.status !== 'running') return
  if (document.hidden || !visible || !windowFocused) { pause('已自动暂停'); return }
  if (previousTime !== null) advanceRunnerGame(game, (timestamp - previousTime) / 1000, () => {
    if (run?.challenge && game.ticks >= run.challenge.maxTicks) void submitRun(run, game)
  })
  captureRewards(); previousTime = timestamp; draw()
  if (timestamp - hudTime >= 120 || game.status !== hud.value.status) { updateHud(); hudTime = timestamp }
  if (game.status === 'over') { saveBestScore(); stopFrame(); void submitRun(run, game) } else startFrame()
}
async function loadLeaderboard() {
  if (!runnerServices.ranked || boardLoading.value || disposed) return
  boardLoading.value = true
  try {
    const value = await runnerServices.leaderboard({ signal: lifetime.signal })
    if (disposed) return
    leaderboard.value = (Array.isArray(value?.items) ? value.items : []).filter(item => typeof item?.alias === 'string' && item.alias.length <= 64 && Number.isSafeInteger(item.score) && item.score >= 0 && Number.isInteger(item.rank) && item.rank >= 1 && item.rank <= 10).slice(0, 10)
    boardError.value = false
  } catch { if (!disposed) boardError.value = true }
  finally { if (!disposed) boardLoading.value = false }
}
async function submitRun(current, snapshot) {
  if (!current?.challenge || current.submitted || snapshot.ticks <= 0 || disposed) return
  current.submitted = true
  const payload = { id: current.challenge.id, token: current.challenge.token, ticks: snapshot.ticks, jumps: current.jumps.filter(tick => tick < snapshot.ticks) }
  if (run === current) rankingState.value = 'pending'
  try {
    const value = await runnerServices.finish(payload, { signal: lifetime.signal })
    if (disposed) return
    if (run === current) {
      recordedScore.value = Number.isSafeInteger(value?.score) ? value.score : 0
      rankingState.value = 'recorded'
    }
    void loadLeaderboard()
  } catch { if (!disposed && run === current) rankingState.value = 'failed' }
}
async function activate() {
  if (disposed || starting.value || !spriteReady.value || assetError.value || document.hidden || !visible || !windowFocused) return
  if (game.status === 'paused') { resumeRunnerGame(game); updateHud(); canvas.value?.focus({ preventScroll: true }); startFrame(); return }
  if (game.status === 'running') return
  const currentGeneration = ++generation
  characterMenuOpen.value = false; rewardAnnouncement.value = ''; lastRewardID = 0
  starting.value = true
  const current = { challenge: null, jumps: [], submitted: false }
  let seed = newSeed()
  if (runnerServices.ranked) {
    try {
      const challenge = await runnerServices.challenge({ signal: lifetime.signal })
      if (challenge?.physicsVersion === RUNNER_VERSION && typeof challenge.id === 'string' && typeof challenge.token === 'string' && Number.isInteger(challenge.seed) && challenge.seed >= 0 && challenge.seed <= 0xFFFFFFFF && Number.isInteger(challenge.maxTicks) && challenge.maxTicks > 0 && challenge.maxTicks <= 216000) {
        current.challenge = challenge; seed = challenge.seed
      }
    } catch { /* Offline play is always available. */ }
  }
  if (disposed || currentGeneration !== generation) return
  run = current; game = createRunnerGame(seed); startRunnerGame(game)
  rankingState.value = current.challenge ? 'ranked' : 'local'
  starting.value = false; tipIndex.value++; updateHud()
  if (document.hidden || !visible || !windowFocused) { pause('已自动暂停'); return }
  canvas.value?.focus({ preventScroll: true }); startFrame()
}
function restart() {
  if (starting.value) return
  saveBestScore(); void submitRun(run, game); stopFrame()
  game = createRunnerGame(newSeed()); updateHud(); draw(); void activate()
}
function jump() {
  if (!queueRunnerJump(game) || !run?.challenge || run.submitted) return
  if (run.jumps.at(-1) === game.ticks) return
  if (run.jumps.length >= 8192) { run.challenge = null; rankingState.value = 'local'; return }
  run.jumps.push(game.ticks)
}
function handleKeydown(event) {
  if (event.target !== canvas.value || document.activeElement !== canvas.value || isComposingEvent(event) || event.altKey || event.ctrlKey || event.metaKey) return
  if (event.code === 'Escape' && game.status === 'running') { event.preventDefault(); pause() }
  else if ((event.code === 'Space' || event.code === 'ArrowUp') && game.status === 'running') { event.preventDefault(); if (!event.repeat) jump() }
}
function handlePointer(event) {
  if (event.button !== undefined && event.button !== 0) return
  canvas.value?.focus({ preventScroll: true })
  if (game.status === 'running') jump()
}

function drawBox(segment, camera) {
  if (segment.dead) return
  const x = Math.round(segment.x / U - camera), width = segment.width / U, height = segment.height / U, bottom = (segment.bottom || 0) / U
  if (x > sceneWidth || x + width < 0) return
  context.fillStyle = '#fff'; context.fillRect(x, GROUND - bottom - height, width, height)
  context.strokeStyle = '#111'; context.lineWidth = 2; context.strokeRect(x + 1, GROUND - bottom - height + 1, width - 2, height - 2)
  context.fillStyle = '#111'
  if (segment.type === 'headbox') {
    const y = GROUND - bottom - height + 6
    context.fillRect(x + 11, y, 10, 3); context.fillRect(x + 19, y + 3, 3, 4); context.fillRect(x + 14, y + 6, 7, 3); context.fillRect(x + 14, y + 11, 3, 3)
  } else for (let i = 6; i < width - 3; i += 8) context.fillRect(x + i, GROUND - height + 5, 2, height - 10)
}

function drawRewards(camera) {
  for (const event of game.events) {
    const age = game.ticks - event.tick, x = Math.round(event.x / U - camera), y = GROUND - event.y / U
    context.save()
    context.globalAlpha = Math.min(1, (90 - age) / 30)
    context.font = 'bold 16px monospace'; context.textAlign = 'center'
    context.fillStyle = '#111'; context.fillText('+' + event.points, x, Math.max(20, y - 14 - age * .45))
    for (let i = 0; i < 6 && age < 28; i++) {
      const direction = i < 3 ? -1 : 1, distance = 5 + age * (1 + i % 3 * .3)
      context.fillRect(x + direction * distance, y + (i % 3 - 1) * distance + age * .5, 3, 3)
    }
    if (event.kind === 'grail') {
      const dropY = y + Math.min(40, age * 1.8)
      context.fillStyle = '#aa741e'; context.fillRect(x - 9, dropY, 18, 4); context.fillRect(x - 7, dropY + 4, 14, 7)
      context.fillRect(x - 3, dropY + 10, 6, 7); context.fillRect(x - 7, dropY + 17, 14, 3)
      context.fillStyle = '#ffdf80'; context.fillRect(x - 5, dropY + 2, 4, 7)
      context.fillStyle = '#111'; context.font = 'bold 12px sans-serif'
      if (age < 60) context.fillText('Claude 娘！', Math.max(65, x), Math.min(160, dropY + 38))
    }
    context.restore()
  }
}
function drawMonster(segment, camera) {
  if (segment.dead) return
  const x = Math.round(runnerObstacleX(segment, game.ticks) / U - camera), y = GROUND - 24
  if (x > sceneWidth || x + 28 < 0) return
  context.fillStyle = '#111'
  context.fillRect(x + 9, y, 10, 3); context.fillRect(x + 5, y + 3, 18, 4); context.fillRect(x + 2, y + 7, 24, 12)
  context.fillRect(x, y + 20, 10, 4); context.fillRect(x + 18, y + 20, 10, 4)
  context.fillStyle = '#fff'; context.fillRect(x + 6, y + 8, 6, 8); context.fillRect(x + 16, y + 8, 6, 8)
  context.fillStyle = '#111'; context.fillRect(x + 9, y + 9, 2, 5); context.fillRect(x + 17, y + 9, 2, 5)
  context.fillStyle = '#fff'; context.fillRect(x + 12, y + 18, 4, 2)
}
function draw() {
  if (!context || !canvas.value) return
  context.setTransform(canvas.value.width / sceneWidth, 0, 0, canvas.value.height / HEIGHT, 0, 0)
  context.imageSmoothingEnabled = false
  context.fillStyle = '#fff'; context.fillRect(0, 0, sceneWidth, HEIGHT)
  const camera = Math.max(0, game.player.x / U - 76)
  context.fillStyle = '#111'
  for (let i = 0; i < 8; i++) {
    const x = Math.round(((i * 181 + 112 - camera * 0.2) % (sceneWidth + 181) + sceneWidth + 181) % (sceneWidth + 181))
    const y = 24 + i % 3 * 18
    context.fillRect(x + 4, y, 22, 2); context.fillRect(x, y + 4, 30, 2)
  }
  const offset = Math.floor(camera) % 8
  for (let x = -offset - 8; x < sceneWidth; x += 8) {
    const height = runnerGroundHeight(game, (camera + x + 4) * U)
    if (height === null) continue
    const top = GROUND - Math.round(height / U)
    context.fillRect(x, top, 8, 2)
    for (let y = top + 12; y < HEIGHT; y += 12) {
      context.fillRect(x, y, 8, 1)
      if ((Math.floor((camera + x) / 8) + Math.floor(y / 12)) % 3 === 0) context.fillRect(x, y - 10, 1, 10)
    }
  }
  for (const segment of game.segments) {
    if (segment.type === 'box' || segment.type === 'headbox') drawBox(segment, camera)
    else if (segment.type === 'monster') drawMonster(segment, camera)
  }
  drawRunnerSprite(context, sprite, { x: (game.player.x + RUNNER_PHYSICS.playerWidth / 2) / U - camera, feetY: GROUND - game.player.y / U, frame: runnerSpriteFrame(game), height: 64 })
  drawRewards(camera)
}
function resize() {
  if (!canvas.value) return
  const width = Math.max(1, canvas.value.getBoundingClientRect().width || 700)
  const ratio = Math.min(window.devicePixelRatio || 1, 2)
  sceneWidth = Math.max(width, 320)
  canvas.value.width = Math.round(width * ratio); canvas.value.height = Math.round(HEIGHT * ratio); draw()
}
function handleVisibility() { if (document.hidden) pause('页面已切换，自动暂停') }
function handleWindowBlur() { windowFocused = false; pause('窗口已切换，自动暂停') }
function handleWindowFocus() { windowFocused = true }

onMounted(() => {
  try { const value = Number(localStorage.getItem(BEST_SCORE_KEY)); if (Number.isSafeInteger(value) && value > 0) bestScore.value = value } catch { /* Optional cache. */ }
  try {
    const saved = JSON.parse(localStorage.getItem(CHARACTER_KEY) || 'null')
    claudeUnlocked.value = saved?.claudeUnlocked === true
    selectedCharacter.value = claudeUnlocked.value && saved?.selected === 'claude' ? 'claude' : 'docker'
  } catch { /* Optional cosmetic cache. */ }
  context = canvas.value?.getContext('2d') || null
  sprite = createRunnerSpriteSheet(selectedCharacter.value)
  spriteReady.value = Boolean(context && sprite); assetError.value = !spriteReady.value
  tipIndex.value = newSeed() % tips.value.length
  resize()
  if (typeof ResizeObserver !== 'undefined') { resizeObserver = new ResizeObserver(resize); resizeObserver.observe(canvas.value) }
  else window.addEventListener('resize', resize)
  if (typeof IntersectionObserver !== 'undefined') {
    intersectionObserver = new IntersectionObserver(entries => {
      visible = entries.some(entry => entry.isIntersecting && entry.intersectionRatio >= 0.25)
      if (!visible) pause('离开跑道，已自动暂停')
    }, { threshold: [0, 0.25] })
    intersectionObserver.observe(canvas.value)
  }
  document.addEventListener('visibilitychange', handleVisibility); window.addEventListener('blur', handleWindowBlur); window.addEventListener('focus', handleWindowFocus)
  tipTimer = setInterval(() => { if (!document.hidden && visible && game.status !== 'running') tipIndex.value++ }, 4500)
  if (runnerServices.ranked) {
    void loadLeaderboard()
    void runnerServices.tips({ signal: lifetime.signal }).then(value => {
      if (disposed) return
      const extra = (Array.isArray(value?.tips) ? value.tips : []).filter(tip => typeof tip === 'string' && tip.trim().length > 0 && tip.length <= 120).slice(0, 100)
      tips.value = [...new Set([...extra, ...RUNNER_TIPS])]
    }).catch(() => {})
  }
})
onUnmounted(() => {
  disposed = true; generation++; lifetime.abort(); saveBestScore(); stopFrame()
  resizeObserver?.disconnect(); intersectionObserver?.disconnect(); clearInterval(tipTimer)
  document.removeEventListener('visibilitychange', handleVisibility); window.removeEventListener('blur', handleWindowBlur); window.removeEventListener('focus', handleWindowFocus); window.removeEventListener('resize', resize)
  sprite = null; context = null; run = null
})
</script>

<style scoped>
.container-jump-game { position: relative; flex: 0 0 auto; min-width: 0; overflow: hidden; color: var(--text-primary); background: var(--bg-secondary); border: 1px solid var(--border-subtle); border-radius: var(--panel-radius); box-shadow: var(--shadow-sm); }
.runner-heading, .runner-footer { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 12px 16px; }
.runner-title, .runner-score, .runner-actions { display: flex; align-items: center; gap: 10px; }
.runner-title { min-width: 0; }.runner-title h2 { margin: 0; white-space: nowrap; font-size: var(--text-body-size); font-weight: 650; }
.runner-title { flex-wrap: wrap; }.runner-character-button :deep(.btn-text) { display: inline-flex; gap: 5px; align-items: center; }.runner-character-option:disabled { opacity: .5; cursor: default; }.runner-character-option small { display: block; margin-top: 3px; color: var(--text-tertiary); font-size: var(--text-meta-size); }
.runner-sr-status { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
.runner-subtitle, .runner-score, .runner-help, .runner-board { font-size: var(--text-meta-size); }
.runner-subtitle, .runner-help, .runner-score { color: var(--text-secondary); }.runner-score { font-variant-numeric: tabular-nums; white-space: nowrap; }.runner-score b { color: var(--text-primary); font-weight: 600; }
.runner-content.has-ranking { display: grid; grid-template-columns: minmax(0, 1fr) 210px; }.runner-stage { min-width: 0; }
.runner-scene { position: relative; background: #fff; color: #111; border-block: 1px solid var(--border-subtle); }
.runner-scene canvas { display: block; width: 100%; height: 220px; touch-action: pan-y; outline: none; }
.runner-scene canvas:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: -3px; }
.runner-overlay { position: absolute; inset: 14px 12px auto; display: grid; justify-items: center; gap: 5px; pointer-events: none; text-align: center; }
.runner-overlay strong { padding: 2px 8px; background: #fff; font-size: 15px; font-weight: 600; }
.runner-overlay > span { padding: 2px 8px; background: #fff; font-size: 12px; }
.runner-tip { margin: 3px 0 0; padding: 5px 10px; max-width: 460px; border-radius: var(--control-radius); background: #f1f3f5; color: #454b51; font-size: 12px; line-height: 1.6; }
.runner-footer { min-height: 62px; padding-block: 9px; }.runner-help p { margin: 0; line-height: 1.5; }.runner-ranked-status { display: block; margin-top: 3px; }
.runner-actions { gap: 6px; flex-shrink: 0; }.runner-actions :deep(.btn-text) { display: inline-flex; align-items: center; gap: 5px; }
.runner-board { border-left: 1px solid var(--border-subtle); border-top: 1px solid var(--border-subtle); padding: 10px 12px; min-width: 0; }
.runner-board-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 6px; }
.runner-board-heading button { display: inline-flex; align-items: center; justify-content: center; width: var(--control-height-sm); height: var(--control-height-sm); border-radius: var(--control-radius); border: 0; background: var(--bg-elevated); color: var(--text-secondary); cursor: pointer; }
.runner-board-heading button:hover { background: var(--bg-hover); }.runner-board-heading button:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }.runner-board-heading button:disabled { opacity: .5; cursor: wait; }
.runner-board ol { list-style: none; margin: 0; padding: 0; display: grid; gap: 3px; }
.runner-board li { display: flex; align-items: center; gap: 7px; min-height: 21px; }.runner-place { color: var(--text-tertiary); width: 16px; flex-shrink: 0; font-variant-numeric: tabular-nums; }
.runner-alias { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; flex: 1; }.runner-board li b { font-variant-numeric: tabular-nums; font-weight: 600; }.runner-board-empty { color: var(--text-secondary); line-height: 1.7; padding-block: 20px; }
@container overview (max-width: 760px) { .runner-content.has-ranking { grid-template-columns: minmax(0, 1fr); }.runner-board { border-left: 0; }.runner-board ol { grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 20px; }.runner-subtitle { display: none; } }
@media (max-width: 600px) { .runner-content.has-ranking { grid-template-columns: minmax(0, 1fr); }.runner-board { border-left: 0; }.runner-board ol { grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 20px; }.runner-subtitle { display: none; }.runner-heading,.runner-footer { padding-inline: 10px; gap: 8px; }.runner-heading { flex-wrap: wrap; }.runner-title > :first-child { display: none; }.runner-help { max-width: 170px; }.runner-actions { gap: 4px; }.runner-score { gap: 6px; } }
</style>
