<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { listEmberParticipants, type EmberParticipantPage } from '@/api/airdrop'
import type { LotteryClient } from '@/api/lotteryClient'
import Pagination from '@/components/common/Pagination.vue'
import '@/styles/key-dialog.css'
const props=defineProps<{ emberId:number; client:LotteryClient }>()
const page=ref(1),loading=ref(false),error=ref('')
const result=ref<EmberParticipantPage>({items:[],total:0,page:1,page_size:20});let version=0
async function load(){const current=++version;loading.value=true;error.value='';try{const data=await listEmberParticipants(props.client,props.emberId,page.value);if(current===version)result.value=data}catch(e){if(current===version)error.value=e instanceof Error?e.message:'参与明细加载失败'}finally{if(current===version)loading.value=false}}
watch(()=>props.emberId,()=>{page.value=1});watch([page,()=>props.emberId],load,{immediate:true});onBeforeUnmount(()=>{version++})
function money(cents:number){return (cents/100).toLocaleString('en-US',{style:'currency',currency:'USD'})}
function date(value:string){return new Date(value).toLocaleString('zh-CN',{dateStyle:'short',timeStyle:'short'})}
</script>
<template>
<section class="key-dialog ember-participants" aria-label="余烬回响参与明细" :aria-busy="loading">
<div class="participants-toolbar"><p>本场开启过宝箱的用户 · 共 {{ result.total }} 人</p><button type="button" class="btn key-dialog-button key-dialog-cancel" :disabled="loading" @click="load">刷新</button></div>
<p v-if="loading" role="status" class="participants-state">加载中…</p><p v-else-if="error" role="alert" class="participants-state">{{ error }} <button type="button" class="underline" @click="load">重试</button></p>
<template v-else><p v-if="!result.total" class="participants-state">尚无余烬被唤醒。</p><div v-else class="participants-table"><table><thead><tr><th>用户邮箱</th><th>开启次数</th><th>累计金额</th><th>最近开启时间</th></tr></thead><tbody><tr v-for="user in result.items" :key="user.user_id"><td class="identity">{{ user.email || `用户 ${user.user_id}` }}</td><td class="count">{{ user.open_count }}</td><td class="count">{{ money(user.amount_cents) }}</td><td class="time">{{ date(user.last_opened_at) }}</td></tr></tbody></table></div><Pagination v-if="result.total > 20" :page="page" :total="result.total" :page-size="20" :show-page-size-selector="false" @update:page="page=$event" /></template>
</section>
</template>
<style scoped>
.ember-participants{color:var(--key-form-ink);font-size:13px}.participants-toolbar{display:flex;align-items:center;justify-content:space-between;gap:12px;margin-bottom:16px}.participants-toolbar p,.participants-state{color:var(--key-form-muted);font-size:12px;line-height:1.8}.participants-state{padding:28px 0;text-align:center}.participants-state[role=alert]{color:#e5484d}.participants-table{overflow:auto;margin-bottom:16px}table{width:100%;text-align:left}th{padding:12px;color:var(--key-form-muted);font-size:12px;font-weight:500;border-bottom:1px solid var(--key-form-line);white-space:nowrap}td{padding:14px 12px;border-bottom:1px solid var(--key-form-line)}.identity{min-width:190px;overflow-wrap:anywhere}.count,.time{font-variant-numeric:tabular-nums;white-space:nowrap;text-align:right}
</style>
