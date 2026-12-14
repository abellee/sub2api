<script setup lang="ts">
/**
 * PrizeIcon —— 奖品类型图标（Heroicons outline 路径）。
 * balance = 钞票，redeem_code = 票券。
 */
import { ref, watch } from 'vue'
import { pointsAssetURL } from '@/api/pointsShop'

const props = defineProps<{
  type: 'balance' | 'ember_balance' | 'redeem_code' | 'item'
  coverAsset?: string
}>()
const failed = ref(false)
watch(() => props.coverAsset, () => { failed.value = false })
</script>

<template>
  <img v-if="type === 'item' && coverAsset && !failed" :src="pointsAssetURL(coverAsset)" alt="" class="object-contain" @error="failed = true" />
  <!-- Heroicons v2 outline: banknotes -->
  <svg
    v-else-if="type === 'balance' || type === 'ember_balance'"
    fill="none"
    viewBox="0 0 24 24"
    stroke-width="1.5"
    stroke="currentColor"
    aria-hidden="true"
  >
    <path
      stroke-linecap="round"
      stroke-linejoin="round"
      d="M2.25 18.75a60.07 60.07 0 0 1 15.797 2.101c.727.198 1.453-.342 1.453-1.096V18.75M3.75 4.5v.75A.75.75 0 0 1 3 6h-.75m0 0v-.375c0-.621.504-1.125 1.125-1.125H20.25M2.25 6v9m18-10.5v.75c0 .414.336.75.75.75h.75m-1.5-1.5h.375c.621 0 1.125.504 1.125 1.125v9.75c0 .621-.504 1.125-1.125 1.125h-.375m1.5-1.5H21a.75.75 0 0 0-.75.75v.75m0 0H3.75m0 0h-.375a1.125 1.125 0 0 1-1.125-1.125V15m1.5 1.5v-.75A.75.75 0 0 0 3 15h-.75M15 10.5a3 3 0 1 1-6 0 3 3 0 0 1 6 0Zm-1.5-3.75h.008v.008h-.008V6.75Zm0 7.5h.008v.008h-.008v-.008Zm-3 0h.008v.008h-.008v-.008Zm0-7.5h.008v.008h-.008V6.75Z"
    />
  </svg>
  <svg v-else-if="type === 'item'" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M12 3 3 7.5 12 12l9-4.5L12 3Zm-9 4.5v9L12 21l9-4.5v-9M12 12v9" /></svg>
  <!-- Heroicons v2 outline: ticket -->
  <svg
    v-else
    fill="none"
    viewBox="0 0 24 24"
    stroke-width="1.5"
    stroke="currentColor"
    aria-hidden="true"
  >
    <path
      stroke-linecap="round"
      stroke-linejoin="round"
      d="M16.5 6v.75m0 3v.75m0 3v.75m0 3V18m-9-5.25h5.25M7.5 15h3M3.375 5.25c-.621 0-1.125.504-1.125 1.125v3.026a2.999 2.999 0 0 1 0 5.298v3.026c0 .621.504 1.125 1.125 1.125h17.25c.621 0 1.125-.504 1.125-1.125v-3.026a2.999 2.999 0 0 1 0-5.298V6.375c0-.621-.504-1.125-1.125-1.125H3.375Z"
    />
  </svg>
</template>
