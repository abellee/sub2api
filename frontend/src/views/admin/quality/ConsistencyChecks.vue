<script setup lang="ts">
import { computed } from 'vue'
import type { Result } from '@/api/admin/quality'

const props = defineProps<{ item?: Result | null }>()
const fields = { Actual: '返回模型', Pattern: '响应特征', Fingerprint: '系统指纹' } as const
const checks = computed(() => {
  const turns = props.item?.Turns ?? []
  const complete = turns.filter((t) => !t.Error)
  return (Object.keys(fields) as (keyof typeof fields)[]).map((field) => {
    const values = complete.map((t) => t[field]).filter(Boolean)
    let status: string
    if (!props.item) status = '暂无记录'
    else if (new Set(values).size > 1) status = '不一致'
    else if (!complete.length) status = '无成功轮次'
    else if (!values.length) status = field === 'Pattern' ? '未记录' : '上游未提供'
    else if (values.length < complete.length) status = '仅部分轮次提供'
    else if (complete.length < 2) status = '需至少两轮成功'
    else if (complete.length < turns.length || props.item.Error) status = '检测未完成'
    else status = '一致'
    return { label: fields[field], status }
  })
})
</script>

<template>
  <div class="q-grid q-checks" role="group" aria-label="多轮一致性">
    <div v-for="check in checks" :key="check.label" class="q-note q-between">
      <span>{{ check.label }}</span>
      <b :class="{ good: check.status === '一致', bad: check.status === '不一致' }">{{ check.status }}</b>
    </div>
  </div>
  <small v-if="item?.Data?.fingerprint === 0">
    综合核验未通过。除多轮一致性外，还会检查返回模型是否符合请求的上游模型。
  </small>
</template>
