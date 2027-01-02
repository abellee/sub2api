<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ timestamp: string; language?: 'zh' | 'en' }>()
const { locale } = useI18n()
const showNotice = ref(false)
const text = computed(() => (props.language ?? locale.value).startsWith('zh') ? {
  pricingNoticeTitle: '价格说明',
  pricingNoticeBody: '模型价格同步自 Sub2API。由于各渠道价格定义不统一且模型数量较多，本页仅展示针对性配置模型的长上下文价格；完整定义请参阅官方价格清单。',
  pricingNoticeData: 'Sub2API 价格同步数据',
} : {
  pricingNoticeTitle: 'Pricing note',
  pricingNoticeBody: 'Model prices are synchronized from Sub2API. Because channel definitions are not uniform and the catalog is large, this page only shows long-context prices for selected models with targeted configuration; see the official price lists for complete definitions.',
  pricingNoticeData: 'Sub2API synchronized pricing data',
})
const priceLists = [
  { name: 'Anthropic', url: 'https://docs.anthropic.com/en/docs/about-claude/models/all-models' },
  { name: 'OpenAI', url: 'https://platform.openai.com/docs/pricing' },
  { name: 'Gemini', url: 'https://ai.google.dev/gemini-api/docs/pricing' },
  { name: 'Grok', url: 'https://docs.x.ai/docs/models' },
  { name: 'DeepSeek', url: 'https://api-docs.deepseek.com/quick_start/pricing' },
  { name: 'Kimi', url: 'https://platform.moonshot.cn/docs/pricing' },
  { name: 'GLM', url: 'https://open.bigmodel.cn/pricing' },
]
</script>

<template>
  <div class="plaza-pricing-info">
    <span>{{ timestamp }}</span>
    <button type="button" class="pricing-note-button" :title="text.pricingNoticeTitle"
      :aria-label="text.pricingNoticeTitle" aria-haspopup="dialog" @click="showNotice = true">
      <Icon name="infoCircle" size="md" aria-hidden="true" />
    </button>
    <BaseDialog :show="showNotice" :title="text.pricingNoticeTitle" close-on-click-outside @close="showNotice = false">
      <div class="pricing-note">
        <p>{{ text.pricingNoticeBody }}</p>
        <a class="pricing-source" href="https://github.com/Wei-Shaw/model-price-repo" target="_blank" rel="noopener noreferrer">{{ text.pricingNoticeData }} ↗</a>
        <div class="pricing-links">
          <a v-for="item in priceLists" :key="item.name" :href="item.url" target="_blank" rel="noopener noreferrer">{{ item.name }}</a>
        </div>
      </div>
    </BaseDialog>
  </div>
</template>

<style scoped>
.plaza-pricing-info {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  margin-left: auto;
  font-size: 12px;
  color: var(--studio-muted, var(--mp-muted));
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.pricing-note-button {
  display: grid;
  place-items: center;
  flex: none;
  width: 32px;
  height: 32px;
  border-radius: 9px;
  color: inherit;
  background: transparent;
  cursor: pointer;
}
.pricing-note-button:hover, .pricing-note-button:focus-visible {
  color: var(--mp-accent, var(--tf-console-active-ink));
  background: rgb(100 120 245 / 12%);
}
.pricing-note { font-size: 14px; line-height: 1.8; color: #515c75; }
.pricing-note a { font-weight: 500; color: #4652e0; }
.pricing-note a:hover { text-decoration: underline; }
.pricing-source { display: inline-block; margin-top: 12px; }
.pricing-links {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 18px;
  border-top: 1px solid rgb(137 155 255 / 24%);
  margin-top: 16px;
  padding-top: 14px;
  font-size: 13px;
}
:global(html.dark .pricing-note) { color: #bdc6df; }
:global(html.dark .pricing-note a) { color: #a6b3ff; }
@media (max-width: 760px) {
  .plaza-pricing-info { font-size: 11px; }
}
</style>
