<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Icon } from '@/components/icons'

defineProps<{ state: 'waiting' | 'complete' | 'unconfirmed' | 'manual'; preview?: boolean }>()
defineEmits<{ continue: [] }>()
const { t } = useI18n()
const opening = ref(false)
</script>

<template>
  <section class="result mx-auto w-full max-w-lg px-5 py-10 text-center sm:px-10" aria-live="polite">
    <div class="flex items-center justify-center gap-3" aria-hidden="true">
      <img src="/tokenfree/logo.svg" width="52" height="52" alt="" />
      <span class="bridge"></span>
      <span class="result-icon" :class="{ 'animate-pulse': state === 'waiting' }">
        <Icon :name="state === 'complete' ? 'check' : 'clock'" size="lg" />
      </span>
      <span class="bridge"></span>
      <Icon name="mcp" size="xl" />
    </div>
    <p class="mt-7 text-xs font-semibold tracking-wide text-primary-600 dark:text-primary-300">TokenFree MCP · Codex</p>
    <p v-if="preview" class="mt-2 text-xs text-amber-600">{{ t('mcp.demo') }}</p>
    <h1 class="mt-3 text-2xl font-semibold">{{ t('mcp.exchange.' + state) }}</h1>
    <p class="mx-auto mt-3 max-w-sm text-sm leading-6 text-gray-500 dark:text-gray-400">{{ t('mcp.exchange.' + state + 'Hint') }}</p>
    <div v-if="state !== 'waiting'" class="mt-7 flex flex-col items-stretch justify-center gap-3 sm:flex-row">
      <button v-if="state === 'manual'" type="button" class="btn btn-primary" data-testid="continue-codex" @click="$emit('continue')">
        {{ t('mcp.exchange.continue') }}
      </button>
      <a v-else href="codex://" class="btn btn-primary" data-testid="open-codex" @click="opening = true">
        {{ t('mcp.openCodex') }}<Icon name="externalLink" size="sm" />
      </a>
      <RouterLink to="/settings/mcp?tab=grants" class="btn btn-secondary">{{ t('mcp.tabGrants') }}</RouterLink>
    </div>
    <p v-if="opening" class="mt-4 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('mcp.openCodexHint') }}</p>
  </section>
</template>

<style scoped>
.result {
  border-radius: 24px;
  border: 1px solid var(--tf-console-line);
  box-shadow: var(--tf-console-card-shadow);
  background: radial-gradient(ellipse at 50% 0%, rgb(106 125 255 / 12%), transparent 64%), var(--tf-console-surface);
}
.result-icon {
  display: grid;
  place-items: center;
  width: 42px;
  height: 42px;
  border-radius: 50%;
  color: var(--tf-console-active-ink);
  background: var(--tf-console-active-bg);
  box-shadow: 0 0 0 7px var(--tf-console-hover);
}
.bridge { width: 38px; border-top: 2px dotted var(--tf-console-active-ink); }
</style>
