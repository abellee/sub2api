<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useAirdropPageLock } from './useAirdropPageLock'
const props = defineProps<{ show: boolean; title: string; message: string; confirmText: string; busy?: boolean; error?: string; showDontAskAgain?: boolean }>()
const dontAskAgain = defineModel<boolean>('dontAskAgain', { default: false })
const emit = defineEmits<{ confirm: []; cancel: [] }>()
const panel = ref<HTMLElement>()
useAirdropPageLock(computed(() => props.show))
let previous: HTMLElement | null = null
watch(() => props.show, async show => {
  if (show) { previous = document.activeElement as HTMLElement; await nextTick(); panel.value?.querySelector<HTMLButtonElement>('button')?.focus() }
  else previous?.focus()
})
function keydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && !props.busy) { event.stopPropagation(); emit('cancel') }
  if (event.key !== 'Tab') return
  const buttons = panel.value?.querySelectorAll<HTMLElement>('button:not(:disabled),input:not(:disabled)')
  if (!buttons?.length) return
  const first = buttons[0]!, last = buttons[buttons.length - 1]!
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus() }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
}
onBeforeUnmount(() => { if (props.show) previous?.focus() })
</script>
<template>
  <Teleport to="body">
    <div v-if="show" class="battle-overlay battle-confirm" @keydown="keydown">
      <section ref="panel" class="battle-panel" role="alertdialog" aria-modal="true" :aria-label="title">
        <div class="battle-topline"><span class="battle-signal"><i /> 战术通讯 / 行动确认</span><span>TF // CONFIRM</span></div>
        <div class="battle-content">
          <div class="battle-eyebrow">等待确认指令</div>
          <h2>{{ title }}</h2>
          <p class="battle-confirm-message">{{ message }}</p>
          <label v-if="showDontAskAgain" class="battle-confirm-preference"><input v-model="dontAskAgain" type="checkbox" />以后不再自动提示</label>
          <p v-if="error" class="battle-error" role="alert">{{ error }}</p>
          <div class="battle-actions"><button type="button" class="battle-decline" :disabled="busy" @click="emit('cancel')">取消</button><button type="button" class="battle-enter" :disabled="busy" @click="emit('confirm')">{{ busy ? '正在确认…' : confirmText }}</button></div>
        </div>
        <div class="battle-bottomline"><span>资源由 TOKENFREE 提供</span><span>等待行动指令</span></div>
      </section>
    </div>
  </Teleport>
</template>
<style src="./battleDialog.css" scoped></style>
<style scoped>
.battle-confirm-preference{display:flex;align-items:center;gap:9px;margin-top:18px;text-align:left;font-size:13px;color:#c1caaa}.battle-confirm-preference input{accent-color:#bdc48d;width:16px;height:16px}
.battle-confirm{z-index:2800}.battle-confirm .battle-panel{max-width:480px}.battle-confirm h2{font-size:25px}.battle-confirm-message{margin:24px 0 0;line-height:1.9;color:#c1caaa;font-size:14px;text-align:left}
</style>
