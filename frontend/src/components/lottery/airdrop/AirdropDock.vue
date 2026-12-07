<script setup lang="ts">
import { formatAirdropCountdown } from './countdown'
import AirdropLoadProgress from './AirdropLoadProgress.vue'
withDefaults(defineProps<{ name: string; remaining: number; progress?: number; failed?: boolean; busy?: boolean; entryCost?: string; error?: string }>(), { progress: 0 })
defineEmits<{ open: []; close: []; retry: []; enter: []; prizePool: [] }>()
</script>
<template>
  <aside class="airdrop-dock" data-testid="airdrop-dock-panel" :aria-label="name + '空投入口'">
    <button type="button" class="airdrop-dock-close" :disabled="busy" aria-label="关闭本次空投入口" @click="$emit('close')">×</button>
    <button type="button" class="airdrop-dock-open" :disabled="busy" data-testid="airdrop-dock" :aria-label="`重新打开${name}入场邀请`" @click="$emit('open')">
      <span class="airdrop-dock-signal">◈ 空投通讯 / {{ name }}</span>
      <span>距离空投区关闭</span>
      <strong role="timer" :aria-label="`剩余 ${remaining} 秒`">{{ formatAirdropCountdown(remaining) }}</strong>
      <span class="airdrop-dock-action">点击展开入场邀请 ↗</span>
    </button>
    <p class="airdrop-dock-cost">本次进入：{{ entryCost || '免费' }}</p>
    <button type="button" class="airdrop-dock-quick" :disabled="busy || progress < 100 || failed || remaining <= 0" @click="$emit('enter')"><span>{{ busy ? '正在进入…' : '快速进入' }}</span><span class="airdrop-dock-quick-cost">{{ entryCost === '免费进入，仅可查看' ? entryCost : entryCost && entryCost !== '免费' ? `消耗 ${entryCost}` : '免费入场' }}</span></button>
    <button type="button" class="airdrop-dock-pool" :disabled="busy" @click="$emit('prizePool')">查看本场空投物资清单</button>
    <p v-if="error" role="alert" class="airdrop-dock-error">{{ error }}</p>
    <AirdropLoadProgress :progress="progress" :failed="failed" @retry="$emit('retry')" />
  </aside>
</template>
<style scoped>
@font-face{font-family:BlackOpsOne;src:url('/tokenfree/fonts/BlackOpsOne-Regular.ttf') format('truetype');font-display:swap}
.airdrop-dock-pool{width:100%;margin-top:8px;padding:8px;border:1px solid #8c9d5940;color:#c1caaa;font-size:12px}.airdrop-dock-pool:disabled{opacity:.4}
.airdrop-dock-quick-cost{display:block;margin-top:5px;font-size:12px;line-height:1.5;letter-spacing:0;overflow-wrap:anywhere}
.airdrop-dock{position:relative;width:min(290px,calc(100vw - 40px));padding:18px 22px 5px;border:1px solid #8b9b5e;background:linear-gradient(130deg,#293322,#0c160f);color:#b7c395;box-shadow:0 10px 35px #0006;text-align:left;font-size:12px;clip-path:polygon(10px 0,100% 0,100% calc(100% - 10px),calc(100% - 10px) 100%,0 100%,0 10px)}
.airdrop-dock-cost{font-size:10px;margin:10px 0;color:#a8b78a}.airdrop-dock-quick{width:100%;padding:9px;background:#bcc98b;color:#192313;font-weight:bold;letter-spacing:2px}.airdrop-dock-quick:disabled{opacity:.4;cursor:wait}.airdrop-dock-error{font-size:11px;color:#ebbd94}
.airdrop-dock-open{display:flex;flex-direction:column;align-items:flex-start;gap:8px;width:100%;text-align:left}.airdrop-dock-close{position:absolute;right:7px;top:5px;padding:2px 6px;z-index:1;color:#bac8a0;font-size:23px;line-height:1}.airdrop-dock-signal{max-width:calc(100% - 16px);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:#8f9f73;font-size:10px;letter-spacing:1px}.airdrop-dock strong{font:30px BlackOpsOne,monospace;color:#e0e5bc;letter-spacing:3px;font-variant-numeric:tabular-nums}.airdrop-dock-action{font-size:10px;color:#91a471}.airdrop-dock:hover{border-color:#d4df9e}.airdrop-dock button:focus-visible{outline:3px solid #e3e9ad;outline-offset:3px}
</style>
