// Public deterministic local game. Integers are 1/256 px; no service dependencies.
// The private Server verifier uses the same versioned rules.
export const RUNNER_VERSION = 'runner-v3'
export const RUNNER_PHYSICS = Object.freeze({
  unit: 256, fps: 60, gravity: 72, jumpVelocity: 1728, bounceVelocity: 1152,
  playerWidth: 24 * 256, playerHeight: 56 * 256, startX: 76 * 256,
  courseOffset: 160 * 256, segmentWidth: 360 * 256, jumpBuffer: 8, step: 1 / 60,
  baseSpeed: 768, maxSpeed: 1408, warmupTicks: 1800, rampTicks: 16200,
  jumpFlightTicks: 49,
})
const U = RUNNER_PHYSICS.unit
const TYPES = ['box', 'pit', 'hill', 'monster', 'headbox']

function hash32(value) {
  let x = value >>> 0
  x ^= x << 13
  x ^= x >>> 17
  x ^= x << 5
  return x >>> 0
}

export function generateRunnerSegment(seed, index) {
  const n = Math.max(0, Math.floor(index))
  const random = hash32((seed >>> 0) ^ Math.imul(n + 1, 0x9E3779B1))
  const type = TYPES[(n + (seed >>> 0) % TYPES.length) % TYPES.length]
  const x = RUNNER_PHYSICS.courseOffset + (n * 360 + 180 + random % 17 - 8) * U
  const segment = { index: n, type, x, width: 28 * U, height: 24 * U, phase: (random >>> 24) % 120, dead: false }
  if (type === 'box') {
    segment.width = (24 + ((random >>> 8) & 3) * 12) * U
    segment.height = (20 + ((random >>> 12) & 3) * 8) * U
  } else if (type === 'pit') {
    // Every pit is passable at the slowest speed, with 32px timing margin.
    segment.width = Math.min((40 + ((random >>> 16) % 5) * 16) * U, RUNNER_PHYSICS.baseSpeed * RUNNER_PHYSICS.jumpFlightTicks - 32 * U)
    segment.height = 0
  } else if (type === 'hill') {
    segment.x -= 48 * U
    segment.width = 160 * U
    segment.height = (24 + ((random >>> 20) & 1) * 8) * U
  } else if (type === 'headbox') {
    // Optional bonus blocks occupy their own flat section, never a pit roof.
    segment.width = 32 * U
    segment.bottom = 112 * U
    segment.grail = hash32(random ^ 0xA341316C) % 100 === 0
  }
  return segment
}

function retainSegments(game) {
  const current = Math.max(0, Math.floor((game.player.x - RUNNER_PHYSICS.courseOffset) / RUNNER_PHYSICS.segmentWidth))
  const first = Math.max(0, current - 1)
  const prior = new Map(game.segments.map(segment => [segment.index, segment]))
  game.segments = []
  for (let i = first; i <= current + 4; i++) game.segments.push(prior.get(i) || generateRunnerSegment(game.seed, i))
}

export function createRunnerGame(seed = 1) {
  const game = {
    seed: seed >>> 0, status: 'ready', ticks: 0, fraction: 0,
    player: { x: RUNNER_PHYSICS.startX, y: 0, velocity: 0, grounded: true },
    segments: [], jumpBuffer: 0, landingTime: 0, score: 0, kills: 0,
    brokenBoxes: 0, grails: 0, transformed: false, events: [], eventSequence: 0,
  }
  retainSegments(game)
  return game
}

export function startRunnerGame(game) { if (game.status === 'ready') game.status = 'running' }
export function pauseRunnerGame(game) {
  if (game.status !== 'running') return false
  game.status = 'paused'; game.fraction = 0
  return true
}
export function resumeRunnerGame(game) { if (game.status === 'paused') game.status = 'running' }
export function queueRunnerJump(game) {
  if (game.status !== 'running') return false
  game.jumpBuffer = RUNNER_PHYSICS.jumpBuffer
  return true
}
export function runnerSpeed(game) {
  const elapsed = Math.max(0, Math.min(RUNNER_PHYSICS.rampTicks, game.ticks - RUNNER_PHYSICS.warmupTicks))
  return RUNNER_PHYSICS.baseSpeed + Math.floor(elapsed * (RUNNER_PHYSICS.maxSpeed - RUNNER_PHYSICS.baseSpeed) / RUNNER_PHYSICS.rampTicks)
}
export function runnerJumpDistance(game) { return runnerSpeed(game) * RUNNER_PHYSICS.jumpFlightTicks }
export function runnerObstacleX(segment, ticks) {
  if (segment.type !== 'monster') return segment.x
  const p = (ticks + segment.phase) % 120
  return segment.x + ((p <= 60 ? p : 120 - p) - 30) * 64
}

export function runnerGroundHeight(game, x) {
  for (const segment of game.segments) {
    if (x < segment.x || x >= segment.x + segment.width) continue
    if (segment.type === 'pit') return null
    if (segment.type === 'hill') {
      const offset = x - segment.x
      const ramp = 56 * U
      if (offset < ramp) return Math.floor(segment.height * offset / ramp)
      if (offset > segment.width - ramp) return Math.floor(segment.height * (segment.width - offset) / ramp)
      return segment.height
    }
  }
  return 0
}

function overlaps(player, x, width) { return player.x + RUNNER_PHYSICS.playerWidth > x && player.x < x + width }
function supportHeight(game) {
  const player = game.player
  let height = runnerGroundHeight(game, player.x + RUNNER_PHYSICS.playerWidth / 2)
  for (const segment of game.segments) {
    if (segment.type === 'box' && overlaps(player, segment.x, segment.width)) height = Math.max(height ?? 0, segment.height)
  }
  return height
}

function advanceStep(game) {
  const p = game.player
  if (game.jumpBuffer > 0 && p.grounded) {
    p.velocity = RUNNER_PHYSICS.jumpVelocity
    p.grounded = false
    game.jumpBuffer = 0
  }
  game.jumpBuffer = Math.max(0, game.jumpBuffer - 1)
  game.landingTime = Math.max(0, game.landingTime - 1)
  const previousY = p.y
  p.x += runnerSpeed(game)
  const height = supportHeight(game)
  if (p.grounded) {
    if (height !== null && Math.abs(height - p.y) <= 4 * U) p.y = height
    else p.grounded = false
  }
  if (!p.grounded) {
    p.y += p.velocity
    p.velocity -= RUNNER_PHYSICS.gravity
    if (height !== null && previousY >= height && p.y <= height && p.velocity <= 0) {
      p.y = height; p.velocity = 0; p.grounded = true; game.landingTime = 5
    }
  }
  for (const segment of game.segments) {
    if (segment.dead || segment.type !== 'headbox' || p.velocity <= 0) continue
    if (!overlaps(p, segment.x, segment.width)) continue
    if (previousY + RUNNER_PHYSICS.playerHeight > segment.bottom || p.y + RUNNER_PHYSICS.playerHeight < segment.bottom) continue
    segment.dead = true; game.brokenBoxes++
    p.y = segment.bottom - RUNNER_PHYSICS.playerHeight; p.velocity = 0
    if (segment.grail) { game.grails++; game.transformed = true }
    rewardEvent(game, segment, segment.grail ? 'grail' : 'box', segment.grail ? 50 : 2)
  }
  for (const segment of game.segments) {
    if (segment.dead || !['box', 'monster'].includes(segment.type)) continue
    if (!overlaps(p, runnerObstacleX(segment, game.ticks), segment.width)) continue
    if (p.y >= segment.height || p.y + RUNNER_PHYSICS.playerHeight <= 0) continue
    if (segment.type === 'monster' && previousY >= segment.height && p.velocity <= 0) {
      segment.dead = true; game.kills++
      p.y = segment.height; p.velocity = RUNNER_PHYSICS.bounceVelocity; p.grounded = false
      rewardEvent(game, segment, 'stomp', 2)
    } else {
      game.status = 'over'; game.jumpBuffer = 0
      break
    }
  }
  if (p.y < -80 * U) { game.status = 'over'; game.jumpBuffer = 0 }
  game.ticks++
  game.score = Math.floor((p.x - RUNNER_PHYSICS.startX) / (10 * U)) + (game.kills + game.brokenBoxes) * 2 + game.grails * 48
  game.events = game.events.filter(event => game.ticks - event.tick < 90).slice(-8)
  const wanted = Math.max(0, Math.floor((p.x - RUNNER_PHYSICS.courseOffset) / RUNNER_PHYSICS.segmentWidth))
  if (game.segments.at(-1)?.index !== wanted + 4) retainSegments(game)
}

function rewardEvent(game, segment, kind, points) {
  game.events.push({ id: ++game.eventSequence, tick: game.ticks, x: segment.x + segment.width / 2, y: (segment.bottom || 0) + segment.height, kind, points })
}

export function advanceRunnerTicks(game, ticks) {
  if (!Number.isSafeInteger(ticks) || ticks <= 0 || ticks > 1000000) return
  for (let i = 0; i < ticks && game.status === 'running'; i++) advanceStep(game)
}
export function advanceRunnerGame(game, seconds, onStep) {
  if (game.status !== 'running' || !Number.isFinite(seconds) || seconds <= 0) return
  game.fraction += Math.min(seconds, 0.1) * RUNNER_PHYSICS.fps
  const count = Math.floor(game.fraction + 1e-9)
  game.fraction = Math.max(0, game.fraction - count)
  for (let i = 0; i < count && game.status === 'running'; i++) {
    advanceStep(game)
    onStep?.(game)
  }
}
export function runnerSpriteFrame(game) {
  if (!game.player.grounded) return game.player.velocity > 1100 ? 4 : game.player.velocity > 0 ? 5 : 6
  if (game.landingTime > 0) return 7
  return game.status === 'running' ? Math.floor(game.ticks / 6) % 4 : 0
}
