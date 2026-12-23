<script setup lang="ts">
import { admissionLabels, metrics, date, score, verdict, type Result } from '@/api/admin/quality'
import VariationDetails from './VariationDetails.vue'
import ConsistencyChecks from './ConsistencyChecks.vue'
import { fmt, percent } from './analysis'
defineProps<{ item: Result; group: string; checksShown?: boolean }>()
const owner: Record<string, string> = {
  client: '客户端',
  provider: '上游',
  platform: '平台',
  unknown: '未知',
}
</script>
<template>
  <details class="q-record">
    <summary>
      <template v-if="checksShown">查看逐轮结果 · {{ item.Turns?.length || 0 }} 轮 · 检测得分</template>
      <template v-else>
        {{ date(item.At) }} · {{ item.Name }} {{ item.Account ? '#' + item.Account : '· 新账号' }} ·
        {{ group }} / {{ item.Model }} · {{ item.Protocol }} ·
      </template>
      <b
        >{{ score(item) }}
        {{ item.Admission ? admissionLabels[item.Admission] : item.Excluded ? '未达标' : '' }}</b
      >
      <span v-if="item.AdmissionNote"> · {{ item.AdmissionNote }}</span>
      <span v-if="item.Error && item.Error !== item.AdmissionNote" class="bad">
        · {{ item.Owner ? owner[item.Owner] + ' · ' : '' }}{{ item.Error }}</span
      >
    </summary>
    <ConsistencyChecks v-if="!checksShown" :item="item" />
    <p>
      {{ item.Scheme }} · 版本 {{ item.Revision }} · 糖果{{ verdict[item.Candy] }} · {{ item.Calls }} 次请求 ·
      输入 {{ item.Input }} · 缓存 {{ item.Read }} · 输出 {{ item.Output }} ·
      {{ item.Unpriced ? '费用不完整' : '估算 $' + item.Cost.toFixed(5) }}
    </p>
    <p v-if="item.MinReuse != null">
      最低 {{ fmt(item.MinReuse, '%', 2) }} · 有效 {{ item.ReuseSamples }}/{{ item.Turns.length - 1 }} 轮
    </p>
    <p v-if="item.Similar?.length">与账号 {{ item.Similar.join('、') }} 指纹相似。</p>
    <div class="q-line">
      <span class="badge badge-primary" v-for="(v, k) in item.Data" :key="k">
        {{
          k === 'cache' && item.Data.duration == null
            ? '历史缓存沿用率 · %'
            : k === 'success'
              ? '报错率 · %'
              : metrics[k]
        }}
        · {{ (k === 'success' ? 100 - v : v).toFixed(2) }} · {{ item.Parts?.[k]?.toFixed(1) ?? '未计' }} 分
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
      本轮缓存率用本轮输入作分母。历史上下文复用率用上轮输入作分母，最高
      100%，只对有效续轮取平均。首轮、缺少读缓存量、输入缩短或请求失败时不计。
    </p>
    <div v-if="item.Turns?.length">
      <table class="q-turns">
        <thead>
          <tr>
            <th>轮次</th>
            <th>有效 / 可见首字 ms</th>
            <th>总耗时 ms</th>
            <th>输入 / 读缓存 / 输出</th>
            <th>本轮缓存率</th>
            <th>历史复用率</th>
            <th>输出速度 · t/s</th>
            <th>返回模型</th>
            <th>系统指纹摘要</th>
            <th>响应特征</th>
            <th>结果</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(t, i) in item.Turns" :key="i">
            <td class="col-span-full font-semibold">第 {{ i + 1 }} 轮</td>
            <td><small>有效 / 可见首字 ms</small>{{ t.First || '—' }} / {{ t.Visible || '—' }}</td>
            <td><small>总耗时 ms</small>{{ t.Duration || '—' }}</td>
            <td>
              <small>输入 / 读缓存 / 输出</small>{{ t.Input }} / {{ t.Read < 0 ? '未知' : t.Read }} /
              {{ t.Output }}
            </td>
            <td>
              <small>本轮缓存率</small>
              {{
                fmt(
                  !t.Error && t.Read >= 0 && t.Read <= t.Input ? percent(t.Read, t.Input) : undefined,
                  '%',
                  2,
                )
              }}
            </td>
            <td>
              <small>历史复用率</small>
              <template v-if="i === 0">首轮</template>
              <template v-else-if="t.Reuse != null">{{ fmt(t.Reuse, '%', 2) }}</template>
              <template v-else-if="t.Error">请求失败</template>
              <template v-else-if="t.Read < 0">未返回缓存量</template>
              <template v-else-if="t.Input > 0 && t.Input < item.Turns[i - 1].Input">输入缩短</template>
              <template v-else>—</template>
            </td>
            <td><small>输出速度 · t/s</small>{{ fmt(t.Rate > 0 && !t.Error ? t.Rate : undefined) }}</td>
            <td><small>返回模型</small>{{ t.Actual || '—' }}</td>
            <td><small>系统指纹摘要</small>{{ t.Fingerprint || '未提供' }}</td>
            <td class="col-span-full"><small>响应特征</small>{{ t.Pattern || '未记录' }}</td>
            <td class="col-span-full" :class="{ bad: t.Error }">
              {{ t.Error ? (owner[t.Owner] || '未知') + ' · ' + t.Error : '成功' }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </details>
</template>
