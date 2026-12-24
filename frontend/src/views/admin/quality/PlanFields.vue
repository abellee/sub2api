<script setup lang="ts">
import type { Plan, Scheme } from '@/api/admin/quality'
const plan = defineModel<Plan>({ required: true })
defineProps<{ schemes: Scheme[] }>()
</script>
<template>
  <div class="q-grid">
    <label>
      模型
      <input class="input" v-model.trim="plan.Model" placeholder="输入分组使用的模型名" />
    </label>
    <label>
      接口
      <select class="input pr-9" v-model="plan.Protocol">
        <option value="responses">Responses</option>
        <option value="chat">Chat Completions</option>
      </select>
    </label>
    <label>
      推理强度
      <select class="input pr-9" v-model="plan.Effort">
        <option value="">跟随上游</option>
        <option v-for="e in ['none', 'minimal', 'low', 'medium', 'high', 'xhigh']" :key="e">{{ e }}</option>
      </select>
    </label>
    <label>
      评分方案
      <select class="input pr-9" v-model="plan.Scheme">
        <option v-for="s in schemes" :key="s.Name" :value="s.Name">{{ s.Name }}</option>
      </select>
    </label>
    <label v-if="!plan.PassiveOnly">
      糖果测试 · 首先执行
      <select class="input pr-9" v-model="plan.Candy">
        <option value="off">不检测</option>
        <option value="ignore">答错忽略，继续检测</option>
        <option value="score">答错计分，继续检测</option>
        <option value="exclude">答错标记未通过，结束本次检测</option>
      </select>
    </label>
    <div v-if="!plan.PassiveOnly">
      <label><input v-model="plan.Dubias" type="checkbox" class="q-check" />Dubias 指纹检测</label>
      <small>每次额外请求 3 次，采样与普通对话分开计费。仅在本地分析。</small>
    </div>
    <label v-if="!plan.PassiveOnly">
      准入和复测最低分
      <input class="input" type="number" min="0" max="100" v-model.number="plan.Pass" />
    </label>
    <label v-if="!plan.PassiveOnly">
      对话轮次
      <input class="input" type="number" min="1" step="1" v-model.number="plan.Rounds" />
      <small v-if="plan.Rounds === 1">单轮无法比较续轮缓存。</small>
    </label>
    <label>
      {{ plan.PassiveOnly ? '对比输入长度' : '前缀长度' }}
      <select class="input pr-9" v-model="plan.Tokens">
        <option v-for="n in [2048, 8192, 16384, 32768, 65536, 131072]" :key="n" :value="n">
          约 {{ n / 1024 }}K tokens
        </option>
      </select>
    </label>
    <template v-if="!plan.PassiveOnly">
      <label v-if="plan.Rounds > 1">
        轮间等待 · 秒
        <input class="input" type="number" min="0" max="300" v-model.number="plan.Delay" />
      </label>
      <label v-if="plan.Rounds > 2">
        末轮等待 · 秒
        <input class="input" type="number" min="0" max="600" v-model.number="plan.Hold" />
      </label>
      <label v-for="(name, i) in ['普通输入', '缓存读取', '输出']" :key="i">
        {{ name }} · $ / 百万 token
        <input class="input" type="number" step="0.01" min="0" v-model.number="plan.Prices[i]" />
      </label>
    </template>
  </div>
</template>
