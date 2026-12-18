<template>
  <div class="key-card-list" :aria-busy="loading">
    <div v-if="bulkMode && selectedKeys.length" class="key-selection">
      <slot name="selection-actions" />
    </div>
    <div v-if="loading && !data.length" class="key-card-grid" role="status" :aria-label="t('common.loading')">
      <article v-for="index in 6" :key="index" class="key-card key-card-skeleton" aria-hidden="true">
        <Skeleton width="60%" :height="22" /><Skeleton :height="36" /><Skeleton width="75%" :height="80" /><Skeleton :height="32" />
      </article>
    </div>
    <div v-else-if="!data.length" class="key-card-empty"><slot name="empty" /></div>
    <div
      v-else
      ref="grid"
      class="key-card-grid key-card-rows"
      :class="{ 'compact-actions': compactActions }"
      :style="{ '--field-count': Math.max(fields.length, 1), '--actions-width': actionsWidth + 'px' }"
    >
      <article v-for="row in data" :key="row.id" class="key-card" :class="{ 'key-card-selected': selectedKeys.includes(row.id) }" :data-key-id="row.id">
        <div class="key-card-header">
          <header class="key-card-heading">
            <slot v-if="visible.has('status')" name="cell-status" :row="row" />
            <h2><slot name="cell-name" :row="row" :value="row.name">{{ row.name }}</slot></h2>
            <slot v-if="visible.has('expires_at')" name="cell-expires_at" :row="row" />
            <input
              v-if="bulkMode"
              type="checkbox"
              class="key-checkbox"
              :checked="selectedKeys.includes(row.id)"
              :aria-label="t('keys.bulkEdit.selectKey', { name: row.name || '#' + row.id })"
              @change="toggleRow(row.id)"
            />
            <slot v-else-if="visible.has('current_concurrency')" name="cell-current_concurrency" :row="row" />
          </header>
          <div class="key-card-tags"><slot name="card-tags" :row="row" /></div>
        </div>
        <div class="key-card-fields">
          <dl v-for="column in fields" :key="column.key" class="key-card-section">
            <div class="key-card-field" :data-field="column.key">
              <dt>{{ column.label }}</dt>
              <dd><slot :name="`cell-${column.key}`" :row="row" :value="row[column.key as keyof ApiKey]">{{ row[column.key as keyof ApiKey] }}</slot></dd>
            </div>
            <slot :name="`after-field-${column.key}`" :row="row" />
          </dl>
        </div>
        <footer ref="footers" class="key-card-actions"><slot name="cell-actions" :row="row" /></footer>
        <slot name="card-overlay" :row="row" />
      </article>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useMutationObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Skeleton from '@/components/common/Skeleton.vue'
import type { Column } from '@/components/common/types'
import type { ApiKey } from '@/types'

const props = defineProps<{
  columns: Column[]
  data: ApiKey[]
  loading: boolean
  bulkMode: boolean
  selectedKeys: number[]
}>()
const emit = defineEmits<{
  'update:selectedKeys': [ids: number[]]
}>()
const { t } = useI18n()
const visible = computed(() => new Set(props.columns.map(column => column.key)))
const reserved = new Set(['name', 'status', 'expires_at', 'current_concurrency', 'actions'])
const fields = computed(() => props.columns.filter(column => !reserved.has(column.key)))
const grid = ref<HTMLElement>()
const footers = ref<HTMLElement[]>([])
const actionsWidth = ref(0)
const compactActions = ref(false)

// Measure the labels even in icon mode so resizing back never oscillates.
function sizeColumns() {
  if (!grid.value) return
  let widest = 0
  for (const footer of footers.value) {
    const row = footer.firstElementChild
    if (!row) continue
    const gap = parseFloat(getComputedStyle(row).columnGap) || 0
    let width = gap * (row.childElementCount - 1)
    for (const button of row.children) {
      const label = button.querySelector('span')
      width += label
        ? label.getBoundingClientRect().width + 2 * parseFloat(getComputedStyle(button).paddingLeft)
        : button.getBoundingClientRect().width
    }
    widest = Math.max(widest, width)
  }
  actionsWidth.value = Math.ceil(widest)
  const padding = parseFloat(getComputedStyle(grid.value).getPropertyValue('--card-padding'))
  compactActions.value = grid.value.clientWidth < actionsWidth.value + 2 * padding
}

// Import and channel controls can arrive after the cards.
let resizeFrame = 0
const sizes = new ResizeObserver(() => {
  cancelAnimationFrame(resizeFrame)
  resizeFrame = requestAnimationFrame(sizeColumns)
})
function observeActions() {
  sizes.disconnect()
  if (!grid.value) return
  sizes.observe(grid.value)
  for (const footer of footers.value) {
    for (const button of footer.querySelectorAll('button')) {
      sizes.observe(button.querySelector('span') ?? button)
    }
  }
  sizeColumns()
}
watch(footers, observeActions, { deep: 1, flush: 'post' })
useMutationObserver(footers, observeActions, { childList: true, subtree: true })
onBeforeUnmount(() => {
  sizes.disconnect()
  cancelAnimationFrame(resizeFrame)
})

function toggleRow(id: number) { emit('update:selectedKeys', props.selectedKeys.includes(id) ? props.selectedKeys.filter(key => key !== id) : [...props.selectedKeys, id]) }
</script>

<style scoped>
.key-card-list{min-width:0}.key-selection{margin-bottom:12px;color:var(--studio-muted)}
.key-card-grid {
  --card-padding: 22px;
  --min-card-width: max(320px, var(--actions-width, 0px) + 2 * var(--card-padding));
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, var(--min-card-width)), 1fr));
  grid-auto-rows: 1fr;
  gap: 20px;
  align-items: stretch;
}
.key-card{position:relative;display:flex;flex-direction:column;width:100%;height:100%;min-width:0;max-width:max(440px,var(--min-card-width));padding:var(--card-padding);border-radius:18px;background:var(--keys-card-surface,var(--tf-console-surface));box-shadow:0 6px 28px #26385d05;color:var(--studio-ink)}
.key-card-selected{outline:2px solid var(--tf-console-active-ink);outline-offset:2px}.key-card-header{margin-bottom:20px}
.key-card-tags { min-height: 19px; margin-top: 8px; }
.key-card-heading{display:flex;align-items:center;gap:8px;min-height:28px}
.key-card-heading h2{flex:1;min-width:0;min-height:24px;font-size:15px;font-weight:600;line-height:24px;white-space:nowrap;overflow:hidden}
.key-card-fields, .key-card-section { display: flex; flex-direction: column; gap: 15px; min-width: 0; }
/* Share each field's height only with the cards in the same visual row. */
@supports (grid-template-rows: subgrid) {
  .key-card-rows { grid-auto-rows: auto; }
  .key-card-rows > .key-card {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: subgrid;
    grid-row: span calc(var(--field-count) + 2);
    row-gap: 0;
    height: auto;
  }
  .key-card-fields {
    display: grid;
    grid-template-rows: subgrid;
    grid-row: span var(--field-count);
  }
}
.key-card-fields :deep(.key-card-field){display:grid;grid-template-columns:76px minmax(0,1fr);gap:10px;align-items:start}.key-card-fields :deep(.key-card-field dt){font-size:12px;color:var(--studio-muted);padding-top:2px}.key-card-fields :deep(.key-card-field dd){min-width:0;font-size:13px;overflow-wrap:anywhere}
.key-card-field dd :deep(.code){display:block;min-width:0;overflow-wrap:anywhere}.key-card-field dd :deep(button){max-width:100%;text-align:left}
.key-card-fields{margin-bottom:20px}.key-card-actions{margin-top:auto;padding-top:14px;border-top:1px solid var(--studio-haze)}
.key-card-actions :deep(> div) {
  flex-wrap: nowrap;
  justify-content: space-between;
  gap: 6px;
  white-space: nowrap;
}
.key-card-actions :deep(button) { flex-shrink: 0; }
.compact-actions .key-card-actions :deep(button > span) {
  position: absolute;
  left: 0;
  width: max-content;
  clip-path: inset(50%);
}
.compact-actions .key-card-actions :deep(button) { min-width: 34px; min-height: 40px; justify-content: center; }
.key-card-skeleton{display:flex;flex-direction:column;gap:20px;min-height:320px}.key-card-empty{padding:32px 16px;border-radius:18px;background:var(--keys-card-surface,var(--tf-console-surface))}
.dark .key-card{box-shadow:0 8px 28px #0000001f}
@media(max-width:640px){.key-card-grid{--card-padding:18px;gap:16px}}
</style>
