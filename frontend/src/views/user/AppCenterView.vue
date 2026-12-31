<template>
  <StudioLayout>
    <div class="space-y-6" data-testid="app-center-page">
      <p class="text-sm text-[var(--studio-muted)]">{{ t('appCenter.description') }}</p>

      <div v-if="tabs.length > 1" class="card catalog-tabs flex w-fit max-w-full gap-1 overflow-x-auto rounded-xl p-1" role="group" :aria-label="t('admin.appCatalog.category')">
        <button
          v-for="tab in tabs"
          :key="tab.value === null ? 'all' : 'category:' + tab.value"
          type="button"
          class="shrink-0 rounded-lg px-3 py-2 text-sm font-medium text-[var(--studio-muted)] transition-colors hover:bg-[var(--tf-console-hover)]"
          :aria-pressed="current === tab.value"
          data-testid="category-tab"
          @click="current = tab.value"
        >{{ tab.label }} <span class="ml-1 text-xs opacity-75">{{ tab.count }}</span></button>
      </div>

      <div
        v-if="loading"
        class="flex min-h-48 items-center justify-center text-sm text-[var(--studio-muted)]"
      >
        {{ t('common.loading') }}
      </div>

      <div
        v-else-if="apps.length === 0"
        class="card flex min-h-56 flex-col items-center justify-center border-dashed px-6 text-center text-[var(--studio-muted)]"
        data-testid="app-center-empty"
      >
        <Icon name="cube" size="xl" />
        <p class="mt-3 font-medium text-[var(--studio-ink)]">
          {{ t('appCenter.empty') }}
        </p>
        <p class="mt-1 max-w-lg text-sm">
          {{ t('appCenter.emptyHint') }}
        </p>
      </div>

      <div v-else class="catalog-grid grid gap-5">
        <CatalogAppCard
          v-for="app in visibleApps"
          :key="app.id"
          :app="app"
          show-download-action
          @details="openDetail(app)"
        />
      </div>
    </div>

    <CatalogAppDetailsDialog :app="detailApp" show-download-action @close="closeDetail" />
  </StudioLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { listCatalogApps, type CatalogApp } from '@/api/appCatalog'
import StudioLayout from '@/components/user/dashboard/studio/DashboardStudioLayout.vue'
import CatalogAppCard from '@/components/app-center/CatalogAppCard.vue'
import CatalogAppDetailsDialog from '@/components/app-center/CatalogAppDetailsDialog.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const loading = ref(true)
const apps = ref<CatalogApp[]>([])
const current = ref<string | null>(null)
const tabs = computed(() => {
  const counts = new Map<string, number>()
  for (const { category = '' } of apps.value) counts.set(category, (counts.get(category) ?? 0) + 1)
  if (counts.size === 1 && counts.has('')) return []
  return [
    { value: null, label: t('admin.appCatalog.all'), count: apps.value.length },
    ...Array.from(counts, ([value, count]) => ({ value, label: value || t('admin.appCatalog.uncategorized'), count })),
  ]
})
const visibleApps = computed(() => current.value === null ? apps.value : apps.value.filter(app => (app.category ?? '') === current.value))
const detailApp = ref<CatalogApp | null>(null)

function openDetail(app: CatalogApp): void {
  detailApp.value = app
}

function closeDetail(): void {
  detailApp.value = null
}

async function reload(): Promise<void> {
  loading.value = true
  try {
    const list = await listCatalogApps()
    apps.value = list.items || []
  } catch {
    apps.value = []
  } finally {
    loading.value = false
  }
}

onMounted(reload)
</script>

<style scoped>
.catalog-tabs button[aria-pressed='true'] {
  background: var(--tf-console-active-bg);
  color: var(--tf-console-active-ink);
}

.catalog-grid {
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 23rem), 1fr));
}
</style>
