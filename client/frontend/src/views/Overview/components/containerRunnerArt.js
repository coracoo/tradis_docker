// Public, original pixel artwork shared by Full and Community. These layered
// drawings are rendered locally; no reference photographs or image assets ship.
const FRAME_WIDTH = 64
const FRAME_HEIGHT = 64
const FRAME_COUNT = 8

export const RUNNER_CHARACTERS = Object.freeze([
  Object.freeze({ id: 'docker', name: '鲸娘' }),
  Object.freeze({ id: 'claude', name: 'Claude 娘' }),
])

const PALETTES = {
  docker: {
    o: '#24253e', h: '#354879', b: '#526da8', l: '#81adcf', a: '#b1dfeb',
    d: '#30324d', e: '#4a5272', w: '#fffaf2', s: '#c9d5e4', v: '#92a9c6',
    p: '#ffe5d4', t: '#eab9b0', r: '#ee9da9', i: '#448fc9', j: '#8dd8ee',
    g: '#d8bda0', f: '#f7e4c3',
  },
  claude: {
    o: '#392a33', h: '#9e4d37', b: '#d47644', l: '#f2a667', a: '#ffcf91',
    d: '#3a3039', e: '#625057', w: '#fff1d9', s: '#ddc2ac', v: '#b18c7d',
    p: '#ffe4d2', t: '#e9b6a6', r: '#ed9f9d', i: '#bd804a', j: '#f5c57d',
    g: '#ce9861', f: '#ffe1a2',
  },
}

// Dots are transparent. Horizontal runs keep these hand-drawn pixels crisp
// without paths, text rendering, image decoding, or per-animation allocations.
function stamp(ctx, palette, x, y, rows) {
  rows.forEach((row, rowIndex) => {
    for (let column = 0; column < row.length; column += 1) {
      const color = palette[row[column]]
      if (!color) continue
      let end = column + 1
      while (end < row.length && row[end] === row[column]) end += 1
      ctx.fillStyle = color
      ctx.fillRect(x + column, y + rowIndex, end - column, 1)
      column = end - 1
    }
  })
}

const HEAD = [
  '..........oooooooooo..........',
  '.......ooohhhhhhhhhhhooo.......',
  '.....oohhbbbbbbbbbbbbbhhoo.....',
  '....ohhbbbbbbllllbbbbbbbhho....',
  '...ohbbbbbllllllllllbbbbbbho...',
  '..ohbbbblllllbbbblllllbbbbbho..',
  '..ohbbbllllbbbbbbbbllllbbbbho..',
  '.ohbbblllbbbbbbbbbbbblllbbbho..',
  '.ohbblllbbbbbbbbbbbbbbllbbbho..',
  'ohbbbllbbbbbbbbbbbbbbbbllbbbho.',
  'ohbbbllbbbbbbbbbbbbbbbbllbbbho.',
  'ohbbblbbbbbbbbbbbbbbbbbblbbbho.',
  'ohbbbblbbbbbbbbbbbbbbbblbbbbho.',
  'ohbbbbbbbbbbbbbbbbbbbbbbbbbho.',
  'ohbbbbbbbbbbbbbbbbbbbbbbbbbho.',
  '.ohbbbbbbbbbbbbbbbbbbbbbbbbho.',
  '.ohbbbbbbbbbbbbbbbbbbbbbbbbho.',
  '.ohbbbbbbbbbbbbbbbbbbbbbbbbho.',
  '..ohbbbbbbbbbbbbbbbbbbbbbbho..',
  '..ohbbbbbbbbbbbbbbbbbbbbbbho..',
  '...ohbbbbbbbbbbbbbbbbbbbbho...',
  '....ohhbbbbbbbbbbbbbbbbhho....',
  '.....ohhbbbbbbbbbbbbbbhho.....',
  '......ohhhbbbbbbbbbbhhho......',
  '.......oohhhhhhhhhhhhoo.......',
  '.........oooooooooooo.........',
]

const FACE = [
  '.......tttttttt.......',
  '....tttppppppppttt....',
  '...tppppppppppppppt...',
  '..tppppppppppppppppt..',
  '.tppppppppppppppppppt.',
  '.tppppppppppppppppppt.',
  'tppppppppppppppppppppt',
  'tppppppppppppppppppppt',
  'tppppppppppppppppppppt',
  '.tppppppppppppppppppt.',
  '.tppppppppppppppppppt.',
  '..tppppppppppppppppppt..',
  '...tpppppppppppppppt...',
  '....ttpppppppppptt....',
  '......ttpppppptt......',
  '........tttttt........',
]

const EYES = [
  'ooooo......ooooo',
  '.owio......oiwo.',
  '.oiio......oiio.',
  '.ojio......oijo.',
  '..jj........jj..',
]

const WHALE_FRINGE = [
  '......hhbbbbbbbbhhhh......',
  '....hhbbbbllllbbbbbbhh....',
  '...hbbbbllllbbbbbbbbbhh...',
  '..hbbbblllbbbbbbbbbbbbhh..',
  '.hbbbbbllbbbbbbbbbbbbbbhh.',
  '.hbbbbllbbbbhbbbbbbbbbbhh.',
  'hbbbbblbbbbhhbbbbbbbbbbhho',
  'hbbbbbbbbbbhhbbbbbbbbbbhho',
  'hbbbbbbbbbhhhbbbbbbbbbbhho',
  'hbbbbbbbbhhhhbbbbbbbbbbhho',
  'hbbbbbbbhhhhhbbbbhbbbbbhho',
  'hbbbbbbhhhhhhbbbhhbbbbhho.',
  'hbbbbbhh.hhhbbbhhhbbbbhho.',
  'hbbbbhh...hhbbbh.hhbbbhho.',
  'hbbbhh.....hbbh...hhbbhho.',
  '.hbbh.......hh.....hbhho.',
  '.hbh................hho..',
  '..hh................ho...',
]

const CLAUDE_FRINGE = [
  '......hhbbbbbbbbhhhh......',
  '....hhbbbbbllllbbbbbhh....',
  '...hbbbbbbllllbbbbbbbhh...',
  '..hbbbbbbllllbbbbbbbbbhh..',
  '.hbbbbbblllbbbbbbbbbbbbhh.',
  '.hbbbbblllbbbhbbbbbbbbbho.',
  'hbbbbbbllbbbhhbbbbbbbbbho.',
  'hbbbbblbbbbbhhbbbbbbbbhho.',
  'hbbbbbbbbbbbhhhbbbbbbbhho.',
  'hbbbbbbbbbbbh.hhhbbbbbhho.',
  'hbbbbbbbbbbhh..hhhbbbbhho.',
  'hbbbbbbbbbbhh...hhhbbbhho.',
  'hbbbbbbbbbhhh....hhbbbhho.',
  'hbbbbbbbbhhhh.....hbbhho..',
  'hbbbbbbbhhhh.......hhho..',
  '.hbbbbbhhh..........hho..',
  '.hbbbbhhh............ho..',
  '..hbbhh..............o...',
]

const MAID_HEADBAND = [
  '.........owwo..owwo.........',
  '.....owwowwwwoowwwwowwo.....',
  '...owwwwwswwwwwwwwswwwwo...',
  '..owwswwwwwwwwwwwwwwswwwo..',
  '.owwwwwwwsssssssswwwwwwwwo.',
  'owwswwwsshhhhhhhhsswwwswwo.',
  'owwwsshh..........hhsswwwo.',
  '.owsh................hswo..',
  '..oh..................ho...',
]

const WHALE_EAR = [
  '........ohh.',
  '......oohbho',
  '....oohbbbho',
  '..oohbbbbbho',
  'oohhbbbbbbho',
  'ohhbbbbbbsso',
  '.oossssssso.',
  '...oosooso..',
]

const WHALE_HAIR = [
  '....ohbbho....',
  '...ohbbbho....',
  '...ohblbho....',
  '..ohbllbho....',
  '..ohbllbho....',
  '.ohbbllbho....',
  '.ohbbllbho....',
  '.ohbblbbho....',
  'ohbbbllbho....',
  'ohbbbllbbho...',
  'ohbbbllbbho...',
  'ohbbbllbbho...',
  'ohbblallbho...',
  '.ohblallbho...',
  '.ohblallbbho..',
  '..ohllallbbho.',
  '...ohllallbho.',
  '....ohllalbho.',
  '.....ohllalho.',
  '......ohllaho.',
  '...oh..ohllho.',
  '..ohho.ohllho.',
  '..ohlhohllho..',
  '...ohlllaho...',
  '....oohhho....',
  '......ooo.....',
]

const CLAUDE_HAIR = [
  '.....ohbbho.....',
  '....ohblbho.....',
  '....ohbllbho....',
  '...ohbbllbho....',
  '...ohbbllbho....',
  '...ohbbllbho....',
  '..ohbbbllbho....',
  '..ohbbbllbho....',
  '..ohbbbllbho....',
  '.ohbbbbllbho....',
  '.ohbbbbllbho....',
  '.ohbbbllbbho....',
  'ohbbbbllbbho....',
  'ohbbbbllbbho....',
  'ohbbbllbbbho....',
  'ohbbbllbbbho....',
  'ohbbllbbbbho....',
  'ohbbllbbbbho....',
  '.ohbbllbbbho....',
  '.ohbbllbbbho....',
  '..ohbbllbbho....',
  '..ohbbllbbho....',
  '...ohbbllbho....',
  '...ohbbllbbho...',
  '....ohbbllbho...',
  '....ohbbllbho...',
  '.....ohbllbho...',
  '.....ohbllbho...',
  '......ohllbho...',
  '...oh..ohllho...',
  '..ohho.ohllho...',
  '..ohbhohllbho...',
  '...ohblllaho....',
  '....ohhbaho.....',
  '.....ooooo......',
]

const WHALE_TAIL = [
  '..................oo...',
  '.................oho...',
  '................ohho...',
  '...............ohbho...',
  '..............ohbbho...',
  '....oo.......ohbbbho...',
  '....ohoo....ohbbbbho...',
  '.....ohhhooohbbbbbho...',
  '......ohhbbbbbbbbho....',
  '.......ohhbbbbbbho.....',
  '........oohbbbbho......',
  '..........ohbbho.......',
  '..........ohbbho.......',
  '.........ohbbbho.......',
  '........ohbbbbho.......',
  '.......ohbbbblho.......',
  '......ohbbbblho........',
  '....oohbbbblho.........',
  '..oohbbbbblho..........',
  'oohbbbbbllho...........',
  'ohbbbblllho............',
  'ohbbblllho.............',
  '.ohhllhho..............',
  '..oooooo...............',
]

const MAID_DRESS = [
  '............owwo............',
  '.........oowwwwwwoo.........',
  '.......oowwdwwwwdwwwoo......',
  '......odwwwddiidwwwwwdo.....',
  '......odwswddddddwswwdo.....',
  '.....oddwwwswddwswwwwddo....',
  '.....oddwswwwddwwwswwddo....',
  '.....oddwswwwwwwwwswwddo....',
  '.....odddwswwowwwswwdddo....',
  '.....odddddddddddddddddo....',
  '.....odddgddddddddgddddo....',
  '....oddddwwwwwwwwwwdddddo...',
  '....odddwswwwwwwwwswddddo...',
  '...odddwswwwwwwwwwwswddddo..',
  '...oddwswwwwwwwwwwwwswdddo..',
  '..odddwswwwwwwwwwwwwswddddo.',
  '..oddwswwwwwwwwwwwwwwswdddo.',
  '.oddgwswwwwwwwwwwwwwwswgddo',
  '.odddwswwwwwwwwwwwwwwswdddo',
  'odddggwswwwwwwwwwwwwswggddo',
  'odddgdwwswwwwwwwwwwswwdgddo',
  'oddgddwsswwswwwwswwsswddgdo',
  'oddggddwwwwwwwwwwwwwwddggdo',
  '.owwwwwsswwsswwsswwsswwwwo.',
  '..owswwwwwwwwwwwwwwwwswo..',
  '...oowwoowwoowwoowwoowoo...',
]

const CLAUDE_DRESS = [
  '............owwo............',
  '.........oowwwwwwoo.........',
  '.......oowwwssssswwwoo.......',
  '......owwwwwsdssswwwwwo......',
  '.....owwwwwwgfgwwwwwwwwo.....',
  '.....owsswwwdddwwwwsswwo.....',
  '....owswwwwddddwwwwwwswo....',
  '....owwwwwsddddswwwwwwwwo....',
  '.....owwwsddddddswwwwwwo.....',
  '.....oddddddddddddddddo.....',
  '.....oddgdddddddddgdddo.....',
  '.....odddgggggggggddddo.....',
  '....odddgwwwswbbbgdddddo....',
  '....odddgwwwswbbbgdddddo....',
  '...odddgwwwsswbbblgdddddo...',
  '...oddgwwwswswbbblgdddddo...',
  '..odddgwwwswswbbbblgdddddo..',
  '..oddgwwwswwswbbbblgdddddo..',
  '.odddgwwswwwswbbbbblgdddddo.',
  '.oddgwwwswwwwswbbbbblgdddo..',
  'odddgwwswwwwwswbbbbbblgdddo.',
  'oddgwwwswwwwwswbbbbbbblgddo.',
  'oddgwwswwwwwwwswbbbbbblgddo.',
  'oddgwwswwwwwwwswbbbbblgdddo.',
  'oddgwwswwwwwwwswbbbblgddddo.',
  'oddggggwwggwwwggbbblgddddo..',
  '.odddddggggggggggggdddddo..',
  '..owwwsswwwsswwwsswwwwwo...',
  '...owswwswwswwswwswwswo....',
  '....ooowwoowwoowwoowoo.....',
]

const POSES = [
  { bob: 0, sway: -1, leftArm: 'back', rightArm: 'forward', legs: 'stride' },
  { bob: -1, sway: 0, leftArm: 'down', rightArm: 'down', legs: 'passing' },
  { bob: 0, sway: 1, leftArm: 'forward', rightArm: 'back', legs: 'reverse' },
  { bob: -1, sway: 0, leftArm: 'down', rightArm: 'forward', legs: 'gather' },
  { bob: -1, sway: 2, leftArm: 'up', rightArm: 'up', legs: 'rise' },
  { bob: -1, sway: 1, leftArm: 'out', rightArm: 'out', legs: 'float' },
  { bob: 0, sway: -1, leftArm: 'out', rightArm: 'forward', legs: 'fall' },
  { bob: 0, sway: 0, leftArm: 'down', rightArm: 'down', legs: 'stand' },
]

function mirroredStamp(ctx, palette, x, y, rows) {
  ctx.save()
  ctx.translate(x, y)
  ctx.scale(-1, 1)
  stamp(ctx, palette, 0, 0, rows)
  ctx.restore()
}

function drawHair(ctx, palette, character, pose) {
  const locks = character === 'docker' ? WHALE_HAIR : CLAUDE_HAIR
  const y = (character === 'docker' ? 20 : 19) + pose.bob
  stamp(ctx, palette, 10 - pose.sway, y, locks)
  mirroredStamp(ctx, palette, 53 - pose.sway, y, locks)
  if (character === 'docker') {
    stamp(ctx, palette, 8, 19 + pose.bob, WHALE_EAR)
    mirroredStamp(ctx, palette, 54, 19 + pose.bob, WHALE_EAR)
  }
}

function drawArm(ctx, palette, character, side, pose, bob) {
  const sleeve = character === 'docker' ? { ...palette, c: palette.d, k: palette.e } : { ...palette, c: palette.w, k: palette.s }
  ctx.save()
  ctx.translate(side === 'left' ? 20 : 44, 33 + bob)
  if (side === 'left') ctx.scale(-1, 1)
  if (pose === 'up') {
    stamp(ctx, sleeve, 0, -6, [
      '....oppo', '...oppto', '...otpto', '..oowwo.', '.ocwswo.', 'occkwo..', 'occko...', '.oko....',
    ])
  } else if (pose === 'out') {
    stamp(ctx, sleeve, 0, 0, [
      '.ooo.......', 'occcoooo...', 'occclwwooo.', '.ockkwspppo', '..oookwtpto', '.....ooooo.',
    ])
  } else if (pose === 'forward') {
    stamp(ctx, sleeve, 0, 0, [
      '.ooo.....', 'occco....', 'occkko...', '.ockkwooo', '..okwwppo', '...owptpo', '....oooo.',
    ])
  } else if (pose === 'back') {
    stamp(ctx, sleeve, 0, 0, [
      '.ooo....', 'occco...', 'occkko..', '.ockko..', '.ockko..', '..owwo..', '..oswo..', '..oppto.', '...oppo.', '....oo..',
    ])
  } else {
    stamp(ctx, sleeve, 0, 0, [
      '.ooo....', 'occco...', 'occkko..', '.occko..', '.ockko..', '..owwo..', '..oswo..', '..oppo..', '..opto..', '...oo...',
    ])
  }
  ctx.restore()
}

function drawLegs(ctx, palette, character, pose) {
  const stockings = character === 'docker' ? palette : { ...palette, w: palette.s, s: palette.v, d: palette.w, e: palette.s }
  // Every pose has a shoe sole on row 63. Rendering height and collision size
  // remain independent of the costume, including Claude's longer skirt.
  const straight = [
    '.owwo.', '.owwo.', '.owswo', '.owso.', '.owso.', '.owso.', '.owso.', '.oddo.', '.owdo.', 'oddedo', 'oddddo', '.oooo.',
  ]
  const bent = [
    'owwo....', 'owswo...', '.owswo..', '..owso..', '..owso..', '...oddo.', '...owdo.', '...odddo', '....ooo.',
  ]
  if (pose === 'stride') {
    stamp(ctx, stockings, 20, 51, [
      '..owwo..', '..owswo.', '..owso..', '.owso...', '.owso...', 'owso....', 'owso....', 'oddo....', 'owdo....', 'odddo...', '.ooo....',
    ])
    stamp(ctx, stockings, 35, 52, [
      'owwo....', 'owswo...', '.owswo..', '.owso...', '..owso..', '..owso..', '...owso.', '...oddo.', '...owdo.', '...odded', '...odddd', '....oooo',
    ])
  } else if (pose === 'reverse') {
    stamp(ctx, stockings, 34, 51, bent)
    stamp(ctx, stockings, 21, 52, [
      '...owwo', '..owswo', '..owso.', '.owso..', '.owso..', '.owso..', 'owso...', 'oddo...', 'owdo...', 'oddedo.', 'oddddo.', '.oooo..',
    ])
  } else if (pose === 'passing' || pose === 'gather') {
    stamp(ctx, stockings, pose === 'passing' ? 22 : 34, 51, bent)
    stamp(ctx, stockings, pose === 'passing' ? 32 : 24, 52, straight)
  } else if (pose === 'rise') {
    stamp(ctx, stockings, 21, 51, bent)
    stamp(ctx, stockings, 35, 52, [
      'owwo...', 'owswo..', 'owso...', '.owso..', '.owso..', '.owso..', '..owso.', '..oddo.', '..owdo.', '..odded', '..odddd', '...oooo',
    ])
  } else if (pose === 'float') {
    stamp(ctx, stockings, 22, 52, straight)
    stamp(ctx, stockings, 35, 51, bent)
  } else if (pose === 'fall') {
    stamp(ctx, stockings, 24, 52, straight)
    stamp(ctx, stockings, 35, 52, [
      'owwo...', 'owswo..', 'owso...', '.owso..', '.owso..', '.owso..', '.owso..', '..oddo.', '..owdo.', '..odded', '..odddd', '...oooo',
    ])
  } else {
    stamp(ctx, stockings, 24, 52, straight)
    stamp(ctx, stockings, 34, 52, straight)
  }
}

function drawFlower(ctx, palette, x, y) {
  stamp(ctx, palette, x, y, [
    '....oh.o....',
    '..ohblobo...',
    '.oblbblblo..',
    '..oblalbo...',
    'ohllgfgllho.',
    '.oblgfglbo..',
    '..oblalbo...',
    '.oblbblblo..',
    '..obhohbo...',
    '....o.o.....',
  ])
}

function drawCostumeDetails(ctx, palette, character, bob) {
  if (character === 'docker') {
    // Rounded whale and its little water spout on the white apron.
    stamp(ctx, palette, 29, 46 + bob, [
      '..b.b.....', '..b.b.....', '...b....b.', '..bbbbb.bb', '.bblbbbbbo', '.bbbbbbbo.', '..bbbbb...',
    ])
    stamp(ctx, palette, 27, 32 + bob, ['dd..dd', 'ddijdd', '.dddd.', '..dd..', '.d..d.'])
    stamp(ctx, palette, 41, 19 + bob, ['bbo.bb', 'bllobb', '.bobb.', '..bo..'])
  } else {
    // Cream lace, dark waistcoat and copper sash carry the dress silhouette.
    stamp(ctx, palette, 29, 34 + bob, ['..g..', '.gfg.', 'ggfgg', '.gfg.', '..g..'])
    stamp(ctx, palette, 19, 52 + bob, ['.g.', 'gfg', '.g.', 'dgd', '.g.', '.g.'])
    stamp(ctx, palette, 41, 52 + bob, ['.g.', 'gfg', '.g.', 'dgd', '.g.', '.g.'])
    stamp(ctx, palette, 40, 18 + bob, [
      '.ddd..ddd.', 'ddeddodedo', '.dddddedd.', '..ddddd...', '..dd.dd...', '..dg..do..', '..dg..dso.', '...g..swo.', '...f..swo.', '...g...so.',
    ])
  }
}

function drawHead(ctx, palette, character, bob) {
  stamp(ctx, palette, 17, 6 + bob, HEAD)
  stamp(ctx, palette, 21, 17 + bob, FACE)
  stamp(ctx, palette, 24, 23 + bob, EYES)
  stamp(ctx, palette, 23, 29 + bob, ['rr..............rr', '.r..............r.'])
  stamp(ctx, palette, 31, 30 + bob, ['.t.', '.r.', '...'])
  stamp(ctx, palette, 19, 8 + bob, character === 'docker' ? WHALE_FRINGE : CLAUDE_FRINGE)
  if (character === 'docker') {
    stamp(ctx, palette, 18, 3 + bob, MAID_HEADBAND)
    stamp(ctx, palette, 30, 1 + bob, ['..oooo.', '.ohbho.', 'ohbho..', 'oho....', 'oh.....'])
    // Curled cheek locks stay in front of the face and collar.
    stamp(ctx, palette, 18, 23 + bob, ['hbho.', 'hlho.', 'hlho.', 'hlho.', '.hlho', '.hlho', '..lho', '..lao', '.llho', '.oho.'])
    mirroredStamp(ctx, palette, 46, 23 + bob, ['hbho.', 'hlho.', 'hlho.', 'hlho.', '.hlho', '.hlho', '..lho', '..lao', '.llho', '.oho.'])
  } else {
    stamp(ctx, palette, 18, 22 + bob, ['hbbho', 'hblho', 'hblho', 'hblho', '.hlho', '.hlho', '.hlho', '.hlho', '.hlho', '..hho'])
    mirroredStamp(ctx, palette, 46, 22 + bob, ['hbbho', 'hblho', 'hblho', 'hblho', '.hlho', '.hlho', '.hlho', '.hlho', '.hlho', '.hlho', '..hho'])
    drawFlower(ctx, palette, 41, 10 + bob)
  }
}

function drawPose(ctx, character, pose) {
  const palette = PALETTES[character]
  if (character === 'docker') stamp(ctx, palette, 40 + pose.sway, 31 + pose.bob, WHALE_TAIL)
  drawHair(ctx, palette, character, pose)
  drawLegs(ctx, palette, character, pose.legs)
  drawArm(ctx, palette, character, 'left', pose.leftArm, pose.bob)
  drawArm(ctx, palette, character, 'right', pose.rightArm, pose.bob)
  stamp(ctx, palette, 18, 31 + pose.bob, character === 'docker' ? MAID_DRESS : CLAUDE_DRESS)
  drawCostumeDetails(ctx, palette, character, pose.bob)
  drawHead(ctx, palette, character, pose.bob)
}

const spriteSheets = new Map()

/** Build each character once, in the browser after mounting. */
export function createRunnerSpriteSheet(character = 'docker') {
  const id = character === 'claude' ? 'claude' : 'docker'
  if (spriteSheets.has(id)) return spriteSheets.get(id)
  const canvas = document.createElement('canvas')
  canvas.width = FRAME_WIDTH * FRAME_COUNT
  canvas.height = FRAME_HEIGHT
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  ctx.imageSmoothingEnabled = false
  POSES.forEach((pose, frame) => {
    ctx.save()
    ctx.translate(frame * FRAME_WIDTH, 0)
    drawPose(ctx, id, pose)
    ctx.restore()
  })
  const sheet = { canvas, frameWidth: FRAME_WIDTH, frameHeight: FRAME_HEIGHT, frames: FRAME_COUNT }
  spriteSheets.set(id, sheet)
  return sheet
}

/** x is the character center; feetY is the bottom edge of her shoes. */
export function drawRunnerSprite(ctx, sheet, { x, feetY, frame = 7, height = 64 }) {
  if (!ctx || !sheet) return
  const width = height * sheet.frameWidth / sheet.frameHeight
  const pose = Math.max(0, Math.min(sheet.frames - 1, Math.floor(frame)))
  ctx.imageSmoothingEnabled = false
  ctx.drawImage(sheet.canvas, pose * sheet.frameWidth, 0, sheet.frameWidth, sheet.frameHeight,
    Math.round(x - width / 2), feetY - height, width, height)
}
