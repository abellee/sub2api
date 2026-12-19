<script setup lang="ts">
import { computed } from 'vue'
import { date, score, type Row } from '@/api/admin/quality'
import { compareRanks, confidence, fmt } from './analysis'
const props = defineProps<{ rows: Row[]; name: (id: number) => string }>()
const list = computed(() => compareRanks(props.rows))
const sources = ['同组同接口', '跨组同接口', '跨接口', '其他模型']
</script>
<template>
  <div class="q-stack">
    <p>
      按当前筛选范围在同组、同模型和同接口内分别排名。真实排名至少需要 5
      次折算后的同模型样本。仅真实流量模式不参与主动排名。
    </p>
    <div v-if="list.length" class="table-container">
      <table class="table whitespace-nowrap">
        <thead>
          <tr>
            <th>账号 / 模型</th>
            <th>主动排名</th>
            <th>真实排名</th>
            <th>综合分</th>
            <th>可信度 / 同模型折算</th>
            <th>真实首字 / 续轮缓存</th>
            <th>成功率 / 输出速度</th>
            <th>负载分 / 排队</th>
          </tr>
        </thead>
        <tbody>
          <template
            v-for="{ r, active, real } in list"
            :key="[r.Group, r.Model, r.Protocol, r.Account].join('/')"
          >
            <tr>
              <td>
                <b>{{ r.Name }} #{{ r.Account }}</b
                ><small>{{ name(r.Group) }} · {{ r.Model }} · {{ r.Protocol }}</small>
              </td>
              <td>{{ active ? '#' + active + ' · ' + fmt(r.Active) : '—' }}</td>
              <td>
                {{ real ? '#' + real + ' · ' + fmt(r.RealScore) : '—' }}
                <small v-if="active && real && active !== real" :class="real > active ? 'bad' : 'good'"
                  >比主动排名{{ real > active ? '低' : '高' }} {{ Math.abs(real - active) }} 位</small
                >
              </td>
              <td>
                <strong>{{ score(r) }}</strong
                ><small v-if="r.Evidence?.Alert" class="bad">近期异常</small>
              </td>
              <td>
                {{ confidence(r) }} · {{ fmt(r.Evidence?.SameModel, ' 次')
                }}<small>{{ r.PassiveOnly ? '仅真实流量' : '混合评分' }}</small>
              </td>
              <td>
                {{ fmt(r.Evidence?.Metrics?.first, ' ms', 0) }} / {{ fmt(r.Evidence?.Metrics?.cache, '%') }}
              </td>
              <td>
                {{ fmt(r.Evidence?.Metrics?.success, '%') }} / {{ fmt(r.Evidence?.Metrics?.speed, ' t/s') }}
              </td>
              <td>
                {{ r.Load ? fmt(r.LoadScore) + ' / ' + r.Load.Waiting : '—'
                }}<small v-if="r.Load">并发 {{ r.Load.Current }} / {{ r.Load.Capacity }}</small>
              </td>
            </tr>
            <tr v-if="r.Evidence?.AsOf">
              <td colspan="8">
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
      30 分钟内可确认的同会话续轮。其他模型仅补充成功率。
    </p>
  </div>
</template>
