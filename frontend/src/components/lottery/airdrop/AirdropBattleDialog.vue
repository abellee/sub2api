<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { entryCostText, type AirdropEntryCost } from '@/api/airdrop'
import type { ItemGrant } from '@/api/inventory'
import { formatAirdropCountdown } from './countdown'
import AirdropMusicButton from './AirdropMusicButton.vue'
import AirdropLoadProgress from './AirdropLoadProgress.vue'
import PointsAssetPreview from '@/components/user/PointsAssetPreview.vue'
const props = withDefaults(defineProps<{ mode: 'invite' | 'empty' | 'found'; showPrizePool?: boolean; name?: string; remaining?: number; busy?: boolean; error?: string; reward?: ItemGrant | null; preview?: boolean; canRetry?: boolean; retryDisabledReason?: string; entryReady?: boolean; loadProgress?: number; loadFailed?: boolean; musicPlaying?: boolean; suspended?: boolean; entryCost?: string; entryCount?: number; retryCost?: AirdropEntryCost }>(), { remaining: 0, entryReady: true })
const emit = defineEmits<{ enter: []; close: []; view: []; retry: []; prizePool: []; music: []; reload: []; arrived: [] }>()
const title = computed(() => props.mode === 'invite' ? '空投区已开放' : props.mode === 'found' ? '找到物资' : '未找到任何物资')
const panel = ref<HTMLElement | null>(null)
const segments = computed(() => formatAirdropCountdown(props.remaining).split(':'))
let arrived = false, entranceFrame = 0
function finishEntrance() { if (!arrived && props.mode === 'invite') { arrived = true; emit('arrived') } }
let previous: HTMLElement | null = null
function keydown(event: KeyboardEvent) {
  if (props.suspended) return
  if (event.key === 'Escape' && !props.busy) emit('close')
  if (event.key !== 'Tab') return
  const buttons = panel.value?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')
  if (!buttons?.length) return
  const first = buttons[0]!, last = buttons[buttons.length - 1]!
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus() }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
}
onMounted(async () => { previous = document.activeElement as HTMLElement; await nextTick(); panel.value?.querySelector<HTMLButtonElement>('button')?.focus(); document.addEventListener('keydown', keydown); if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) entranceFrame = requestAnimationFrame(finishEntrance) })
onBeforeUnmount(() => { cancelAnimationFrame(entranceFrame); document.removeEventListener('keydown', keydown); previous?.focus() })
</script>

<template>
  <div class="battle-overlay" :class="`battle-${mode}`" :data-testid="`airdrop-${mode}-dialog`">
    <section ref="panel" class="battle-panel" @animationend.self="finishEntrance" role="dialog" aria-modal="true" :aria-label="mode === 'invite' ? '空投行动邀请' : title">
      <div class="battle-topline"><AirdropMusicButton v-if="mode === 'invite'" :playing="!!musicPlaying" @toggle="emit('music')" /><span class="battle-signal"><i /> {{ mode === 'invite' ? '战术通讯 / 已接通' : '搜寻报告 / 已回传' }}</span><span>TF // {{ mode === 'invite' ? 'AIR DROP' : mode === 'found' ? 'SUPPLY SECURED' : 'NO SIGNAL' }}</span></div>
      <div class="battle-content">
        <div class="battle-eyebrow">{{ mode === 'invite' ? '补给坐标已确认' : mode === 'found' ? '行动结果 · 物资已回收' : '行动结果 · 未命中' }}</div>
        <h2>{{ title }}</h2>
        <p class="battle-subtitle">{{ mode === 'invite' ? name || '补给行动' : mode === 'found' ? '确认补给清单，准备撤离空投区。' : '箱体搜索完毕，里面空空如也。' }}</p>
        <svg v-if="mode === 'invite'" class="battle-art" viewBox="0 0 420 152" fill="none" aria-hidden="true">
          <defs><pattern id="battle-map-grid" width="21" height="21" patternUnits="userSpaceOnUse"><path d="M21 0H0V21" stroke="currentColor" stroke-opacity=".12" /></pattern></defs>
          <path fill="url(#battle-map-grid)" d="M0 0H420V152H0z" />
          <path d="M8 125L70 104L112 112L167 74L211 88L251 43L290 61L339 28L412 44M0 143L73 126L117 137L172 97L212 110L258 68L293 83L350 50L420 65" stroke="currentColor" opacity=".25" />
          <g transform="translate(210 76)"><circle r="52" stroke="currentColor" stroke-dasharray="3 7" /><circle r="33" stroke="currentColor" opacity=".3" /><circle class="battle-radar-pulse" r="13" stroke="currentColor" /><path d="M-65 0H-30M30 0H65M0-65V-30M0 30V65" stroke="currentColor" /><path d="M-18-4H18V22H-18zM-23-10H23V-4H-23zM-4-10V22M4-10V22" fill="#111a13" stroke="currentColor" /><path d="M-33-34Q0-67 33-34M-33-34L-16-10M33-34L16-10M0-50V-10" stroke="currentColor" /></g>
          <g class="battle-map-marker"><path d="M325 95H350M338 82V108" stroke="currentColor" /><circle cx="338" cy="95" r="18" stroke="currentColor" opacity=".35" /></g>
          <path d="M8 20V8H32M388 8H412V20M412 132V144H388M32 144H8V132" stroke="currentColor" />
        </svg>
        <svg v-else-if="mode === 'empty'" class="battle-art battle-empty-art" viewBox="0 0 420 190" fill="none" aria-label="空补给箱搜寻动画" role="img">
          <ellipse class="battle-dust" cx="210" cy="158" rx="112" ry="10" fill="currentColor" opacity=".07" />
          <path d="M126 84L210 105L294 84V144L210 169L126 144Z" fill="#17201a" stroke="currentColor" stroke-width="2" />
          <path d="M126 84L210 60L294 84L210 109Z" fill="#0a100c" stroke="currentColor" stroke-width="2" />
          <g class="battle-empty-lid"><path d="M126 79L154 33L320 33L294 79Z" fill="#202a20" stroke="currentColor" stroke-width="2" /><path d="M158 43H302L286 67H144" stroke="currentColor" opacity=".35" /><path d="M217 33L193 79M233 33L209 79" stroke="currentColor" /></g>
          <path d="M210 109V169M151 91V151M269 91V151M126 121L210 146L294 121" stroke="currentColor" opacity=".5" />
          <g class="battle-search-sweep"><path d="M93 98H327" stroke="#d7e2b2" stroke-width="2" /><path d="M93 78H327V98H93Z" fill="currentColor" opacity=".08" /></g>
          <g class="battle-empty-reticle"><path d="M75 65V45H95M325 45H345V65M345 144V164H325M95 164H75V144" stroke="currentColor" stroke-width="2" /><path d="M201 117L219 135M219 117L201 135" stroke="#dc9876" stroke-width="3" /></g>
          <path d="M41 174H88M332 174H379" stroke="currentColor" opacity=".4" />
        </svg>
        <div v-else-if="reward" class="battle-supplies" data-testid="airdrop-found-item">
          <div class="battle-supply-art"><span class="battle-supply-grid" /><PointsAssetPreview :asset="reward.general_animation_asset || reward.cover_asset" :animation="!!reward.general_animation_asset" :fallback-asset="reward.cover_asset" /><span class="battle-supply-stamp">SECURED</span></div>
          <div class="battle-supply-name">{{ reward.name }} <span>×{{ reward.quantity }}</span></div>
          <p v-if="reward.description" class="battle-supply-description">{{ reward.description }}</p>
          <div class="battle-supply-receipt"><span>回收状态</span><strong>{{ preview ? '预览物资 · 未实际发放' : '已存入我的道具' }}</strong></div>
        </div>
        <template v-if="mode === 'invite'">
          <div class="battle-timer-caption">距离空投区关闭</div>
          <div class="battle-timer" role="timer" :aria-label="`剩余 ${remaining} 秒`" :class="{ 'battle-urgent': remaining <= 10 }">
            <template v-for="(segment, index) in segments" :key="index"><span v-if="index" class="battle-colon">:</span><span class="battle-time-segment"><span v-for="(digit, position) in segment" :key="position" class="battle-digit-cell"><span :key="`${position}-${digit}`" class="battle-digit">{{ digit }}</span></span></span></template>
          </div>
          <p class="battle-hint">开放期间可以随时进入，关闭后停止开箱。</p>
          <p v-if="entryCost !== '免费进入，仅可查看'" class="battle-note">进入空投区免费，搜寻成功后才扣除相应费用，空箱也计次。</p>
          <p v-else class="battle-note">本期搜寻次数已用完，仍可免费进入空投区查看。</p>
        </template>
        <template v-else-if="mode === 'empty'"><p class="battle-hint">{{ canRetry ? '本次未找到物资，开放期间仍可再次搜寻。' : '本次未找到物资。' }}</p><p class="battle-note">本次开箱没有获得道具。</p></template>
        <p v-if="mode !== 'invite' && retryDisabledReason" role="status" class="battle-error">{{ retryDisabledReason }}</p>
        <p v-if="error" role="alert" class="battle-error">{{ error }}</p>
        <AirdropLoadProgress v-if="mode === 'invite' && loadProgress !== undefined" :progress="loadProgress" :failed="loadFailed" @retry="emit('reload')" />
        <button v-if="showPrizePool" type="button" class="battle-pool" :disabled="busy" @click="emit('prizePool')">查看本场空投物资清单</button>
        <div class="battle-actions">
          <button v-if="mode === 'invite'" type="button" class="battle-enter" :disabled="busy || remaining <= 0 || !entryReady" @click="emit('enter')"><span class="battle-action-label"><span>{{ busy ? '正在确认坐标…' : !entryReady ? '等待场景加载…' : '进入空投区' }}</span><span class="battle-action-cost">{{ entryCost === '免费进入，仅可查看' ? entryCost : entryCost && entryCost !== '免费' ? `消耗 ${entryCost}` : '免费入场' }}</span></span><span aria-hidden="true">↗</span></button>
          <button v-if="mode === 'found' && !preview" type="button" class="battle-enter" :disabled="busy" @click="emit('view')">查看我的道具</button>
          <button v-if="mode !== 'invite' && canRetry" type="button" class="battle-enter" :disabled="busy || !!retryDisabledReason" :title="retryDisabledReason" @click="emit('retry')"><span class="battle-action-label"><span>{{ busy ? '正在准备搜索…' : '继续搜寻' }}</span><span v-if="retryCost && retryCost.kind !== 'none' && retryCost.quantity" class="battle-action-cost">消耗 {{ entryCostText(retryCost) }}</span></span></button>
          <button type="button" :class="mode === 'invite' ? 'battle-decline' : 'battle-enter'" :disabled="busy" @click="emit('close')">{{ mode === 'invite' ? '稍等再进入' : '返回基地' }}</button>
        </div>
      </div>
      <div class="battle-bottomline"><span>资源由 TOKENFREE 提供</span><span>{{ mode === 'invite' ? '等待行动指令' : mode === 'found' ? '回收完毕 / 准备撤离' : '搜索结束 / 未发现物资' }}</span></div>
    </section>
  </div>
</template>

<style src="./battleDialog.css" scoped></style>
