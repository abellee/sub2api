<script setup lang="ts">
import { computed } from 'vue'
import { emberButtonCost } from './rewards'
import { entryCostText, type AirdropEntryCost } from '@/api/airdrop'
import type { ConditionEvalResult, ConditionMatch } from '@/api/lottery'

const props = defineProps<{ canDismiss?: boolean; simulated?: boolean; conditions: ConditionEvalResult[]; match: ConditionMatch; blocked: string; reward: boolean; joined?: boolean; pending: boolean; checkError: string; loaded: boolean; loadError: boolean; loadProgress: number; budget?: number; entryCost?: AirdropEntryCost; extraEntryCost?: AirdropEntryCost; preview?: boolean; title?: string; description?: string; drawCount?: number; maxSearches?: number; extraSearches?: number; allowExtraSearch?: boolean; wins?: number; maxWins?: number }>()
const buttonCost = computed(() => props.loaded && !props.loadError && !props.reward ? emberButtonCost(props.entryCost) : '')
const buttonLabel = computed(() => {
  if (props.loadError) return '重新加载活动场景'
  if (!props.loaded) return `场景载入 ${props.loadProgress}%`
  if (props.reward) return '查看奖励'
  return buttonCost.value ? `开启活动，${buttonCost.value}` : '开启活动'
})
defineEmits<{ enter: []; check: []; retry: []; dismiss: []; exit: [] }>()
</script>

<template>
  <div class="event-entry">
    <div class="veil" aria-hidden="true"></div>
    <section class="invite" aria-labelledby="event-title">
      <slot />
      <div class="invite-top"><span class="signal"></span> 遗迹记录 · 限时活动</div>
      <div class="sigil" aria-hidden="true"><span></span><i>✧</i></div>
      <p class="eyebrow">THE ECHO OF EMBERS</p>
      <h1 id="event-title">{{ title || '余烬回响' }}</h1>
      <p class="lead">沉睡的余烬正在苏醒，新的馈赠即将降临。</p>
      <div class="divider" aria-hidden="true"><span></span>✦<span></span></div>
      <p v-if="description" class="description">{{ description }}</p>
      <p v-else class="description">被遗忘的馈赠仍留存在星域深处。<br>循着余烬微光，开启一段新的探索。</p>
      <p v-if="budget != null" class="pool-balance" aria-live="polite">
        <span>尚待唤醒的余烬</span>
        <strong>{{ budget.toLocaleString('en-US', { style: 'currency', currency: 'USD' }) }}</strong>
      </p>
      <section v-if="drawCount != null || wins != null" class="usage-summary" aria-label="本场参与次数">
        <div><span>已开启</span><strong>{{ drawCount ?? 0 }} 次</strong></div>
        <div><span>可中奖</span><strong>{{ wins ?? 0 }} / {{ maxWins || '不限' }} 次</strong></div>
        <div v-if="maxSearches" class="usage-note"><span>基础次数</span><strong>{{ maxSearches }} 次</strong></div>
        <div v-if="allowExtraSearch" class="usage-note"><span>可继续</span><strong>{{ extraSearches || '不限' }} 次</strong></div>
      </section>
      <section class="eligibility" aria-label="参与条件">
        <header>参与条件
          <span v-if="simulated">仅演示 · 未核对实际资格</span>
          <span v-else-if="reward">已获得奖励</span>
          <span v-else-if="joined">已报名</span>
          <span v-else-if="conditions.length">{{ match === 'any' ? '满足其一' : '全部满足' }}</span>
          <span v-else-if="!blocked">不限</span>
        </header>
        <ul v-if="conditions.length">
          <li v-for="(row, index) in conditions" :key="index">
            <span>
              <template v-if="row.condition.dimension === 'registered_days' && row.satisfied">
                <template v-if="row.condition.min_registered_days">注册满 {{ row.condition.min_registered_days }} 天 · </template>
                <template v-if="row.condition.max_registered_days">注册不超过 {{ row.condition.max_registered_days }} 天 · </template>
              </template>
              {{ row.detail }}
            </span>
            <span :class="{ unmet: !row.satisfied }">{{ row.satisfied ? '已满足' : '未满足' }}</span>
          </li>
        </ul>
        <header v-if="entryCost && entryCost.kind !== 'none'" class="mt-2">参与消耗<span>{{ entryCostText(entryCost) }}</span></header>
        <small v-if="entryCost && entryCost.kind !== 'none'">{{ preview ? '预览不扣费' : '开启后扣除，空箱也会消耗' }}</small>
        <small v-if="allowExtraSearch && extraEntryCost && extraEntryCost.kind !== 'none'">基础次数用尽后，继续开启消耗：{{ entryCostText(extraEntryCost) }}</small>
        <p v-if="blocked" role="status">{{ blocked }}
          <button v-if="checkError" type="button" @click="$emit('check')">重新核对</button>
        </p>
      </section>
      <div class="entry-actions">
        <button v-if="canDismiss" type="button" class="exit-button" @click="$emit('dismiss')">关闭</button>
        <button v-else type="button" class="exit-button" :disabled="pending" @click="$emit('exit')">退出</button>
        <button type="button" class="enter-button" :disabled="!loadError && (!loaded || !!blocked)" :aria-label="buttonLabel" @click="loadError ? $emit('retry') : $emit('enter')">
          <span>
            {{ loadError ? '重新载入' : loaded ? reward ? '查看奖励' : '开启' : `星域载入 ${loadProgress}%` }}
            <small v-if="buttonCost">{{ buttonCost }}</small>
          </span>
          <b aria-hidden="true">{{ loaded ? '⟶' : '✧' }}</b>
          <i class="button-progress" :style="{ transform: `scaleX(${loadProgress / 100})` }" aria-hidden="true"></i>
        </button>
      </div>
      <p v-if="canDismiss && !pending && !checkError" class="footnote">关闭不影响参与资格，开场时会再次提醒。</p>
      <p v-else class="footnote">{{ loadError ? '星域未能载入 · 点击重试' : loaded ? blocked ? '' : '限时开启 · 探索遗迹，唤醒馈赠' : '正在校准星域坐标，请稍候' }}</p>
    </section>
  </div>
</template>

<style scoped>
.event-entry { position: absolute; inset: 0; overflow-y: auto; padding: max(58px, calc(env(safe-area-inset-top) + 46px)) 0 18px; display: grid; place-items: center; color: #f2e6ce; font-family: Inter, 'Segoe UI', 'Microsoft YaHei', sans-serif; }
.veil { position: fixed; inset: 0; background: #070510a8; backdrop-filter: blur(5px); }
.pool-balance { display: flex; align-items: center; justify-content: center; flex-wrap: wrap; gap: 4px 14px; margin: 18px 0 0; padding: 9px 0; border-block: 1px solid #c59a552b; background: linear-gradient(90deg, transparent, #c5944310, transparent); color: #d3bb94; font-size: 12px; letter-spacing: .12em; }
.pool-balance strong { font: 600 23px/1.25 Georgia, serif; font-variant-numeric: tabular-nums; letter-spacing: .02em; color: #ffe0a0; text-shadow: 0 0 16px #ffc35445; overflow-wrap: anywhere; }
.usage-summary { display: grid; grid-template-columns: repeat(2, 1fr); gap: 7px; margin-top: 15px; padding: 10px 0; border-block: 1px solid #c59a552b; color: #d8c3a0; } .usage-summary div { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; padding: 5px 10px; background: #c5944309; } .usage-summary span { font-size: 11px; letter-spacing: .06em; } .usage-summary strong { color: #f6d795; font-variant-numeric: tabular-nums; font-weight: 600; } .usage-summary .usage-note { grid-column: span 2; padding-block: 2px; background: transparent; color: #a99a88; } .usage-summary .usage-note strong { color: #d3b981; font-size: 12px; } .eligibility { margin-top: 16px; color: #d9cdbf; font-size: 12px; line-height: 1.65; text-align: left; }
.eligibility header, .eligibility li { display: flex; justify-content: space-between; gap: 12px; }
.eligibility header { color: #edd2a4; font-size: 13px; letter-spacing: .06em; }
.eligibility ul { margin: 6px 0 0; padding: 0; max-height: min(18vh, 132px); overflow: auto; }
.eligibility li { padding: 3px 0; }
.eligibility li span:last-child { flex: none; color: #edcc8d; }
.eligibility li span.unmet, .eligibility p { color: #efad99; }
.eligibility p { margin: 6px 0 0; }
.eligibility button { color: #f0d195; margin-left: 8px; text-decoration: underline; }
.footnote:empty { display: none; }
@media (max-height: 770px) { .invite .sigil { margin: 12px auto 6px; transform: scale(.8); } .invite .divider { margin: 9px auto; } .invite .entry-actions { margin-top: 13px; } }
.entry-actions { display: grid; grid-template-columns: 26% 1fr; gap: 12px; margin-top: 22px; }
.exit-button { color: #dec7a1; border: 1px solid #bc986470; background: #21192980; border-radius: 3px; font-size: 14px; letter-spacing: .08em; cursor: pointer; }
.exit-button:hover { border-color: #e5c58b; color: #ffe0a0; background: #342733; }
.invite { position: relative; z-index: 1; width: min(440px, calc(100vw - 34px)); padding: 30px 40px 26px; text-align: center; border: 1px solid #bc98644d; border-radius: 6px; background: linear-gradient(153deg, #130f1bdc, #100d18e8 64%, #18111ce8); box-shadow: 0 20px 90px #04030c8c, inset 0 1px #f1d9a418; backdrop-filter: blur(14px); }
.invite::before, .invite::after { content: ''; position: absolute; width: 26px; height: 26px; border-color: #d1aa6a; border-style: solid; opacity: .74; }
.invite::before { top: 8px; left: 8px; border-width: 1px 0 0 1px; }
.invite::after { right: 8px; bottom: 8px; border-width: 0 1px 1px 0; }
.invite-top { display: flex; justify-content: center; align-items: center; gap: 9px; color: #d2b780; font-size: 11px; letter-spacing: .16em; }
.signal { width: 6px; height: 6px; border-radius: 50%; background: #e9b95e; box-shadow: 0 0 12px #e8a349; animation: pulse 2.8s ease-in-out infinite; }
.sigil { position: relative; width: 78px; height: 78px; margin: 23px auto 15px; display: grid; place-items: center; border: 1px solid #c39b5c78; border-radius: 50%; color: #f0cb82; box-shadow: 0 0 25px #cb95411c, inset 0 0 20px #cb95411c; }
.sigil::before, .sigil::after, .sigil span { content: ''; position: absolute; border: 1px solid #be9a6570; transform: rotate(45deg); }
.sigil::before { width: 48px; height: 48px; }
.sigil::after { width: 34px; height: 34px; transform: rotate(0); }
.sigil span { width: 58px; height: 58px; border-radius: 50%; border-style: dashed; animation: spin 34s linear infinite; }
.sigil i { font-size: 21px; font-style: normal; text-shadow: 0 0 16px #ffca69; }
.eyebrow { margin: 0 0 8px; color: #b69a6d; font-size: 9px; letter-spacing: .4em; }
h1 { margin: 0; color: #f3e2c0; font-family: 'Ember Ritual', 'Noto Serif SC', 'Songti SC', serif; font-size: 36px; font-weight: 600; letter-spacing: .2em; text-shadow: 0 0 28px #d6a5503b; }
.lead { margin: 12px 0 0; color: #e7dac3; font-size: 14px; letter-spacing: .075em; }
.divider { display: flex; align-items: center; justify-content: center; gap: 12px; margin: 20px auto 14px; color: #c7a36c; font-size: 10px; }
.divider span { width: 58px; height: 1px; background: linear-gradient(90deg, transparent, #ae8956a8); }
.divider span:last-child { transform: rotate(180deg); }
.description { margin: 0; color: #bcb1a5; font-family: 'Ember Ritual', 'Noto Serif SC', 'Songti SC', serif; font-size: 13px; line-height: 1.9; letter-spacing: .045em; }
.enter-button { position: relative; overflow: hidden; display: flex; align-items: center; justify-content: center; gap: 22px; width: 100%; padding: 13px 8px; color: #21190f; border: 1px solid #efcf91; border-radius: 3px; background: linear-gradient(108deg, #e5c58b, #f0d9a8 49%, #d5b479); box-shadow: 0 5px 24px #daa95325; font-size: 14px; font-weight: 650; letter-spacing: .08em; cursor: pointer; transition: transform .2s, box-shadow .2s, filter .2s; }
.button-progress { position: absolute; z-index: 0; inset: auto 0 0; height: 3px; transform-origin: left center; background: linear-gradient(90deg, #966c39, #fff0c3); box-shadow: 0 0 10px #efc475; transition: transform .18s ease; }
.enter-button > span, .enter-button > b { position: relative; z-index: 1; }
.enter-button small { display: block; margin-top: 3px; font-size: 12px; font-weight: 500; letter-spacing: .02em; overflow-wrap: anywhere; }
.enter-button:disabled { color: #5b4930; border-color: #b89d73a0; background: linear-gradient(108deg, #a58655, #baa275 49%, #9a7d50); box-shadow: none; filter: saturate(.7); }
.enter-button:disabled > span, .enter-button:disabled > b { opacity: .78; }
.enter-button b { font-size: 17px; font-weight: 400; }
.enter-button:hover:not(:disabled) { transform: translateY(-1px); box-shadow: 0 8px 29px #e5ae524d; filter: brightness(1.07); }
.enter-button:disabled { opacity: .8; cursor: not-allowed; }
.enter-button:focus-visible, .exit-button:focus-visible { outline: 2px solid #f1cc7d; outline-offset: 4px; }
.footnote { margin: 15px 0 0; color: #a79a88; font-size: 10px; letter-spacing: .1em; }
h1, .description { overflow-wrap: anywhere; }
.description { max-height: 20vh; overflow-y: auto; white-space: pre-line; }
@keyframes spin { to { transform: rotate(405deg); } }
@keyframes pulse { 50% { opacity: .46; } }
@media (max-width: 600px) { .enter-button { gap: 8px; } .invite { padding: 24px 23px 22px; } h1 { font-size: 31px; } .lead { font-size: 12px; } }
@media (prefers-reduced-motion: reduce) { *, *::before, *::after { animation-duration: .01ms !important; animation-iteration-count: 1 !important; transition-duration: .01ms !important; } }
</style>
