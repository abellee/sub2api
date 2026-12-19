<script setup lang="ts">
import { metrics, date, score, verdict, type Result } from '@/api/admin/quality'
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
      ·
      <span v-if="item.Error" class="bad"
        >{{ item.Owner ? owner[item.Owner] + ' · ' : '' }}{{ item.Error }}</span
      >
    </summary>
    <p>
      {{ item.Scheme }} · 版本 {{ item.Revision }} · 糖果{{ verdict[item.Candy] }} · {{ item.Calls }} 次请求 ·
      输入 {{ item.Input }} · 缓存 {{ item.Read }} · 输出 {{ item.Output }} ·
      {{ item.Unpriced ? '费用不完整' : '估算 $' + item.Cost.toFixed(5) }}
    </p>
    <p v-if="item.Similar?.length">与账号 {{ item.Similar.join('、') }} 指纹相似，请核对上游。</p>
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
    <div v-if="item.Turns?.length" class="table-container">
      <table class="table whitespace-nowrap">
        <thead>
          <tr>
            <th>轮次</th>
            <th>有效 / 可见首字 ms</th>
            <th>输入 / 读缓存 / 输出</th>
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
