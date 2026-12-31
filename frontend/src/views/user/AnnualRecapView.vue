<template>
  <div class="recap" @wheel.prevent="wheel">
    <div id="haze" :style="backdrop"></div>
    <main
      id="deck"
      :class="{ day: page === 1, morning: art === 7, future: page === 7 }"
      :style="{ transform: 'translate(-50%,-50%) scale(' + scale + ')' }"
      @pointerdown="start = $event.clientY"
      @pointerup="swipe"
      @pointercancel="start = null"
    >
      <div id="sky" :style="backdrop"></div>
      <div id="dust">
        <i
          v-for="i in 38"
          :key="i"
          :style="{
            top: ((i * 71) % 98) + '%',
            left: ((i * 39) % 100) + '%',
            animationDelay: -(i % 9) * 0.75 + 's',
          }"
        ></i>
      </div>
      <div v-if="page === 7" id="fireworks"><i v-for="(style, k) in sparks" :key="k" :style="style"></i></div>
      <div class="fade"></div>
      <div id="ship" :style="{ width: ship[0] + 'px', left: ship[1] + 'px', top: ship[2] + 'px' }">
        <div><img :src="assets + 'boat.svg'" alt="纸船" /><img :src="assets + 'boat.svg'" alt="" /></div>
      </div>
      <div v-if="page" id="progress"><i v-for="n in pages" :key="n" :class="{ seen: n <= page }"></i></div>
      <header>
        <button id="brand" aria-label="返回用户后台" @click="exit">
          <img src="/tokenfree/logo.svg" alt="" />TokenFree<span>年度报告</span>
        </button>
        <button
          id="sound"
          :class="{ on: playing }"
          :aria-label="playing ? '暂停音乐' : '播放音乐'"
          @click="music(!playing)"
        >
          <i v-for="i in 4" :key="i"></i>
        </button>
        <button class="close" aria-label="退出报告" @click="exit">×</button>
      </header>
      <section
        :key="page"
        class="view"
        :class="{ cover: page === 0, stellar: page === 2, chrono: page === 4 }"
        aria-live="polite"
      >
        <template v-if="page === 0">
          <div class="year"><em></em>2026<em></em></div>
          <h1>灵感漂流记</h1>
          <p>{{ state === 'empty' ? '你的纸船，正等着第一阵风。' : '把这一年的想法，折成一艘纸船。' }}</p>
          <div class="english">A voyage of ideas</div>
        </template>
        <template v-else-if="page === 7">
          <div class="badge">你好，新的一年</div>
          <div class="year"><em></em>2027<em></em></div>
          <p>
            {{
              report?.peakHour != null
                ? '还记得那些在' + hourLabel(report.peakHour) + '冒出的灵感吗？'
                : '把心里那个想法，带去新的一年吧。'
            }}<br />愿明年的你，能笑着对朋友说
          </p>
          <h2>「看，这是我做的。」</h2>
        </template>
        <template v-else-if="report">
          <div v-if="page < 6" class="kicker">
            <i>0{{ page }}</i
            >{{ chapters[page] }}
          </div>
          <template v-if="page === 1">
            <h2>还记得吗？</h2>
            <div class="big">
              {{ +report.first.slice(5, 7) }}<span>月</span>{{ +report.first.slice(8, 10) }}<span>日</span>
            </div>
            <p>
              那天 <b>{{ report.first.slice(11, 16) }}</b
              >，你在这里留下了<br />第一条调用记录。
            </p>
            <p v-if="report.firstModel" class="note truncate" :title="report.firstModel">
              那时的搭档是 {{ report.firstModel }}
            </p>
            <p v-else class="note">那天，我们的故事开始了。</p>
          </template>
          <template v-if="page === 2">
            <h2>这一程，你来了</h2>
            <div class="big">{{ report.active }}<span>天</span></div>
            <p v-if="report.dayRank">
              你的活跃天数超过了同期 <b>{{ report.dayRank }}%</b> 的用户。
            </p>
            <p v-else>每一颗亮星，都记得你来过。</p>
            <p>
              {{
                report.streak > 1
                  ? '最长的一次，你连续来了 ' + report.streak + ' 天。'
                  : '有灵感的日子，就来这里。'
              }}
            </p>
            <svg class="stars" viewBox="0 0 340 210" aria-label="点击星星查看当天的调用数">
              <g v-for="(s, i) in stars" :key="s.date" @click="star = i">
                <circle
                  :cx="s.x"
                  :cy="s.y"
                  :r="star === i ? 5 : s.calls ? 3 : 1.6"
                  :fill="star === i ? '#fff' : s.calls ? '#ffebae' : '#9db4ce'"
                />
                <circle :cx="s.x" :cy="s.y" r="10" fill="transparent" />
              </g>
            </svg>
            <button class="starline" @click="star = (star + 1) % stars.length">
              {{
                star < 0
                  ? '✦ 点一颗星，看看那天 ✦'
                  : dayLabel(stars[star].date) + ' ' + stars[star].calls.toLocaleString() + ' 次调用'
              }}
            </button>
          </template>
          <template v-if="page === 3">
            <h2>这一程，你{{ report.approximate ? '至少' : '' }}发起了</h2>
            <div
              class="big"
              :style="{
                fontSize: report.calls >= 1000000 ? '45px' : report.calls >= 100000 ? '56px' : '69px',
              }"
            >
              {{ report.calls.toLocaleString() }}<span>次调用</span>
            </div>
            <p>
              最热闹的是 <b>{{ dayLabel(report.peakDate) }}</b
              >，<br />那天，你{{
                report.approximate && report.peakDate === '2026-08-26' ? '至少' : ''
              }}留下了 <b>{{ report.peakCalls.toLocaleString() }}</b> 次调用。
            </p>
            <p v-if="report.detailCalls" class="units">
              {{ report.partial ? '8 月 28 日起' : '累计' }}使用 <b>{{ tokenCount }}</b> Token
            </p>
            <p v-if="report.images || report.videos" class="units">
              {{ report.partial ? '同期' : '' }}用量记录里有
              {{
                [
                  report.images && report.images.toLocaleString() + ' 张图片',
                  report.videos && report.videos.toLocaleString() + ' 段视频',
                ]
                  .filter(Boolean)
                  .join('、')
              }}
            </p>
            <p v-if="report.callRank" class="note">调用次数超过了 {{ report.callRank }}% 的活跃用户。</p>
            <p v-else-if="report.tokenRank" class="note">
              Token 用量超过了 {{ report.tokenRank }}% 的活跃用户。
            </p>
          </template>
          <template v-if="page === 4">
            <div class="timeTitle">
              {{ report.peakHour == null ? '随心出发' : hourLabel(report.peakHour) }}
            </div>
            <p v-if="report.peakHour != null">
              有 <b>{{ report.peakDays }} 天</b>，你在这一小时出现。<br />{{
                report.title === 'night'
                  ? '窗外安静了，脑海里却很热闹。'
                  : report.title === 'morning'
                    ? '早起的想法，带着一点阳光。'
                    : '这是你调用最频繁的时段。'
              }}
            </p>
            <p v-else>时间没有固定的刻度。<br />有了想法，随时都可以启航。</p>
            <div id="bars">
              <button
                v-for="(v, i) in report.hours"
                :key="i"
                :aria-label="i + ' 点'"
                :class="{ sel: hour === i }"
                @click="hour = i"
              >
                <i
                  :style="{
                    height: v ? Math.max(3, (v * 100) / maxHour) + '%' : '0%',
                    animationDelay: i * 0.02 + 's',
                  }"
                ></i>
              </button>
            </div>
            <div class="axis">
              <span>00</span><span>06</span><span>12</span><span>18</span><span>24 时</span>
            </div>
            <div class="note">
              {{
                hour >= 0
                  ? hour +
                    ' 时 ' +
                    report.hours[hour].toLocaleString() +
                    ' 次 · 占 ' +
                    ((100 * report.hours[hour]) / report.calls).toFixed(1) +
                    '%（北京时间）'
                  : '点选时段，看看那时的你。'
              }}
            </div>
            <p v-if="report.sameHour" class="units">
              常用时段明确的活跃用户中，{{ report.sameHour }}% 和你同频。
            </p>
          </template>
          <template v-if="page === 5">
            <h2>
              {{ report.modelCount === 1 ? '一路同行的搭档' : '试过 ' + report.modelCount + ' 个模型，'
              }}<br />{{ report.modelCount === 1 ? '是它。' : '最常见的搭档是它们。' }}
            </h2>
            <div class="modelList">
              <button
                v-for="(m, i) in report.models"
                :key="m.name"
                class="model"
                :class="{ sel: model === i }"
                @click="model = i"
              >
                <b>{{ m.calls.toLocaleString() }}</b
                ><span class="truncate" :title="m.name">{{ m.name }}</span>
                <span
                  class="line"
                  :style="{ '--bar': (100 * m.calls) / report.models[0].calls + '%' }"
                ></span>
              </button>
            </div>
            <div class="note">
              {{ report.partial ? '8 月 28 日起，' : '' }}这位搭档的调用占比为
              {{ ((100 * report.models[model].calls) / report.detailCalls).toFixed(1) }}%。
            </div>
          </template>
          <div v-if="page === 6" id="summary">
            <div class="badge">✦ 我的 2026 年度称号 ✦</div>
            <h1>{{ title[0] }}</h1>
            <p>{{ title[1] }}</p>
            <div class="stats">
              <div v-for="tag in report.tags" :key="tag">{{ tag }}</div>
            </div>
          </div>
        </template>
      </section>
      <footer id="foot">
        <template v-if="page === 0">
          <template v-if="report || state === 'empty'">
            <div class="hint">{{ through ? '截至 ' + through + ' · 北京时间' : '2026 年度报告' }}</div>
            <button class="primary" @click="go(1, true)">
              {{ report ? '开启我的旅程' : '迎接 2027' }} →
            </button>
            <button class="hint" @click="go(1, false)">静音进入</button>
          </template>
          <template v-else>
            <p>
              {{
                state === 'error'
                  ? '报告暂时无法读取'
                  : state === 'pending'
                    ? '你的报告还在准备中'
                    : '正在展开航海图…'
              }}
            </p>
            <button v-if="state !== 'loading'" class="primary" @click="load">重新读取</button>
          </template>
        </template>
        <template v-else-if="page === 6">
          <button class="primary" @click="go(1)">驶向 2027 →</button>
          <div class="action">
            <button @click="go(-1)">上一页</button><button @click="showPoster(false)">保存海报</button
            ><button @click="showPoster(true)">分享年度称号</button>
          </div>
        </template>
        <template v-else-if="page === 7">
          <div v-if="report" class="row">
            <button class="secondary" @click="showPoster(false)">保存海报</button
            ><button class="primary" @click="showPoster(true)">分享我的旅程</button>
          </div>
          <div class="action">
            <button v-if="report" @click="go(-1)">回看年度称号</button
            ><button @click="page = 0">再看一次</button><button @click="exit">返回后台</button>
          </div>
        </template>
        <div v-else class="nav">
          <button aria-label="上一页" @click="go(-1)">←</button
          ><button class="next" @click="go(1)">上滑继续</button
          ><button aria-label="下一页" @click="go(1)">→</button>
        </div>
        <div v-if="makingPoster" role="status">正在制作邀请海报…</div>
        <div v-else-if="posterError" role="alert">邀请海报生成失败，请重试</div>
      </footer>
    </main>
    <audio
      ref="bgm"
      :src="assets + 'tide.mp3'"
      loop
      preload="none"
      @play="playing = true"
      @pause="playing = false"
    ></audio>
    <dialog ref="modal" @close="discard">
      <img v-if="url" :src="url" alt="含个人邀请二维码的年度分享海报" />
      <div>海报含你的专属邀请二维码</div>
      <div>长按图片保存，或 <a :href="url" download="TokenFree-2026.png">下载海报</a></div>
      <button @click="modal?.close()">关闭</button
      ><button v-if="canShare" id="native" @click="share">确认分享</button>
    </dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { apiClient } from '@/api/client'
import { claimRecapPrompt } from './recap/prompt'
import { assets, calendar, dayLabel, hourLabel, poster, titles, type Report } from './recap/report'

const router = useRouter()
const auth = useAuthStore()
const chapters = ['', '启航那天', '一起走过的日子', '灵感的潮汐', '你的灵感时钟', '默契搭档']
const report = shallowRef<Report>()
const state = ref('loading')
const through = ref('')
const page = ref(0),
  hour = ref(-1),
  star = ref(-1),
  model = ref(0)
const pages = computed(() =>
  report.value ? [0, 1, 2, 3, 4, ...(report.value.modelCount ? [5] : []), 6, 7] : [0, 7],
)
const stars = computed(() => (report.value ? calendar(report.value) : []))
const maxHour = computed(() => Math.max(...(report.value?.hours ?? [])))
const tokenCount = computed(() => {
  const n = report.value?.tokens || 0
  return n >= 1e8
    ? (n / 1e8).toFixed(2) + ' 亿'
    : n >= 1e4
      ? (n / 1e4).toFixed(2) + ' 万'
      : n.toLocaleString()
})
const title = computed(() => titles[report.value?.title ?? 'first'])
const art = computed(() =>
  page.value === 6
    ? title.value[2]
    : page.value === 7
      ? 9
      : page.value === 4 && report.value?.title === 'morning'
        ? 7
        : page.value,
)
const backdrop = computed(() => ({ backgroundImage: 'url(' + assets + art.value + '.webp)' }))
const positions = [
  [180, 171, 581],
  [102, 242, 572],
  [73, 240, 661],
  [115, 136, 625],
  [86, 128, 647],
  [100, 268, 626],
  [157, 200, 578],
  [110, 200, 601],
]
const ship = computed(() => (art.value === 7 ? [114, 154, 639] : positions[page.value]))
const scale = ref(1)
const resize = () => {
  scale.value = Math.min(innerWidth / 400, innerHeight / 844)
}
const exit = () => router.replace(router.options.history.state.back === '/usage' ? '/usage' : '/dashboard')
const sparks = Array.from({ length: 120 }, (_, i) => {
  const k = i % 40,
    r = 16 + (k % 9) * 4
  return {
    left: [32, 364, 304][Math.floor(i / 40)] + 'px',
    top: [202, 147, 413][Math.floor(i / 40)] + 'px',
    '--x': Math.cos(k * 2.4) * r + 'px',
    '--y': Math.sin(k * 2.4) * r + 'px',
    animationDelay: Math.floor(i / 40) * 0.72 + 's',
  }
})

let request: AbortController | undefined
async function load() {
  request?.abort()
  const controller = new AbortController()
  request = controller
  modal.value?.close()
  page.value = 0
  state.value = 'loading'
  report.value = undefined
  star.value = -1
  model.value = 0
  try {
    const { data } = await apiClient.get<Report | { state: 'empty' | 'pending'; through?: string }>(
      '/usage/recap/2026',
      { signal: controller.signal },
    )
    if (controller.signal.aborted) return
    through.value = data.through?.slice(0, 16).replace('T', ' ') || ''
    state.value = data.state
    if (auth.user?.id && data.state !== 'pending') void claimRecapPrompt(auth.user.id)
    if (data.state === 'ready') {
      report.value = data
      hour.value = data.peakHour ?? -1
    }
  } catch {
    if (!controller.signal.aborted) state.value = 'error'
  }
}
watch(() => auth.user?.id, load)
const playing = ref(false),
  bgm = ref<HTMLAudioElement>()
let enabled = false,
  muted = false
function music(on: boolean) {
  enabled = on
  muted = !on
  const audio = bgm.value
  if (!audio) return
  audio.volume = 0.48
  if (on && !document.hidden)
    audio.play().catch(() => {
      playing.value = false
    })
  else audio.pause()
}
const visibility = () => music(enabled)
const modal = ref<HTMLDialogElement>()
let lastWheel = 0,
  start: number | null = null
function go(step: number, withMusic?: boolean) {
  if (modal.value?.open || !(report.value || state.value === 'empty')) return
  const next = pages.value[pages.value.indexOf(page.value) + step]
  if (next === undefined) return
  if (page.value === 0) music(withMusic ?? !muted)
  page.value = next
}
function swipe(e: PointerEvent) {
  if (start != null && Math.abs(start - e.clientY) > 40) go(Math.sign(start - e.clientY))
  start = null
}
function wheel(e: WheelEvent) {
  if (Math.abs(e.deltaY) > 12 && Date.now() - lastWheel > 760) {
    go(Math.sign(e.deltaY))
    lastWheel = Date.now()
  }
}
function keys(e: KeyboardEvent) {
  if (['ArrowRight', 'ArrowDown', 'PageDown'].includes(e.key)) go(1)
  if (['ArrowLeft', 'ArrowUp', 'PageUp'].includes(e.key)) go(-1)
}
const url = ref(''),
  canShare = ref(false),
  makingPoster = ref(false),
  posterError = ref(false)
let file: File
function discard() {
  URL.revokeObjectURL(url.value)
  url.value = ''
}
async function showPoster(sharing: boolean) {
  const current = report.value
  if (!current || makingPoster.value) return
  makingPoster.value = true
  posterError.value = false
  try {
    const { data } = await apiClient.get<{ aff_code: string }>('/usage/recap/2026/invite')
    if (!data.aff_code) throw new Error('缺少邀请码')
    const invite = new URL('/register', window.location.origin)
    invite.searchParams.set('aff', data.aff_code)
    const blob = await poster(current, invite.href)
    if (report.value !== current || !modal.value || modal.value.open) return
    file = new File([blob], 'TokenFree-2026.png', { type: blob.type })
    url.value = URL.createObjectURL(blob)
    canShare.value = sharing && !!navigator.canShare?.({ files: [file] })
    modal.value.showModal()
  } catch {
    if (report.value === current) posterError.value = true
  } finally {
    makingPoster.value = false
  }
}
async function share() {
  try {
    await navigator.share({ files: [file] })
    modal.value?.close()
  } catch {
    canShare.value = false
  }
}
onMounted(() => {
  resize()
  window.addEventListener('resize', resize)
  window.addEventListener('keydown', keys)
  document.addEventListener('visibilitychange', visibility)
  void load()
})
onBeforeUnmount(() => {
  request?.abort()
  music(false)
  discard()
  window.removeEventListener('resize', resize)
  window.removeEventListener('keydown', keys)
  document.removeEventListener('visibilitychange', visibility)
})
</script>

<style scoped src="./recap/recap.css"></style>
