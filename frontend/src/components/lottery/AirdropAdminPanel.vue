<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ConfigProvider as AConfigProvider, DatePicker as ADatePicker, TimePicker as ATimePicker, theme } from 'ant-design-vue'
import zhCN from 'ant-design-vue/es/locale/zh_CN'
import 'dayjs/locale/zh-cn'
import { useTheme } from '@/composables/useTheme'
import { beijingToday } from '@/utils/beijingTime'
import { fetchManagedItems, pointsAssetURL, uploadPointsAsset, type ManagedItem } from '@/api/pointsShop'
import { listAdminAirdrops, saveAirdrop, deleteAirdrop, validAirdrop, type AirdropConfig } from '@/api/airdrop'
import type { LotteryClient } from '@/api/lotteryClient'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AirdropEffect from './airdrop/AirdropEffect.vue'
import AirdropPreview from './airdrop/AirdropPreview.vue'
import AirdropAudiencePicker from './airdrop/AirdropAudiencePicker.vue'
import { airdropEffects, resolveAirdropEffect } from './airdrop/effects'

const props = defineProps<{ client: LotteryClient }>()
const { isDark } = useTheme()
const antTheme = computed(() => ({ algorithm: isDark.value ? theme.darkAlgorithm : theme.defaultAlgorithm, token: { zIndexPopupBase: 2300 } }))
const list = ref<AirdropConfig[]>([]), items = ref<ManagedItem[]>([])
const loading = ref(false), busy = ref(false), error = ref(''), formError = ref(''), open = ref(false), deleting = ref<AirdropConfig | null>(null)
const itemsLoading = ref(false), itemsError = ref('')
const blank = (): AirdropConfig => ({ id: 0, name: '', enabled: false, effect: 'classic', audience: 'all', user_ids: [], mode: 'daily', date: beijingToday(), start_time: '09:00', end_time: '18:00', stay_seconds: 60, notify_start: [], notify_end: [], prizes: [{ item_id: 0, name: '', quantity: 1, probability: 1000000 }] })
const form = ref(blank())
const previewKey = ref(0)
const previewOpen = ref(false), previewEffect = ref('classic')
const previewImage = ref(''), assetUploading = ref(false), assetError = ref('')
const previewPrize = ref<{ item_id: number; quantity: number }>()
const previewItem = computed(() => previewPrize.value ? items.value.find(item => item.id === previewPrize.value!.item_id) : items.value[0])
function preview(effect?: string, image?: string, prize?: { item_id: number; quantity: number }) { previewEffect.value = resolveAirdropEffect(effect); previewImage.value = image ? pointsAssetURL(image) : ''; previewPrize.value = prize; previewOpen.value = true }
async function uploadImage(event: Event) {
  const input = event.target as HTMLInputElement, file = input.files?.[0]
  if (!file) return
  assetError.value = ''
  if (!['image/png', 'image/jpeg'].includes(file.type) || file.size > 8 * 1024 * 1024) { assetError.value = '请选择不超过 8 MB 的 PNG 或 JPEG 图片'; input.value = ''; return }
  assetUploading.value = true
  try { const asset = await uploadPointsAsset(file, 'icon'); if (asset.kind !== 'image') throw new Error('请选择 PNG 或 JPEG 图片'); form.value.lid_image_asset = asset.id; previewKey.value++ }
  catch (e) { assetError.value = e instanceof Error ? e.message : '图片上传失败' }
  finally { assetUploading.value = false; input.value = '' }
}
function changeAudience() {
  form.value.user_ids = []
  if (form.value.audience === 'users') {
    form.value.notify_start = form.value.notify_start.filter(channel => channel !== 'group')
    form.value.notify_end = form.value.notify_end.filter(channel => channel !== 'group')
  }
}
const probabilityTotal = computed(() => form.value.prizes.reduce((sum, p) => sum + p.probability, 0) / 10000)
async function loadAirdrops() {
  loading.value = true; error.value = ''
  try { list.value = (await listAdminAirdrops(props.client)).airdrops }
  catch (e) { error.value = e instanceof Error ? e.message : '加载失败' } finally { loading.value = false }
}
async function loadItems() {
  if (itemsLoading.value) return
  itemsLoading.value = true; itemsError.value = ''
  try { items.value = await fetchManagedItems(true) }
  catch (e) { itemsError.value = e instanceof Error ? e.message : '加载失败' } finally { itemsLoading.value = false }
}
async function load() { await Promise.all([loadAirdrops(), loadItems()]) }
function edit(c?: AirdropConfig) { form.value = c ? { ...blank(), ...JSON.parse(JSON.stringify(c)), effect: resolveAirdropEffect(c.effect) } : blank(); previewKey.value++; formError.value = ''; assetError.value = ''; open.value = true }
async function save() {
  if (!validAirdrop(form.value) || busy.value || assetUploading.value) return
  busy.value = true; formError.value = ''
  try { await saveAirdrop(props.client, { ...form.value, name: form.value.name.trim() }); open.value = false; await load() }
  catch (e) { formError.value = e instanceof Error ? e.message : '保存失败' } finally { busy.value = false }
}
async function toggle(c: AirdropConfig) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await saveAirdrop(props.client, { ...c, enabled: !c.enabled }); await load() } catch (e) { error.value = e instanceof Error ? e.message : '保存失败' } finally { busy.value = false }
}
async function remove() {
  if (!deleting.value || busy.value) return
  busy.value = true; error.value = ''
  try { await deleteAirdrop(props.client, deleting.value.id); deleting.value = null; await load() } catch (e) { error.value = e instanceof Error ? e.message : '删除失败' } finally { busy.value = false }
}
onMounted(load)
</script>

<template>
  <section class="space-y-5" data-testid="airdrop-admin">
    <div class="flex flex-wrap items-center justify-between gap-3"><div><h2 class="text-lg font-semibold">空投</h2><p class="mt-1 text-sm text-gray-500">在设定时间范围内投放 TokenFree 资源补给，可面向全部或指定用户；每位用户每期可开启一次。</p></div><div class="flex gap-2"><button type="button" class="btn btn-secondary" @click="preview('military')">预览空投特效</button><button type="button" class="btn btn-primary" @click="edit()">新增空投</button></div></div>
    <p v-if="error" role="alert" class="text-sm text-red-600">空投列表加载失败：{{ error }} <button type="button" class="underline" @click="loadAirdrops">重试</button></p>
    <p v-if="loading" role="status">加载中…</p>
    <p v-else-if="!error && !list.length" class="card p-6 text-sm text-gray-500">暂无空投。</p>
    <article v-for="c in list" :key="c.id" class="card space-y-3 p-5">
      <div class="flex justify-between gap-3"><h3 class="font-medium">{{ c.name }}</h3><span class="text-sm" :class="c.enabled ? 'text-green-600' : 'text-gray-500'">{{ c.enabled ? '已启用' : '已停用' }}</span></div>
      <p class="text-sm text-gray-500">{{ c.mode === 'daily' ? '每天' : c.date }} {{ c.start_time }}–{{ c.end_time }} 随机开启 · 停留 {{ c.stay_seconds }} 秒 · 北京时间</p>
      <p class="text-sm text-gray-500">特效：{{ airdropEffects.find(effect => effect.id === resolveAirdropEffect(c.effect))?.name }}</p>
      <p class="text-sm text-gray-500">投放范围：{{ c.audience === 'users' ? `指定 ${c.user_ids?.length || 0} 位用户` : '全部用户' }}</p>
      <p v-for="p in c.prizes" :key="p.item_id" class="text-sm">{{ p.name }} ×{{ p.quantity }} · {{ p.probability / 10000 }}%</p>
      <div class="flex flex-wrap gap-2"><button type="button" class="btn btn-secondary btn-sm" @click="preview(c.effect, c.lid_image_asset, c.prizes[0])">预览特效</button><button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="edit(c)">编辑</button><button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="toggle(c)">{{ c.enabled ? '停用' : '启用' }}</button><button type="button" class="btn btn-secondary btn-sm text-red-600" :disabled="busy" @click="deleting = c">删除</button></div>
    </article>
    <BaseDialog :show="open" :title="form.id ? '编辑空投' : '新增空投'" width="medium-wide" :close-on-escape="!busy && !assetUploading && !previewOpen" :show-close-button="!busy && !assetUploading" @close="!busy && !assetUploading && (open = false)">
      <form class="space-y-4" data-testid="airdrop-form" @submit.prevent="save">
        <label class="block"><span class="input-label">名称</span><input v-model="form.name" aria-label="空投名称" class="input" maxlength="100" :disabled="busy" required /></label>
        <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
          <legend class="px-1 text-sm font-medium">空投特效</legend>
          <label class="block"><span class="input-label">展示样式</span><select v-model="form.effect" aria-label="空投特效" class="input" :disabled="busy"><option v-for="effect in airdropEffects" :key="effect.id" :value="effect.id">{{ effect.name }}</option></select></label>
          <p class="text-xs text-gray-500">{{ airdropEffects.find(effect => effect.id === form.effect)?.description }}</p>
          <div v-if="open" class="mx-auto max-w-xs rounded-xl bg-gradient-to-b from-slate-600 to-stone-700 p-2" data-testid="airdrop-effect-preview"><AirdropEffect :key="`${form.effect}-${previewKey}`" :effect="form.effect" :lid-image-url="form.lid_image_asset ? pointsAssetURL(form.lid_image_asset) : ''" /></div>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="previewKey++">重播特效</button>
          <button type="button" class="btn btn-secondary btn-sm ml-2" @click="preview(form.effect, form.lid_image_asset, form.prizes[0])">放大预览</button>
        </fieldset>
        <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700"><legend class="px-1 text-sm font-medium">箱盖内侧图片</legend><input type="file" accept="image/png,image/jpeg" aria-label="上传空投箱盖图片" :disabled="busy || assetUploading" @change="uploadImage" /><p class="text-xs text-gray-500">开箱后显示在箱盖内侧。支持 PNG、JPEG，最大 8 MB，边长不超过 4096 像素；图片会完整展示。</p><p v-if="assetUploading" role="status" class="text-sm text-gray-500">图片上传中…</p><p v-if="assetError" role="alert" class="text-sm text-red-600">{{ assetError }}</p><div v-if="form.lid_image_asset" class="flex items-center gap-3"><img :src="pointsAssetURL(form.lid_image_asset)" alt="箱盖内侧图片预览" class="h-28 max-w-full rounded-lg object-contain" /><button type="button" class="btn btn-secondary btn-sm" :disabled="busy || assetUploading" @click="form.lid_image_asset = ''; previewKey++">移除图片</button></div></fieldset>
        <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700"><legend class="px-1 text-sm font-medium">空投接收用户</legend><label class="block"><span class="input-label">投放范围</span><select v-model="form.audience" aria-label="空投投放范围" class="input" :disabled="busy" @change="changeAudience"><option value="all">全部用户</option><option value="users">指定用户</option></select></label><AirdropAudiencePicker v-if="form.audience === 'users'" :model-value="form.user_ids || []" @update:model-value="form.user_ids = $event" :client="client" :disabled="busy" /><p v-if="form.audience === 'users'" class="text-xs text-gray-500">到投放时间后，仅所选用户会看到并可领取空投。指定用户空投仅支持浏览器通知。</p></fieldset>
        <label class="flex items-center gap-2 text-sm"><input v-model="form.enabled" type="checkbox" :disabled="busy" />启用空投</label>
        <label class="block"><span class="input-label">重复方式</span><select v-model="form.mode" aria-label="空投重复方式" class="input" :disabled="busy"><option value="daily">每天</option><option value="once">单次</option></select></label>
        <AConfigProvider :locale="zhCN" :theme="antTheme">
          <div class="grid gap-3 sm:grid-cols-2">
            <label v-if="form.mode === 'once'" class="sm:col-span-2"><span class="input-label">日期</span><ADatePicker class="w-full" aria-label="空投日期" :value="form.date" value-format="YYYY-MM-DD" :allow-clear="false" :disabled="busy" @change="form.date = String($event || '')" /></label>
            <label><span class="input-label">最早开启时间</span><ATimePicker class="w-full" :value="form.start_time" value-format="HH:mm" format="HH:mm" :allow-clear="false" :disabled="busy" @change="form.start_time = String($event || '')" /></label>
            <label><span class="input-label">最晚开启时间</span><ATimePicker class="w-full" :value="form.end_time" value-format="HH:mm" format="HH:mm" :allow-clear="false" :disabled="busy" @change="form.end_time = String($event || '')" /></label>
          </div>
        </AConfigProvider>
        <p class="text-xs text-gray-500">按北京时间随机确定开启时刻，最早时间包含、最晚时间不包含。结束早于开始表示跨午夜；开启后按停留时长结束。</p>
        <label class="block"><span class="input-label">停留时长（秒）</span><input v-model.number="form.stay_seconds" aria-label="空投停留时长" type="number" class="input" min="1" max="604800" step="1" :disabled="busy" required /></label>
        <fieldset class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700"><legend class="px-1 text-sm font-medium">通知</legend><div v-for="stage in (['notify_start', 'notify_end'] as const)" :key="stage" class="flex flex-wrap items-center gap-4 text-sm"><span>{{ stage === 'notify_start' ? '空投开始时' : '空投消失时' }}</span><label class="flex items-center gap-2"><input v-model="form[stage]" type="checkbox" value="browser" :aria-label="stage === 'notify_start' ? '开始浏览器通知' : '消失浏览器通知'" :disabled="busy" />浏览器通知</label><label class="flex items-center gap-2"><input v-model="form[stage]" type="checkbox" value="group" :aria-label="stage === 'notify_start' ? '开始群通知' : '消失群通知'" :disabled="busy || form.audience === 'users'" />群通知</label></div></fieldset>
        <fieldset class="space-y-3"><legend class="mb-2 text-sm font-medium">补给资源与出现概率</legend>
          <p v-if="itemsLoading" role="status" class="text-sm text-gray-500">道具库加载中…</p>
          <p v-else-if="itemsError" role="alert" class="text-sm text-red-600">道具库加载失败：{{ itemsError }} <button type="button" class="underline" :disabled="busy" @click="loadItems">重试加载道具</button></p>
          <p v-else-if="!items.length" class="text-sm text-gray-500">暂无已启用道具，请先到道具管理中配置。</p>
          <div v-for="(p, index) in form.prizes" :key="index" class="grid items-end gap-3 rounded-xl border border-gray-200 p-3 dark:border-dark-700 sm:grid-cols-[1fr_100px_110px_auto]" data-testid="airdrop-prize-row"><label><span class="input-label">道具</span><select v-model.number="p.item_id" aria-label="空投道具" class="input" :disabled="busy || itemsLoading" @change="p.name = items.find(i => i.id === p.item_id)?.name || ''"><option :value="0" disabled>请选择道具</option><option v-if="p.item_id && !items.some(item => item.id === p.item_id)" :value="p.item_id" disabled>{{ p.name }}（不可用）</option><option v-for="item in items" :key="item.id" :value="item.id">{{ item.name }}</option></select></label><label><span class="input-label">数量</span><input v-model.number="p.quantity" aria-label="空投道具数量" type="number" class="input" min="1" max="1000000" step="1" :disabled="busy" /></label><label><span class="input-label">概率（%）</span><input :value="p.probability / 10000" aria-label="空投资源概率" type="number" class="input" min="0" max="100" step="0.0001" :disabled="busy" @input="p.probability = ($event.target as HTMLInputElement).value === '' ? NaN : Math.round(Number(($event.target as HTMLInputElement).value) * 10000)" /></label><button type="button" class="btn btn-secondary" :disabled="busy" @click="form.prizes.splice(index, 1)">删除</button></div>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || form.prizes.length >= 20" @click="form.prizes.push({ item_id: 0, name: '', quantity: 1, probability: 0 })">添加道具</button>
          <p class="text-xs" :class="probabilityTotal > 100 ? 'text-red-600' : 'text-gray-500'">概率合计 {{ probabilityTotal }}%，其余为空箱。每次最多领取一种资源，每位用户每期一次。</p>
        </fieldset>
        <p v-if="formError" role="alert" class="text-sm text-red-600">{{ formError }}</p>
        <div class="flex justify-end gap-3"><button type="button" class="btn btn-secondary" :disabled="busy || assetUploading" @click="open = false">取消</button><button type="submit" class="btn btn-primary" :disabled="busy || assetUploading || !validAirdrop(form)">{{ busy ? '保存中…' : '保存' }}</button></div>
      </form>
    </BaseDialog>
    <AirdropPreview :show="previewOpen" :effect="previewEffect" :lid-image-url="previewImage" :reward-item="previewItem" :reward-quantity="previewPrize?.quantity" @close="previewOpen = false" />
    <BaseDialog :show="!!deleting" title="删除空投" width="narrow" :show-close-button="!busy" :close-on-escape="!busy" @close="!busy && (deleting = null)"><p>确认删除「{{ deleting?.name }}」？正在展示的该空投也会停止。</p><template #footer><button type="button" class="btn btn-secondary" :disabled="busy" @click="deleting = null">取消</button><button type="button" class="btn btn-danger" :disabled="busy" @click="remove">删除</button></template></BaseDialog>
  </section>
</template>
