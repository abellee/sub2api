<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Icon } from '@/components/icons'
import { useClipboard } from '@/composables/useClipboard'

const props = defineProps<{ endpoint: string; preview: boolean }>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const methods = [
  { id: 'quick', label: 'mcp.quickInstall', icon: 'bolt' },
  { id: 'cli', label: 'mcp.commandLine', icon: 'terminal' },
  { id: 'manual', label: 'mcp.manualInstall', icon: 'link' }
] as const
const method = ref<typeof methods[number]['id']>('quick')
const instructions = ref<HTMLDetailsElement>()
const launchRequested = ref(false)

const command = computed(() => `codex mcp add tokenfree_mcp --url ${props.endpoint}`)
const prompt = computed(() => t('mcp.codexPrompt', { command: command.value }))
const installLink = computed(() => `codex://new?prompt=${encodeURIComponent(prompt.value)}`)

let launchTimer: ReturnType<typeof setTimeout> | undefined
function cancelCheck() {
  clearTimeout(launchTimer)
  document.removeEventListener('visibilitychange', checkVisibility)
  window.removeEventListener('pagehide', cancelCheck)
}
function checkVisibility() {
  if (document.hidden) cancelCheck()
}
function showInstructions() {
  if (props.preview) return
  cancelCheck()
  // Browsers don't expose installed protocol handlers. If we're still here,
  // keep the manual prompt and copy action in view below the sticky header.
  document.addEventListener('visibilitychange', checkVisibility)
  window.addEventListener('pagehide', cancelCheck)
  launchTimer = setTimeout(async () => {
    cancelCheck()
    launchRequested.value = true
    await nextTick()
    if (!instructions.value) return
    instructions.value.open = true
    instructions.value.scrollIntoView({
      block: 'start',
      behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth'
    })
  }, 1600)
}
watch(method, () => { cancelCheck(); launchRequested.value = false })
onBeforeUnmount(cancelCheck)
</script>

<template>
  <section aria-labelledby="creative-mcp-title">
    <header class="text-center">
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
      <h2 id="creative-mcp-title" class="mt-3 text-xl font-bold tracking-tight sm:text-2xl">
        {{ t('mcp.creativeConnect') }}
      </h2>
      <p class="mt-2 text-sm text-gray-600 dark:text-gray-400">{{ t('mcp.mediaInfo') }}</p>
      <p class="mt-1 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('mcp.installBilling') }}</p>
      <p v-if="preview" class="mt-1 text-xs text-amber-700 dark:text-amber-300">{{ t('mcp.installPreview') }}</p>
    </header>

    <fieldset class="mt-6 grid min-w-0 grid-cols-3 rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
      <legend class="sr-only">{{ t('mcp.chooseMethod') }}</legend>
      <label v-for="item in methods" :key="item.id" class="cursor-pointer">
        <input
          v-model="method"
          type="radio"
          name="creative-method"
          class="peer sr-only"
          :value="item.id"
          :data-testid="'method-' + item.id"
        />
        <span class="method-label">
          <Icon :name="item.icon" size="sm" class="hidden sm:block" />
          {{ t(item.label) }}
        </span>
      </label>
    </fieldset>

    <div class="mt-6 space-y-4 text-sm">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <h3 class="text-base font-semibold">
          {{ method === 'quick' ? t('mcp.desktopSetup') : method === 'cli' ? t('mcp.runInTerminal') : t('mcp.manualSetup') }}
        </h3>
        <a
          v-if="method === 'quick'"
          data-testid="install-codex"
          :href="preview ? undefined : installLink"
          :aria-disabled="preview || undefined"
          class="btn btn-primary shrink-0"
          :class="{ 'pointer-events-none opacity-50': preview }"
          @click="showInstructions"
        >
          {{ t('mcp.installCodex') }}<Icon name="externalLink" size="sm" />
        </a>
        <button v-else-if="method === 'cli'" type="button" class="btn btn-primary shrink-0" data-testid="copy-command" :disabled="preview" @click="copyToClipboard(command)">
          <Icon name="copy" size="sm" />{{ t('mcp.copyCommand') }}
        </button>
        <button v-else type="button" class="btn btn-primary shrink-0" data-testid="copy-media" @click="copyToClipboard(endpoint)">
          <Icon name="copy" size="sm" />{{ t('mcp.copyMediaEndpoint') }}
        </button>
      </div>

      <template v-if="method === 'quick'">
        <ol class="steps">
          <li>{{ t('mcp.codexOpen') }}</li>
          <li>{{ t('mcp.codexSend') }}</li>
          <li>{{ t('mcp.creativeAuth') }}</li>
        </ol>
        <details ref="instructions" class="scroll-mt-28">
          <summary class="w-fit cursor-pointer text-gray-600 dark:text-gray-300">{{ t('mcp.showPrompt') }}</summary>
          <p v-if="launchRequested" role="status" class="mt-3 text-primary-600 dark:text-primary-300">{{ t('mcp.codexFallback') }}</p>
          <button type="button" class="btn btn-ghost btn-sm" data-testid="copy-prompt" :disabled="preview" @click="copyToClipboard(prompt)">
            <Icon name="copy" size="sm" />{{ t('mcp.copyPrompt') }}
          </button>
          <p class="install-text" data-testid="codex-prompt">{{ prompt }}</p>
        </details>
      </template>
      <template v-else-if="method === 'cli'">
        <code class="install-text" data-testid="codex-command">{{ command }}</code>
        <ol class="steps">
          <li>{{ t('mcp.cliRun') }}</li>
          <li>{{ t('mcp.cliLogin') }} <code class="select-all font-medium text-gray-900 dark:text-gray-100">codex mcp login tokenfree_mcp</code></li>
          <li>{{ t('mcp.creativeAuth') }}</li>
        </ol>
      </template>
      <template v-else>
        <code class="install-text" data-testid="creative-endpoint">{{ endpoint }}</code>
        <ol class="steps">
          <li>{{ t('mcp.manualAdd') }}</li>
          <li>{{ t('mcp.manualPaste') }}</li>
          <li>{{ t('mcp.creativeAuth') }}</li>
        </ol>
      </template>
    </div>
    <div class="mt-6 border-t border-gray-200 pt-5 dark:border-dark-700">
      <div class="flex items-center justify-between gap-3">
        <h3 class="flex items-center gap-2 font-semibold"><Icon name="chat" size="md" />{{ t('mcp.usageExample') }}</h3>
        <button type="button" class="btn btn-ghost btn-sm" data-testid="copy-example" @click="copyToClipboard(t('mcp.examplePrompt'))">
          <Icon name="copy" size="sm" />{{ t('mcp.copyExample') }}
        </button>
      </div>
      <p class="mt-2 select-text break-words text-sm leading-6 text-gray-600 dark:text-gray-300" data-testid="usage-example">{{ t('mcp.examplePrompt') }}</p>
    </div>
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
.method-label {
  @apply flex h-full items-center justify-center gap-2 rounded-lg px-1 py-2.5 text-center text-xs font-medium text-gray-600 transition hover:text-primary-600 dark:text-gray-300 sm:text-sm;
}
.peer:checked + .method-label {
  @apply bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300;
}
.peer:focus-visible + .method-label {
  @apply ring-2 ring-primary-500;
}
.steps {
  @apply list-decimal space-y-2 pl-7 leading-6 text-gray-600 marker:text-primary-600 dark:text-gray-300 dark:marker:text-primary-300;
}
.install-text {
  @apply my-3 block select-all whitespace-pre-wrap rounded-lg bg-gray-100 p-4 text-sm leading-relaxed text-gray-700 dark:bg-dark-800 dark:text-gray-200;
  overflow-wrap: anywhere;
}
</style>
