<script setup lang="ts">
import { computed } from 'vue'
import { activeOnly, metrics, type Live, type Scheme } from '@/api/admin/quality'
import { fmt } from './analysis'

const props = defineProps<{
  live?: Live
  values?: Partial<Record<string, number>>
  parts?: Record<string, number>
  scheme?: Scheme
  history: boolean
  reason?: string
  counted: boolean
}>()

function reading(k: string, value: number, unit: string) {
  return fmt(k === 'success' ? 100 - value : value, unit === '%' ? unit : ' ' + unit, 2)
}
function missing(k: string) {
  if (props.live && !props.live.N) return '暂无成功请求'
  if (k.endsWith('Spread')) return '有效读数不足两次'
  if (k === 'cache' || k === 'keep') return '缺少有效续轮缓存量'
  if (k === 'reuse' || k === 'minReuse') return '缺少可比较的续轮'
  if (k === 'fingerprint') return '缺少完整的多轮核验结果'
  if (k === 'candy') return '未检测或未判定'
  if (k === 'speed' && props.live) return '缺少符合条件的输出'
  return '未取得读数'
}
const readings = computed(() =>
  Object.entries(metrics).flatMap(([k, label]) => {
    if (props.live && activeOnly.has(k)) return []
    const [name, unit] = label.split(' · ')
    const value = props.values?.[k]
    const raw = k === 'first' ? props.live?.First : k === 'tail' ? props.live?.Tail : undefined
    const all = raw && props.live?.N ? raw : undefined
    const measured = all ?? value
    const score = props.parts?.[k]
    let note = ''
    if (!props.history && measured != null) {
      if (value == null) note = '无可比请求，未计分'
      else if (!props.counted || score == null || props.scheme?.Weights[k] === 0) note = '未计分'
      else note = fmt(score, ' 分')
      if (all != null && value != null) note = '可比 ' + reading(k, value, unit) + ' · ' + note
    }
    return [
      {
        key: k,
        name: k === 'success' ? '报错率' : name,
        display: measured == null ? undefined : reading(k, measured, unit),
        note,
      },
    ]
  }),
)
</script>

<template>
  <dl class="q-readings">
    <div v-for="m in readings" :key="m.key" :class="{ bad: reason === m.key }">
      <dt>{{ m.name }}</dt>
      <dd v-if="m.display">
        <b>{{ m.display }}</b>
        <small v-if="m.note">{{ m.note }}</small>
      </dd>
      <dd v-else>
        <small>{{ missing(m.key) }}</small>
      </dd>
    </div>
  </dl>
</template>
