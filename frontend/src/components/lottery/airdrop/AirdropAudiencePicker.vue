<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { adminSearchUsers, type SearchedUser } from '@/api/lottery'
import type { LotteryClient } from '@/api/lotteryClient'
const props = defineProps<{ client: LotteryClient; modelValue: number[]; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [number[]] }>()
const query = ref(''), results = ref<SearchedUser[]>([]), names = ref<Record<number, string>>({})
const loading = ref(false), error = ref(''), searched = ref(false)
let request = 0
async function search() {
  const term = query.value.trim(), current = ++request
  if (!term) { results.value = []; return }
  loading.value = true; error.value = ''; searched.value = false
  try {
    const users = await adminSearchUsers(props.client, term)
    if (current !== request) return
    results.value = users; searched.value = true
    for (const user of users) names.value[user.id] = user.username ? `${user.username} · ${user.email}` : user.email
  } catch (e) { if (current === request) error.value = e instanceof Error ? e.message : '用户搜索失败' }
  finally { if (current === request) loading.value = false }
}
function add(id: number) {
  if (!props.disabled && !props.modelValue.includes(id) && props.modelValue.length < 500) emit('update:modelValue', [...props.modelValue, id])
}
onBeforeUnmount(() => { request++ })
</script>
<template>
  <div class="space-y-3" data-testid="airdrop-audience-picker">
    <div class="flex gap-2"><input v-model="query" class="input min-w-0 flex-1" aria-label="搜索空投接收用户" placeholder="输入邮箱或用户名" :disabled="disabled" @keydown.enter.prevent="search" /><button type="button" class="btn btn-secondary" :disabled="disabled || loading || !query.trim()" @click="search">{{ loading ? '搜索中…' : '搜索用户' }}</button></div>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <ul v-if="results.length" class="max-h-44 overflow-y-auto rounded-lg border border-gray-200 p-2 dark:border-dark-700"><li v-for="user in results" :key="user.id"><button type="button" class="w-full rounded-lg p-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700" :disabled="disabled || modelValue.includes(user.id) || modelValue.length >= 500" @click="add(user.id)">{{ names[user.id] }} · #{{ user.id }} {{ modelValue.includes(user.id) ? '（已选择）' : '' }}</button></li></ul>
    <p v-else-if="searched" class="text-sm text-gray-500">未找到匹配用户。</p>
    <div class="flex flex-wrap gap-2"><button v-for="id in modelValue" :key="id" type="button" class="rounded-lg bg-primary-500/10 px-3 py-1 text-xs text-primary-600" :disabled="disabled" :aria-label="`移除空投用户 ${id}`" @click="emit('update:modelValue', modelValue.filter(value => value !== id))">{{ names[id] || `用户 #${id}` }} ×</button></div>
    <p class="text-xs text-gray-500">已选择 {{ modelValue.length }} / 500 位用户；仅这些用户会收到本期空投。</p>
  </div>
</template>
