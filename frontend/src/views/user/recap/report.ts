export interface Report {
  state: 'ready'
  through: string
  first: string
  firstModel: string
  partial: boolean
  approximate: boolean
  daily: Record<string, number>
  active: number
  streak: number
  calls: number
  tokens: number
  images: number
  videos: number
  peakDate: string
  peakCalls: number
  hours: number[]
  peakHour: number | null
  peakDays: number
  modelCount: number
  detailCalls: number
  models: { name: string; calls: number }[]
  dayRank?: number
  tokenRank?: number
  callRank?: number
  sameHour?: number
  tags: string[]
  title: keyof typeof titles
}

export const titles = {
  night: ['深夜航海家', '城市熄了灯，你的想法还亮着。', 6],
  morning: ['晨光领航员', '天刚刚亮，你的灵感已经出发了。', 7],
  explorer: ['群岛探索家', '每一次好奇，都带你去一座新的岛。', 10],
  voyager: ['长航记录者', '昨天的故事，你今天又写了一行。', 11],
  art: ['灵感造梦师', '你把脑海里的风景，带到了眼前。', 12],
  film: ['光影导演', '在你的镜头里，想象有了下一秒。', 13],
  partner: ['默契同行者', '一路相伴，熟悉的搭档最懂你。', 14],
  wave: ['乘风破浪者', '一程又一程，你留下了长长的航迹。', 15],
  library: ['知识收藏家', '字句汇成海，你的好奇心没有尽头。', 16],
  spark: ['灵感爆发家', '有一天，你的想法像烟花一样盛开。', 17],
  free: ['自由航行者', '潮有涨落，你有自己的节奏。', 18],
  first: ['初航者', '第一颗星已经亮了，海才刚刚展开。', 19],
} as const

export const assets = '/campaign/recap-2026/'
export const dayLabel = (s: string) => Number(s.slice(5, 7)) + ' 月 ' + Number(s.slice(8, 10)) + ' 日'
export function hourLabel(h: number) {
  const part = h < 5 ? '凌晨' : h < 9 ? '清晨' : h < 12 ? '上午' : h < 14 ? '中午' : h < 18 ? '下午' : '晚上'
  return part + ' ' + (h > 12 ? h - 12 : h) + ' 点'
}

export function calendar(r: Report) {
  const from = Date.parse(r.first.slice(0, 10))
  const length = 1 + (Date.parse(r.through.slice(0, 10)) - from) / 86400000
  return Array.from({ length }, (_, i) => {
    const date = new Date(from + i * 86400000).toISOString().slice(0, 10)
    const angle = i * 2.399963
    const radius = Math.sqrt((i + 1) / length)
    const x = radius * Math.cos(angle),
      y = radius * Math.sin(angle)
    return { date, calls: r.daily[date] || 0, x: 170 + 149 * x + 20 * y, y: 105 + 81 * y - 41 * x }
  })
}

// The poster deliberately excludes the private report, identifiers, model
// names, timing and usage amounts. The background is a local same-origin asset.
export async function poster(r: Report) {
  const [name, line, art] = titles[r.title]
  async function load(file: string) {
    const image = new Image()
    image.src = assets + file
    await image.decode()
    return image
  }
  const [bg, boat] = await Promise.all([load(art + '.webp'), load('boat.svg')])
  const canvas = document.createElement('canvas')
  canvas.width = 1080
  canvas.height = 1620
  const ctx = canvas.getContext('2d')!
  ctx.scale(2.7, 2.7)
  ctx.drawImage(bg, 0, art === 7 ? -208 : -151, 400, 844)
  const shade = ctx.createLinearGradient(0, 0, 0, 600)
  shade.addColorStop(0, '#080a2e77')
  shade.addColorStop(0.34, '#15102d77')
  shade.addColorStop(0.57, '#15102d00')
  shade.addColorStop(0.72, '#11163400')
  shade.addColorStop(1, '#020b22f5')
  ctx.fillStyle = shade
  ctx.fillRect(0, 0, 400, 600)
  ctx.drawImage(boat, 130, 388, 140, 74)
  ctx.textAlign = 'center'
  function text(s: string, y: number, font: string, color = '#fff9eb', x = 200, width = 360) {
    ctx.fillStyle = color
    ctx.font = font
    ctx.fillText(s, x, y, width)
  }
  text('TokenFree    /    2026', 48, 'bold 16px Georgia')
  text('✦   我 的 年 度 称 号   ✦', 98, '13px sans-serif', '#ffe1ac')
  text(name, 162, 'bold 46px "Songti SC",STSong,SimSun,serif')
  text(line, 201, '17px "Songti SC",STSong,SimSun,serif')
  r.tags.forEach((s, i) => text(s, 516, 'bold 19px sans-serif', '#fff0cb', 115 + i * 170, 160))
  text('灵 感 漂 流 记     ·     TokenFree', 573, '13px Georgia,serif')
  return new Promise<Blob>((resolve, reject) =>
    canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error('无法生成海报'))), 'image/png'),
  )
}
