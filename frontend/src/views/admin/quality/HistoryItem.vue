<script setup lang="ts">
import { metrics, date, score, verdict, type Result } from '@/api/admin/quality'
import VariationDetails from './VariationDetails.vue'
import { spread } from './variation'
import { fmt, percent } from './analysis'
defineProps<{ item: Result; group: string }>()
const owner: Record<string, string> = {
  client: '客户端',
  provider: '上游',
  platform: '平台',
  unknown: '未知',
}
</script>
<template>
  <details>
    <summary>
      {{ date(item.At) }} · {{ item.Name }} {{ item.Account ? '#' + item.Account : '· 新账号' }} ·
      {{ group }} / {{ item.Model }} · {{ item.Protocol }} ·
      <b>{{ score(item) }} {{ item.Excluded ? '排除' : '' }}</b>
      <span v-if="item.Turns?.length">
        · 历史复用 {{ fmt(item.Data.cache, '%', 2) }}
        <template v-if="item.MinReuse != null">
          · 最低 {{ fmt(item.MinReuse, '%', 2) }} · 有效 {{ item.ReuseSamples }}/{{ item.Turns.length - 1 }} 轮
        </template>
        <template v-else-if="item.Turns.length === 1"> · 仅首轮</template>
        <template v-else-if="item.Data.cache == null"> · 无可比续轮</template>
      </span>
      <span v-if="item.Variation">
        · 首字波动 {{ fmt(spread(item.Variation.First), ' ms', 0) }}
        · 历史复用波动 {{ fmt(spread(item.Variation.Reuse), ' 个百分点', 2) }}
      </span>
      <span v-if="item.Error" class="bad"
        > · {{ item.Owner ? owner[item.Owner] + ' · ' : '' }}{{ item.Error }}</span
      >
    </summary>
    <p>
      {{ item.Scheme }} · 版本 {{ item.Revision }} · 糖果{{ verdict[item.Candy] }} · {{ item.Calls }} 次请求 ·
      输入 {{ item.Input }} · 缓存 {{ item.Read }} · 输出 {{ item.Output }} ·
      {{ item.Unpriced ? '费用不完整' : '估算 $' + item.Cost.toFixed(5) }}
    </p>
    <p v-if="item.Similar?.length">与账号 {{ item.Similar.join('、') }} 指纹相似。</p>
    <div class="q-line">
      <span class="badge badge-primary" v-for="(v, k) in item.Data" :key="k">
        {{ metrics[k] }} · {{ v.toFixed(2) }} · {{ item.Parts?.[k]?.toFixed(1) ?? '未计' }} 分
      </span>
      <template v-for="(part, k) in item.Parts" :key="k">
        <span v-if="item.Known && item.Data[k] == null" class="badge badge-primary">
          {{ metrics[k].split(' · ')[0] }} · 无数据，按 {{ part.toFixed(1) }} 分
        </span>
      </template>
    </div>
    <div v-if="item.Variation" class="q-note">
      <h3>本次检测波动</h3>
      <VariationDetails :values="item.Variation" />
    </div>
    <p v-if="item.Turns?.length">
      本轮缓存率用本轮输入作分母。历史上下文复用率用上轮输入作分母，最高 100%，只对有效续轮取平均。首轮、缺少读缓存量、输入缩短或请求失败时不计。
    </p>
    <div v-if="item.Turns?.length" class="table-container">
      <table class="table whitespace-nowrap">
        <thead>
          <tr>
            <th>轮次</th>
            <th>有效 / 可见首字 ms</th>
            <th>输入 / 读缓存 / 输出</th>
            <th>本轮缓存率</th>
            <th>历史复用率</th>
            <th>输出速度 · t/s</th>
            <th>模型</th>
            <th>指纹摘要 / 响应特征</th>
            <th>结果</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(t, i) in item.Turns" :key="i">
            <td>{{ i + 1 }}</td>
            <td>{{ t.First || '—' }} / {{ t.Visible || '—' }}</td>
            <td>{{ t.Input }} / {{ t.Read < 0 ? '未知' : t.Read }} / {{ t.Output }}</td>
            <td>{{ fmt(!t.Error && t.Read >= 0 && t.Read <= t.Input ? percent(t.Read, t.Input) : undefined, '%', 2) }}</td>
            <td>
              <template v-if="i === 0">首轮</template>
              <template v-else-if="t.Reuse != null">{{ fmt(t.Reuse, '%', 2) }}</template>
              <template v-else-if="t.Error">请求失败</template>
              <template v-else-if="t.Read < 0">未返回缓存量</template>
              <template v-else-if="t.Input > 0 && t.Input < item.Turns[i - 1].Input">输入缩短</template>
              <template v-else>—</template>
            </td>
            <td>{{ fmt(t.Rate > 0 && !t.Error ? t.Rate : undefined) }}</td>
            <td>{{ t.Actual || '—' }}</td>
            <td>
              {{ t.Fingerprint || '未提供' }}
              <small>{{ t.Pattern }}</small>
            </td>
            <td>{{ t.Error ? (owner[t.Owner] || '未知') + ' · ' + t.Error : '成功' }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </details>
</template>
