<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useAuthStore } from '@/stores'
import { CLOSE_USER_ITEMS_EVENT } from '@/utils/itemAnimation'
import { OPEN_USER_RESOURCE_EVENT } from '@/composables/userResourceEvents'
import { updateUserPoints } from '@/composables/useUserPoints'
import PointsModal from './PointsModal.vue'
import UserItemsModal from './UserItemsModal.vue'

const authStore = useAuthStore()
const user = computed(() => authStore.user)
const pointsOpen = ref(false)
const itemsOpen = ref(false)
function openResource(event: Event) {
  if ((event as CustomEvent).detail === 'points' && user.value) { pointsOpen.value = true; itemsOpen.value = false }
  if ((event as CustomEvent).detail === 'items' && user.value) { itemsOpen.value = true; pointsOpen.value = false }
}
watch(() => user.value?.id, () => { pointsOpen.value = false; itemsOpen.value = false })
function closeItems() { itemsOpen.value = false }
onMounted(() => window.addEventListener(CLOSE_USER_ITEMS_EVENT, closeItems))
onBeforeUnmount(() => window.removeEventListener(CLOSE_USER_ITEMS_EVENT, closeItems))
onMounted(() => window.addEventListener(OPEN_USER_RESOURCE_EVENT, openResource))
onBeforeUnmount(() => window.removeEventListener(OPEN_USER_RESOURCE_EVENT, openResource))
</script>

<template>
  <PointsModal v-if="user" :show="pointsOpen" :user-id="user.id" @close="pointsOpen = false" @loaded="updateUserPoints($event, user.id)" />
  <UserItemsModal v-if="user && itemsOpen" :show="itemsOpen" :user-id="user.id" @close="itemsOpen = false" />
</template>
