<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Icon } from '@/components/icons'
import { useClipboard } from '@/composables/useClipboard'

const props = defineProps<{ endpoint: string; preview: boolean }>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const instructions = ref<HTMLDetailsElement>()
const launchRequested = ref(false)

const command = computed(() => `codex mcp add tokenfree_mcp --url ${props.endpoint}`)
const prompt = computed(() => t('mcp.codexPrompt', { command: command.value }))
const installLink = computed(() => `codex://new?prompt=${encodeURIComponent(prompt.value)}`)

function showInstructions() {
  launchRequested.value = true
  if (instructions.value) instructions.value.open = true
}
</script>

<template>
  <section class="mx-auto max-w-xl" aria-labelledby="creative-mcp-title">
    <div class="card rounded-3xl px-5 py-6 text-center sm:px-9 sm:pt-8">
      <div class="connection-logos flex h-20 items-center justify-center" aria-hidden="true">
        <div class="logo-tile">
          <img src="/tokenfree/logo.svg" class="h-12 w-12" alt="" />
        </div>
        <div class="flex w-20 items-center">
          <span class="flex-1 border-t-2 border-dotted border-gray-300 dark:border-gray-600"></span>
          <span class="h-2 w-2 rounded-full bg-orange-500 ring-4 ring-orange-500/10"></span>
          <span class="flex-1 border-t-2 border-dotted border-gray-300 dark:border-gray-600"></span>
        </div>
        <div class="logo-tile">
          <svg viewBox="0 0 48 48" width="46" height="46">
            <defs>
              <linearGradient id="mcp-cloud" x2="0" y2="1">
                <stop stop-color="#57c7ff" /><stop offset="1" stop-color="#1750e8" />
              </linearGradient>
            </defs>
            <path fill="url(#mcp-cloud)" d="M14 40a12 12 0 0 1-5-23 16 16 0 0 1 30 1 11.5 11.5 0 0 1-4 22Z" />
            <path d="m15 20 6 6-6 6m11 0h7" stroke="white" stroke-width="3.4" stroke-linecap="round" stroke-linejoin="round" fill="none" />
          </svg>
        </div>
      </div>
      <h2 id="creative-mcp-title" class="mt-5 text-xl font-bold tracking-tight sm:text-2xl">
        {{ t('mcp.creativeConnect') }}
      </h2>
      <p class="mt-2 text-sm text-gray-600 dark:text-gray-400">{{ t('mcp.mediaInfo') }}</p>
      <a
        data-testid="install-codex"
        :href="preview ? undefined : installLink"
        :aria-disabled="preview || undefined"
        class="mt-6 flex min-h-12 items-center justify-center gap-2 rounded-xl bg-gray-900 px-4 py-3 font-semibold text-white transition hover:bg-gray-800 dark:bg-gray-100 dark:text-gray-900 dark:hover:bg-white"
        :class="{ 'pointer-events-none opacity-50': preview }"
        @click="showInstructions"
      >
        {{ t('mcp.installCodex') }}
        <Icon name="externalLink" size="sm" />
      </a>
      <p class="mt-3 text-sm text-gray-600 dark:text-gray-400" role="status">
        {{ preview ? t('mcp.installPreview') : launchRequested ? t('mcp.codexFallback') : t('mcp.codexSteps') }}
      </p>
      <details ref="instructions" class="mt-4 text-left text-sm">
        <summary class="mx-auto w-fit cursor-pointer text-gray-600 dark:text-gray-300">
          {{ t('mcp.showPrompt') }}
        </summary>
        <p class="install-text" data-testid="codex-prompt">{{ prompt }}</p>
        <button type="button" class="btn btn-ghost btn-sm" data-testid="copy-prompt" :disabled="preview" @click="copyToClipboard(prompt)">
          <Icon name="copy" size="sm" />{{ t('mcp.copyPrompt') }}
        </button>
      </details>

      <div class="mt-6 border-t border-gray-200 pt-5 text-left dark:border-dark-700">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="text-sm font-semibold">{{ t('mcp.manualInstall') }}</h3>
          <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('mcp.runInTerminal') }}</span>
        </div>
        <code class="install-text" data-testid="codex-command">{{ command }}</code>
        <div class="-mx-2 flex flex-wrap justify-between gap-1">
          <button type="button" class="btn btn-ghost btn-sm" data-testid="copy-command" :disabled="preview" @click="copyToClipboard(command)">
            <Icon name="copy" size="sm" />{{ t('mcp.copyCommand') }}
          </button>
          <button type="button" class="btn btn-ghost btn-sm" data-testid="copy-media" @click="copyToClipboard(endpoint)">
            <Icon name="copy" size="sm" />{{ t('mcp.copyMediaEndpoint') }}
          </button>
        </div>
      </div>
    </div>
    <p class="mt-4 text-center text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('mcp.installBilling') }}</p>
  </section>
</template>

<style scoped>
.connection-logos {
  background: radial-gradient(circle, rgb(146 153 166 / 32%) 1px, transparent 1.2px) center / 13px 13px;
  mask-image: linear-gradient(90deg, transparent, black 28%, black 72%, transparent);
}
.logo-tile {
  @apply flex h-16 w-16 items-center justify-center rounded-2xl border border-gray-200 bg-white shadow-sm dark:border-dark-600 dark:bg-dark-800;
}
.install-text {
  @apply my-3 block select-all whitespace-pre-wrap rounded-xl bg-gray-50 p-3 text-sm leading-relaxed text-gray-700 dark:bg-dark-900 dark:text-gray-200;
  overflow-wrap: anywhere;
}
</style>
