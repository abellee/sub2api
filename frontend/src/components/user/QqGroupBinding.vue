<template>
  <button
    type="button"
    class="qq-member-button"
    :class="{ 'is-bound': bound }"
    :title="statusLabel"
    :aria-label="`${statusLabel} · ${t('common.qqGroupBinding.title')}`"
    aria-haspopup="dialog"
    :aria-expanded="show"
    @click="open"
  >
    <img :src="bound ? activeIcon : inactiveIcon" alt="" aria-hidden="true" />
  </button>
  <BaseDialog :show="show" :title="t('common.qqGroupBinding.title')" width="narrow" :close-on-click-outside="true" @close="show = false">
    <div class="key-dialog qq-binding">
      <div class="qq-binding-status" :class="{ 'is-bound': bound }">
        <span class="qq-binding-icon"><img :src="bound ? activeIcon : inactiveIcon" alt="" /></span>
        <div><strong>{{ statusLabel }}</strong><p>{{ t('common.qqGroupBinding.description') }}</p></div>
      </div>
      <div class="qq-binding-code-row" :aria-busy="loading">
        <div class="qq-binding-code">
          <span>{{ t('common.qqGroupBinding.title') }}</span>
          <strong :aria-label="t('common.qqGroupBinding.hidden')">•••• •••• ••••</strong>
        </div>
        <button type="button" class="btn key-dialog-button key-dialog-primary" :disabled="!bindingCode || loading" @click="copyCode"><Icon name="copy" size="sm" />{{ t('common.copy') }}</button>
      </div>
      <p class="qq-binding-hint" role="status">{{ loading ? t('common.loading') : bindingCode ? t('common.qqGroupBinding.hiddenHint') : t('common.qqGroupBinding.unavailable') }}</p>
      <div class="qq-binding-footer">
        <span>{{ t('common.qqGroupBinding.resetHint') }}</span>
        <button type="button" class="btn key-dialog-button key-dialog-cancel" :disabled="!bindingCode || loading" @click="emit('reset')"><Icon name="refresh" size="sm" />{{ t('common.reset') }}</button>
      </div>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import activeIcon from '@/assets/icons/qq-member-active.svg'
import inactiveIcon from '@/assets/icons/qq-member-inactive.svg'
import '@/styles/key-dialog.css'

// The caller supplies verified membership and codes when the binding API is connected.
const props = withDefaults(defineProps<{ bound?: boolean; bindingCode?: string; loading?: boolean }>(), {
  bound: false,
  bindingCode: '',
  loading: false,
})
const emit = defineEmits<{ opened: []; reset: [] }>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const show = ref(false)
const statusLabel = computed(() => props.bound ? t('common.qqGroupBinding.bound') : t('common.qqGroupBinding.unbound'))

function open() {
  show.value = true
  emit('opened')
}

async function copyCode() {
  if (!props.bindingCode || props.loading) return
  await copyToClipboard(props.bindingCode, t('common.qqGroupBinding.copied'))
}
</script>

<style scoped>
.qq-member-button{display:inline-grid;place-items:center;flex-shrink:0;width:24px;height:24px;padding:2px;border:0;border-radius:7px;background:transparent;cursor:pointer;transition:background .15s}
.qq-member-button:hover{background:#949dae1a}.qq-member-button.is-bound:hover{background:#1e45d81a}
.qq-member-button:focus-visible{outline:2px solid #8796db;outline-offset:2px}
.qq-member-button img{width:20px;height:20px}.qq-member-button.is-bound img{filter:drop-shadow(0 1px 3px #1e45d826)}
.qq-binding{color:var(--key-form-ink);font-size:13px}
.qq-binding-status{display:flex;align-items:center;gap:14px;margin:4px 0 22px}
.qq-binding-icon{display:grid;place-items:center;flex-shrink:0;width:48px;height:48px;border-radius:14px;background:var(--key-form-field)}
.qq-binding-icon img{width:32px;height:32px}.is-bound .qq-binding-icon{background:var(--key-form-haze)}
.qq-binding-status strong{font-size:14px;font-weight:500}.qq-binding-status.is-bound strong{color:var(--tf-console-active-ink,#536eff)}
.qq-binding-status p,.qq-binding-hint,.qq-binding-footer>span{font-size:12px;line-height:1.8;color:var(--key-form-muted)}
.qq-binding-status p{margin:4px 0 0}
.qq-binding-code-row{display:flex;align-items:center;justify-content:space-between;gap:16px;padding:18px;border:1px solid var(--key-form-line);border-radius:14px;background:var(--key-form-field)}
.qq-binding-code{min-width:0}.qq-binding-code>span{display:block;margin-bottom:6px;font-size:12px;color:var(--key-form-muted)}
.qq-binding-code>strong{display:block;font-size:18px;font-weight:500;letter-spacing:2px;white-space:nowrap}
.qq-binding-code-row .btn,.qq-binding-footer .btn{display:inline-flex;align-items:center;justify-content:center;gap:6px;flex-shrink:0}
.qq-binding-hint{margin:10px 0 22px}
.qq-binding-footer{display:flex;align-items:center;justify-content:space-between;gap:16px;padding-top:16px;border-top:1px solid var(--key-form-line)}
@media(max-width:380px){.qq-binding-code-row{gap:8px;padding:12px}.qq-binding-code>strong{font-size:15px;letter-spacing:1px}}
</style>
