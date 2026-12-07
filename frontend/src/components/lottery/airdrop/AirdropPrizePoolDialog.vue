<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import ItemDetailsTabs from '@/components/user/ItemDetailsTabs.vue'
import { pointsAssetURL } from '@/api/pointsShop'
import { activeAirdrops, type AirdropPoolPrize, type AirdropRun } from '@/api/airdrop'
import type { LotteryClient } from '@/api/lotteryClient'
import { useAirdropPageLock } from './useAirdropPageLock'

const props = defineProps<{ run: AirdropRun; client: LotteryClient; preview?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const panel = ref<HTMLElement>()
const previous = document.activeElement as HTMLElement | null
const prizes = ref<AirdropPoolPrize[] | undefined>(props.run.prize_pool)
const selectedID = ref<number>()
const selected = computed(() => prizes.value?.find(prize => prize.item_id === selectedID.value) || prizes.value?.[0])
const failedCovers = ref(new Set<number>())
const loading = ref(false), error = ref('')
useAirdropPageLock(computed(() => true))
watch(() => props.run.prize_pool, pool => { prizes.value = pool })
let stopped = false
async function refresh() {
  if (props.preview || loading.value) return
  loading.value = true; error.value = ''
  try {
    const state = await activeAirdrops(props.client)
    if (stopped) return
    const run = state.airdrops.find(run => run.id === props.run.id)
    if (!run) { prizes.value = undefined; error.value = '本场空投已结束或暂不可查看'; return }
    prizes.value = run.prize_pool
  } catch {
    if (!stopped) error.value = '物资清单刷新失败，下面可能是上次的数量，请重试'
  } finally { if (!stopped) loading.value = false }
}
function trapTab(event: KeyboardEvent) {
  const buttons = panel.value?.querySelectorAll<HTMLElement>('button:not(:disabled):not([tabindex="-1"]), [tabindex="0"]')
  if (!buttons?.length) return
  const first = buttons[0]!, last = buttons[buttons.length - 1]!
  if (event.shiftKey && (document.activeElement === first || document.activeElement === panel.value)) { event.preventDefault(); last.focus() }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
}
function keydown(event: KeyboardEvent) {
  if (event.key === 'Escape') { event.stopImmediatePropagation(); emit('close') }
  if (event.key === 'Tab') trapTab(event)
}
onMounted(async () => { void refresh(); document.addEventListener('keydown', keydown, true); await nextTick(); panel.value?.focus() })
onBeforeUnmount(() => { stopped = true; document.removeEventListener('keydown', keydown, true); previous?.focus() })
</script>

<template>
  <Teleport to="body">
    <div class="battle-overlay pool-overlay" @click.self="emit('close')">
      <section ref="panel" class="battle-panel pool-panel" role="dialog" aria-modal="true" aria-label="本场空投物资清单" tabindex="-1" data-testid="airdrop-prize-pool">
        <div class="battle-topline"><span class="battle-signal"><i /> 补给清单 / 已接通</span><span>TF // SUPPLY MANIFEST</span></div>
        <div class="battle-content pool-content">
          <div class="battle-eyebrow">空投行动 · 物资档案</div>
          <h2>本场空投物资清单</h2>
          <p class="battle-subtitle">{{ run.name }}{{ preview ? ' · 预览' : '' }}</p>
          <div class="pool-status"><span>物资种类 / {{ prizes?.length || 0 }}</span><span>点击查看详情</span></div>
          <p v-if="loading" role="status" class="pool-note">正在更新剩余数量…</p>
          <p v-if="error" role="alert" class="battle-error">{{ error }}</p>
          <ul v-if="prizes?.length" class="pool-grid" aria-label="本场空投物资">
            <li v-for="prize in prizes" :key="prize.item_id" data-testid="airdrop-pool-prize">
              <button type="button" class="pool-cell" :class="{ 'pool-cell-selected': selected?.item_id === prize.item_id, 'pool-cell-exhausted': prize.remaining_quantity === 0 }" :aria-pressed="selected?.item_id === prize.item_id" :aria-label="`查看${prize.name}详情`" @click="selectedID = prize.item_id">
                <span class="pool-cover">
                  <img v-if="prize.cover_asset && !failedCovers.has(prize.item_id)" :src="pointsAssetURL(prize.cover_asset)" :alt="prize.name" @error="failedCovers.add(prize.item_id)" />
                  <svg v-else viewBox="0 0 64 64" fill="none" aria-hidden="true"><path d="M9 21h46v33H9zM6 13h52v10H6zM25 13v41M39 13v41M9 39h46" stroke="currentColor" stroke-width="2"/><path d="M29 30h6v8h-6z" fill="currentColor" /></svg>
                  <span class="pool-unit">×{{ prize.quantity }}</span>
                  <span v-if="prize.remaining_quantity === 0" class="pool-sold-out">补给已耗尽</span>
                </span>
                <span class="pool-name">{{ prize.name }}</span>
                <span class="pool-stock">{{ prize.remaining_quantity == null ? '数量不限' : `剩余 ${prize.remaining_quantity.toLocaleString()} 件` }}</span>
              </button>
            </li>
          </ul>
          <p v-else-if="!loading && !error" class="pool-note">物资清单暂不可用</p>
          <section v-if="selected" class="pool-details" aria-label="道具详情" data-testid="airdrop-pool-details">
            <div class="pool-details-title"><h3>{{ selected.name }}</h3><span>每次中奖获得 {{ selected.quantity }} 件</span></div>
            <p v-if="selected.total_quantity != null" class="pool-note">本场共 {{ selected.total_quantity.toLocaleString() }} 件 · {{ selected.remaining_quantity === 0 ? '补给已耗尽' : `剩余 ${(selected.remaining_quantity || 0).toLocaleString()} 件` }}</p>
            <ItemDetailsTabs v-if="selected.use_mode || selected.effect || selected.description" :key="selected.item_id" :item="{ ...selected, description: selected.description || '' }" class="pool-item-details" />
            <p v-else class="pool-note">道具详情暂不可用</p>
          </section>
          <p class="pool-note pool-footnote">{{ preview ? '仅预览，不会搜寻或发放奖品。' : '剩余数量为本场共用，其他用户中奖后也会减少。' }}</p>
          <div class="pool-actions"><button v-if="!preview" type="button" class="battle-pool" data-testid="airdrop-pool-refresh" :disabled="loading" @click="refresh">刷新数量</button><button type="button" class="battle-enter" data-testid="airdrop-pool-back" @click="emit('close')">返回空投</button></div>
        </div>
        <div class="battle-bottomline"><span>资源由 TOKENFREE 提供</span><span>物资清单 / 仅供查阅</span></div>
      </section>
    </div>
  </Teleport>
</template>

<style src="./battleDialog.css" scoped></style>
<style scoped>
.pool-overlay{z-index:2700}.pool-panel{width:min(100%,680px);outline:none}.pool-content{padding:26px 28px;text-align:left}.pool-content>.battle-eyebrow,.pool-content>h2,.pool-content>.battle-subtitle{text-align:center}.pool-status{display:flex;justify-content:space-between;gap:12px;margin:25px 0 12px;padding-bottom:10px;border-bottom:1px solid #8c9d5940;font-size:10px;letter-spacing:1px;color:#a5af89}.pool-grid{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:10px;max-height:35dvh;overflow-y:auto;padding:3px;list-style:none}.pool-cell{display:flex;flex-direction:column;align-items:stretch;width:100%;height:100%;padding:9px;border:1px solid #697b494d;background:linear-gradient(145deg,#303a272b,#09120c80);text-align:left;transition:border-color .15s,background .15s}.pool-cell-selected{border-color:#c4c48c;background:#8c9d591a}.pool-cell:focus-visible{outline:2px solid #f2e7a9;outline-offset:1px}.pool-cover{position:relative;display:grid;place-items:center;aspect-ratio:1;margin-bottom:9px;background:linear-gradient(90deg,#8c9d5910 1px,transparent 1px),linear-gradient(#8c9d5910 1px,transparent 1px),radial-gradient(#8c9d591c,transparent 75%);background-size:18px 18px,18px 18px,auto}.pool-cover img,.pool-cover svg{width:82%;height:82%;object-fit:contain;filter:drop-shadow(0 5px 8px #0006)}.pool-cover svg{color:#91a36e;padding:13px}.pool-unit{position:absolute;right:0;bottom:0;padding:1px 5px;background:#0b140dbf;color:#dce3bd;font:12px monospace}.pool-name{font-size:12px;font-weight:700;color:#e0e3cb;overflow-wrap:anywhere}.pool-stock{margin-top:4px;font-size:10px;color:#a3b083}.pool-cell-exhausted .pool-cover img,.pool-cell-exhausted .pool-cover svg{opacity:.4;filter:grayscale(1)}.pool-sold-out{position:absolute;padding:4px 10px;border:1px solid #bba47e80;background:#192017eb;color:#c9b38d;font-size:11px;transform:rotate(-9deg)}.pool-details{margin-top:17px;padding:15px;border:1px solid #8c9d5940;background:#070e0990;min-height:170px}.pool-details-title{display:flex;align-items:baseline;justify-content:space-between;gap:12px}.pool-details-title h3{color:#e1e5ca;font-size:15px;font-weight:700;overflow-wrap:anywhere}.pool-details-title span{flex-shrink:0;color:#a4b080;font-size:10px}.pool-note{margin:8px 0;color:#9da98b;font-size:11px;line-height:1.7}.pool-footnote{margin-top:16px}.pool-actions{display:flex;align-items:center;gap:12px;margin-top:14px}.pool-actions button{flex:1;margin:0;font-size:12px;padding:11px;letter-spacing:2px}.pool-item-details{margin-top:12px;border-color:#8c9d5940;border-radius:0}.pool-item-details :deep([role=tablist]){border-color:#8c9d5940}.pool-item-details :deep([role=tab]){color:#a6b28c;background:transparent;padding:9px;font-size:11px}.pool-item-details :deep([aria-selected=true]){color:#e0e5c5;background:#8c9d591c}.pool-item-details :deep([role=tabpanel]){max-height:23dvh;padding:12px}.pool-item-details :deep(p),.pool-item-details :deep(dt){color:#9ea98b}.pool-item-details :deep(dd){color:#d5dec0}.pool-item-details :deep(dl){font-size:12px}.pool-item-details :deep([role=tabpanel]):focus-visible{outline:1px solid #c4c48c;outline-offset:-1px}
.pool-panel{--pool-row-height:176px;--pool-grid-gap:10px;scrollbar-color:#7f8d59 #101810;scrollbar-width:thin}
.pool-panel .pool-grid{grid-auto-rows:var(--pool-row-height);gap:var(--pool-grid-gap);max-height:calc(var(--pool-row-height) * 2 + var(--pool-grid-gap) + 6px);overscroll-behavior:contain;scrollbar-gutter:stable}
.pool-panel .pool-cover{align-self:center;flex-shrink:0;width:96px;height:96px;max-width:100%;aspect-ratio:auto}
.pool-panel .pool-name{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;height:32px;line-height:16px;overflow:hidden}
.pool-panel .pool-stock{height:14px;line-height:14px}
.pool-panel .pool-item-details,.pool-panel .pool-item-details :deep([role=tablist]){border-color:#8c9d5940}
.pool-panel .pool-item-details :deep([role=tabpanel]){height:220px;max-height:none;overflow-y:auto;overscroll-behavior:contain;scrollbar-gutter:stable}
.pool-panel .pool-grid,.pool-panel :deep([role=tabpanel]){scrollbar-color:#7f8d59 #101810;scrollbar-width:thin}
.pool-panel::-webkit-scrollbar,.pool-grid::-webkit-scrollbar,.pool-panel :deep([role=tabpanel]::-webkit-scrollbar){width:7px;height:7px}
.pool-panel::-webkit-scrollbar-track,.pool-grid::-webkit-scrollbar-track,.pool-panel :deep([role=tabpanel]::-webkit-scrollbar-track){background:#101810}
.pool-panel::-webkit-scrollbar-thumb,.pool-grid::-webkit-scrollbar-thumb,.pool-panel :deep([role=tabpanel]::-webkit-scrollbar-thumb){border:1px solid #101810;border-radius:3px;background:#7f8d59}
.pool-panel::-webkit-scrollbar-thumb:hover,.pool-grid::-webkit-scrollbar-thumb:hover,.pool-panel :deep([role=tabpanel]::-webkit-scrollbar-thumb:hover){background:#b4bd82}
@media(max-width:540px){.pool-content{padding:22px 18px}.pool-panel{--pool-row-height:158px;--pool-grid-gap:7px}.pool-grid{grid-template-columns:repeat(3,minmax(0,1fr))}.pool-cell{padding:7px}.pool-panel .pool-cover{width:80px;height:80px}.pool-details-title{flex-wrap:wrap;gap:4px}.pool-details{padding:12px}.pool-status{font-size:9px;letter-spacing:0}}@media(prefers-reduced-motion:reduce){.pool-cell{transition:none}}
</style>
