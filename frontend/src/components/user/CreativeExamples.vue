<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Icon } from '@/components/icons'
import { useClipboard } from '@/composables/useClipboard'
import type { CreativeSettings } from '@/api/mcp'

const props = defineProps<{ settings?: CreativeSettings }>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const kinds = ['image', 'video'] as const
const kind = ref<typeof kinds[number]>('image')
const examples = computed(() => {
  const { preferences, options, defaults, platform_models } = props.settings ?? {}
  const k = kind.value
  const d = defaults?.[k]
  const entries = preferences?.custom ? preferences.entries.filter(f => f.type === k) : []
  const groups = entries.flatMap(f => {
    const caps = options?.find(o => o.type === k && o.id === f.id)?.capabilities ?? []
    const models = [...new Set(caps.filter(c => c.kind === k && (!d?.spec || c.spec === d.spec)).map(c => c.model))]
    return models.length ? [{ ...f, available: models }] : []
  })
  const primary = groups.find(f => f.default)
  const alternate = groups.find(f => !f.default)
  const defaultModel = primary?.available.find(m => m === primary.preferred_model)
    ?? primary?.available.find(m => m === d?.model) ?? primary?.available[0] ?? d?.model
  const models = entries.some(f => f.default) ? primary?.available ?? [] : platform_models?.[k] ?? []
  const alternativeModel = models.find(m => m !== defaultModel)
  const model = alternativeModel ?? t('mcp.modelPlaceholder')
  const name = alternate?.alias ?? t('mcp.groupPlaceholder')
  const both = alternate?.available.find(m => m !== (alternate.preferred_model || defaultModel)) ?? alternate?.available[0] ?? model
  const subject = t(k === 'image' ? 'mcp.exampleImage' : 'mcp.exampleVideo')
  const personalGroup = primary ?? alternate
  const queryGroup = personalGroup?.alias || d?.candidates?.[0]?.name
  const groupId = personalGroup?.id ?? options?.find(o => o.type === k && o.name === queryGroup)?.id
  const rows = [
    { key: 'default', text: t('mcp.promptDefault', { subject }) },
    { key: 'model', text: t('mcp.promptModel', { subject, model }) },
    { key: 'group', text: t('mcp.promptGroup', { subject, name }) },
    { key: 'both', text: t('mcp.promptBoth', { subject, name, model: both }) },
    { key: 'allModels', text: t('mcp.promptAllGroupModels') },
    ...(queryGroup ? [{ key: 'models', text: t('mcp.promptGroupModels', { name: queryGroup }) }] : []),
    { key: 'modelsById', text: groupId ? t('mcp.promptGroupModelsById', { id: groupId }) : t('mcp.promptFirstGroupModels') }
  ]
  return { rows, hasPlaceholder: !alternativeModel || !alternate }
})
</script>

<template>
  <section class="examples">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="flex items-center gap-2 font-semibold"><Icon name="chat" size="md" />{{ t('mcp.usageExample') }}</h3>
      <div class="example-switch">
        <button v-for="k in kinds" :key="k" type="button" :aria-pressed="kind === k" @click="kind = k">{{ t('mcp.' + k) }}</button>
      </div>
    </div>
    <p class="mb-2 mt-2 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t(examples.hasPlaceholder ? 'mcp.promptHint' : 'mcp.promptReady') }}</p>
    <div v-for="(row, i) in examples.rows" :key="row.key" class="example-row">
      <span class="text-xs font-medium">
        {{ t('mcp.scenarios.' + row.key) }}
        <small v-if="row.key === 'modelsById'" class="mt-1 block text-xs font-normal text-gray-500 dark:text-gray-400">{{ t('mcp.managementRequired') }}</small>
      </span>
      <p class="select-text text-sm leading-6" :data-testid="i ? 'example-' + row.key : 'usage-example'">{{ row.text }}</p>
      <button type="button" :aria-label="t('mcp.copyExample') + ' · ' + t('mcp.scenarios.' + row.key)" :title="t('mcp.copyExample')" :data-testid="i ? 'copy-' + row.key : 'copy-example'" @click="copyToClipboard(row.text)">
        <Icon name="copy" size="sm" />
      </button>
    </div>
  </section>
</template>

<style scoped>
.examples { margin-top: 24px; padding-top: 20px; border-top: 1px solid var(--tf-console-line); }
.example-switch { display: flex; padding: 3px; border-radius: 10px; background: var(--tf-console-table-head); font-size: 12px; }
.example-switch button { padding: 5px 12px; border-radius: 8px; }
.example-switch button[aria-pressed=true] { color: var(--tf-console-active-ink); background: var(--tf-console-surface); box-shadow: var(--tf-console-card-shadow); }
.example-row { display: grid; grid-template-columns: 9em 1fr 36px; gap: 12px; align-items: center; padding: 10px 0; overflow-wrap: anywhere; }
.example-row + .example-row { border-top: 1px solid var(--tf-console-line); }
.example-row > span { color: var(--tf-console-active-ink); }
.example-row button { display: grid; place-items: center; height: 36px; border-radius: 10px; color: var(--studio-muted); }
.example-row button:hover { color: var(--tf-console-active-ink); background: var(--tf-console-hover); }
@media(max-width: 720px) {
  .example-row { grid-template-columns: 1fr 36px; gap: 4px 8px; padding-block: 14px; }
  .example-row p { grid-column: 1; }
  .example-row button { grid-area: 1 / 2 / 3 / 3; }
}
</style>
