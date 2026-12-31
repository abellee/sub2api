import QRCode from 'qrcode'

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

// Encode the invitation locally, without sending the link to a QR service.
export async function poster(r: Report, invite: string) {
  const [name, line, art] = titles[r.title]
  async function load(file: string) {
    const image = new Image()
    image.src = assets + file
    await image.decode()
    return image
  }
  const [bg, boat, qr] = await Promise.all([
    load(art + '.webp'),
    load('boat.svg'),
    QRCode.toCanvas(invite, { errorCorrectionLevel: 'Q', margin: 4, scale: 6, color: { dark: '#0b1837' } }),
  ])
  const canvas = document.createElement('canvas')
  canvas.width = 1080
  canvas.height = 1800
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
  text('TokenFree    /    2026', 46, 'bold 16px Georgia')
  text('✦   我 的 年 度 称 号   ✦', 98, '13px sans-serif', '#ffe1ac')
  text(name, 162, 'bold 46px "Songti SC",STSong,SimSun,serif')
  text(line, 201, '17px "Songti SC",STSong,SimSun,serif')
  text('✦', 511, '13px Georgia', '#f9c986')
  r.tags.forEach((s, i) => text(s, 512, 'bold 18px sans-serif', '#ffefce', 111 + i * 178, 159))
  ctx.fillStyle = '#07142d'
  ctx.fillRect(0, 547, 400, 120)
  ctx.fillStyle = '#e9c58766'
  ctx.fillRect(26, 547, 348, 0.6)
  ctx.textAlign = 'left'
  text('TokenFree', 584, 'bold 23px Georgia', '#ffe3ac', 28)
  text('一起开启新的旅程', 613, 'bold 19px "Songti SC",STSong,SimSun,serif', '#fff8eb', 28)
  text('扫码接受我的邀请  →', 641, '14px sans-serif', '#d1d9ed', 28)
  // Draw whole modules at native resolution and keep the four-module border.
  ctx.resetTransform()
  const x = 1004 - qr.width, y = Math.floor(1638 - qr.height / 2)
  ctx.fillStyle = '#fff'
  ctx.beginPath()
  ctx.roundRect(x - 5, y - 5, qr.width + 10, qr.height + 10, 18)
  ctx.fill()
  ctx.drawImage(qr, x, y)
  return new Promise<Blob>((resolve, reject) =>
    canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error('无法生成海报'))), 'image/png'),
  )
}
