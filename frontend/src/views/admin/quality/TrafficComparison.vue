<script setup lang="ts">
import { computed, ref } from 'vue'
import { date, metrics } from '@/api/admin/quality'
import { compareRanks, confidence, dimensions, variationDimensions, fmt, type ComparisonRow, type Dimension } from './analysis'
import ReuseLabel from './ReuseLabel.vue'
import ScoreLabel from './ScoreLabel.vue'
const props = defineProps<{ rows: ComparisonRow[]; name: (id: number) => string }>()
const dimension = ref<Dimension>('score')
const focus = computed(() => dimension.value in variationDimensions
  ? dimension.value as keyof typeof variationDimensions
  : undefined)
const list = computed(() => compareRanks(props.rows, dimension.value))
const sources = ['同组同接口', '跨组同接口', '跨接口', '其他模型']
</script>
<template>
  <div class="q-stack">
    <div class="q-between">
      <div class="q-line">
        <label for="quality-dimension">按维度排名</label>
        <select id="quality-dimension" v-model="dimension" class="input pr-9">
          <option v-for="(label, key) in dimensions" :key="key" :value="key">{{ label }}</option>
        </select>
      </div>
      <small>同组、同模型、同接口内比较。样本少也参与排名，缺少该项数据的账号排在最后。波动从小到大排列，至少需要两次有效测量。</small>
    </div>
    <div v-if="list.length" class="table-container">
      <table class="table whitespace-nowrap">
        <thead>
          <tr>
            <th>{{ dimensions[dimension] }}排名</th>
            <th>账号 / 模型</th>
            <th>综合分</th>
            <th>真实排名</th>
            <th>主动排名</th>
            <th>可信度 / 同模型折算</th>
            <th>首字 / 长尾 / 续轮缓存</th>
            <th>成功率 / 输出速度</th>
            <th>负载分 / 排队</th>
          </tr>
        </thead>
        <tbody>
          <template
            v-for="{ r, active, real, rank, score } in list"
            :key="[r.Group, r.Model, r.Protocol, r.Account].join('/')"
          >
            <tr>
              <td>
                <b>{{ rank ? '#' + rank : '—' }}</b>
              </td>
              <td>
                <b>{{ r.Name }} #{{ r.Account }}</b
                ><small>{{ name(r.Group) }} · {{ r.Model }} · {{ r.Protocol }}</small>
              </td>
              <td>
                <ScoreLabel :row="r" />
                <small v-if="dimension !== 'score' && score">综合排名 #{{ score }}</small>
                <small v-if="r.Evidence?.Alert" class="bad">近期异常</small>
              </td>
              <td>
                {{ real ? '#' + real + ' · ' + fmt(r.RealScore) : '—' }}
                <small v-if="active && real && active !== real" :class="real > active ? 'bad' : 'good'"
                  >比主动排名{{ real > active ? '低' : '高' }} {{ Math.abs(real - active) }} 位</small
                >
              </td>
              <td>{{ active ? '#' + active + ' · ' + fmt(r.Active) : '—' }}</td>
              <td>
                {{ confidence(r) }} · {{ fmt(r.Evidence?.SameModel, ' 次')
                }}<small>{{ r.PassiveOnly ? '仅真实流量' : '混合评分' }}</small>
              </td>
              <td>
                {{ fmt(r.Evidence?.Metrics?.first, ' ms', 0) }} /
                {{ fmt(r.Evidence?.Metrics?.tail, ' ms', 0) }} /
                {{ fmt(r.Evidence?.Metrics?.cache, '%') }}
                <ReuseLabel :live="r.Real" :focus="focus" />
              </td>
              <td>
                {{ fmt(r.Evidence?.Metrics?.success, '%') }} / {{ fmt(r.Evidence?.Metrics?.speed, ' t/s') }}
              </td>
              <td>
                {{
                  r.Load
                    ? fmt(!r.PassiveOnly && r.Known ? r.LoadScore : undefined) + ' / ' + r.Load.Waiting
                    : '—'
                }}<small v-if="r.Load">并发 {{ r.Load.Current }} / {{ r.Load.Capacity }}</small>
              </td>
            </tr>
            <tr v-if="r.Evidence?.AsOf">
              <td colspan="9">
                <details>
                  <summary>
                    样本明细 · {{ date(r.Evidence.AsOf) }} 截止 · 5 分钟 / 30 分钟 / 6 小时 / 24 小时共
                    {{ r.Evidence.Windows.join(' / ') }} 次
                  </summary>
                  <div class="q-grid">
                    <div v-for="(label, i) in sources" :key="label">
                      <small>{{ label }}</small
                      ><b>{{ r.Evidence.Sources[i] }} 次</b>
                    </div>
                  </div>
                  <p>
                    取样范围 {{ r.Evidence.Minutes }} 分钟 · 首字可比 {{ r.Evidence.Comparable }} 次 ·
                    确认续轮 {{ r.Evidence.Followups }} 次 · 近 5 分钟限流 {{ r.Evidence.Limited }} 次、中断
                    {{ r.Evidence.Interrupted }} 次
                  </p>
                  <div v-if="r.RealKnown && r.Evidence.Parts" class="q-line">
                    <span v-for="(part, key) in r.Evidence.Parts" :key="key" class="badge badge-primary">
                      {{ key === 'cache' ? '续轮缓存率' : metrics[key].split(' · ')[0] }} · {{ r.Evidence.Metrics[key] == null ? '无数据，按 ' : '' }}{{ part.toFixed(1) }} 分
                    </span>
                  </div>
                  <p v-if="r.Known && r.Shares">
                    实际占比 · 真实 {{ r.Shares[0] }}% / 主动 {{ r.Shares[1] }}% / 负载 {{ r.Shares[2] }}%
                  </p>
                </details>
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>
    <p v-else class="q-empty">暂无可比较的账号</p>
    <p>
      各窗口为累计次数，不相加。首字比较输入长度在设定值一半到两倍之间、推理强度匹配的请求，分开统计命中和未命中缓存的情况。缓存只统计
      30 分钟内可确认的同会话续轮。首轮没有续轮缓存数据时，缓存项按 0 分计算。其他模型仅补充成功率。
      本组历史复用率按每次读缓存量除以上轮输入量估算，最高 100%，输入缩短时跳过。本组平均和最低历史复用率、首字波动、两项缓存波动和输出速度波动均可计入真实分。
    </p>
  </div>
</template>
