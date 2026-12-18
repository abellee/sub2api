<template>
  <strong class="new-group-badge">{{ t('keys.newGroup') }}</strong>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
</script>

<style scoped>
.new-group-badge {
  position: absolute;
  top: 0;
  left: 0;
  padding: 1px 5px;
  border-radius: 8px 0 7px 0;
  background: #4652df;
  color: #fff;
  font-size: 10px;
  font-weight: 600;
  line-height: 12px;
  white-space: nowrap;
  pointer-events: none;
}
.dark .new-group-badge {
  background: #9aabff;
  color: #161b33;
}
</style>
