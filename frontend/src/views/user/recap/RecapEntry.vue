<template>
  <div v-if="!hidden" class="recap-entry" :class="{ compact }">
    <router-link to="/recap/2026"
      ><span>✦ 2026 灵感漂流记</span><span>查看我的年度报告 →</span></router-link
    >
    <button v-if="!compact" type="button" aria-label="关闭年度报告入口" @click="hide">×</button>
  </div>
</template>
<script setup lang="ts">
import { ref } from 'vue'
import { useAuthStore } from '@/stores/auth'
const props = defineProps<{ compact?: boolean }>()
const key = 'recap-2026-dismissed-' + useAuthStore().user?.id
const hidden = ref(!props.compact && localStorage.getItem(key) === '1')
function hide() {
  hidden.value = true
  localStorage.setItem(key, '1')
}
</script>
<style scoped>
.recap-entry {
  background: linear-gradient(110deg, #0e1743, #234b87 55%, #963f60);
  color: #fff9e8;
  border-radius: 16px;
  display: flex;
  align-items: center;
  padding: 0 16px;
}
a {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  flex: 1;
  padding: 17px 0;
  color: inherit;
}
span:first-child {
  font:
    600 21px Georgia,
    'Songti SC',
    SimSun,
    serif;
  letter-spacing: 1px;
}
span + span {
  color: #ffe2b0;
  font-size: 14px;
}
button {
  font-size: 22px;
  margin-left: 12px;
  padding: 6px;
}
.compact a {
  padding: 10px 0;
}
.compact span:first-child {
  font-size: 16px;
}
@media (max-width: 580px) {
  .recap-entry a {
    flex-direction: column;
    align-items: start;
  }
}
</style>
