<script setup lang="ts">
import { RouterView, useRouter, useRoute } from 'vue-router'
import { computed, onMounted, onBeforeUnmount, watch } from 'vue'
import MailCaptchaDialog from '@/components/auth/MailCaptchaDialog.vue'
import Toast from '@/components/common/Toast.vue'
import NavigationProgress from '@/components/common/NavigationProgress.vue'
import AdminComplianceDialog from '@/components/admin/AdminComplianceDialog.vue'
import { resolveRouteDocumentTitle } from '@/router/title'
import AnnouncementPopup from '@/components/common/AnnouncementPopup.vue'
import PageNotificationStack from '@/components/common/PageNotificationStack.vue'
import PersistentRemoteWidgets from '@/components/common/PersistentRemoteWidgets.vue'
import LotteryPromptHost from '@/components/lottery/LotteryPromptHost.vue'
import ItemUseAnimationHost from '@/components/user/ItemUseAnimationHost.vue'
import UserPointsHost from '@/components/user/UserPointsHost.vue'
import { useAppStore, useAuthStore, useSubscriptionStore, useAnnouncementStore, useAdminComplianceStore, useAdminSettingsStore } from '@/stores'
import { getSetupStatus } from '@/api/setup'
import { updateFavicon } from '@/utils/branding'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { startMenuStatusPolling, stopMenuStatusPolling } from '@/composables/useMenuStatus'
import { refreshUserItems, setUserItemsIdentity } from '@/composables/useUserItems'
import { refreshUserPoints, setUserPointsIdentity } from '@/composables/useUserPoints'
import { refreshDailyCheckIn, setDailyCheckInIdentity } from '@/composables/useDailyCheckIn'

const router = useRouter()
const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()
const subscriptionStore = useSubscriptionStore()
const announcementStore = useAnnouncementStore()
const adminComplianceStore = useAdminComplianceStore()
const adminSettingsStore = useAdminSettingsStore()
const USER_REFRESH_MIN_INTERVAL_MS = 5000
let lastUserRefreshAt = 0
let userRefreshInFlight: Promise<unknown> | null = null

watch(() => authStore.isAuthenticated ? authStore.user?.id ?? null : null, id => { setUserPointsIdentity(id); setUserItemsIdentity(id) }, { immediate: true, flush: 'sync' })
watch(() => authStore.isAuthenticated ? authStore.user?.id ?? null : null, setDailyCheckInIdentity, { immediate: true, flush: 'sync' })

function updateDocumentTitle() {
  const customMenuItems = [
    ...(appStore.cachedPublicSettings?.custom_menu_items ?? []),
    ...(authStore.isAdmin ? adminSettingsStore.customMenuItems : []),
  ]
  document.title = resolveRouteDocumentTitle(route, appStore.siteName, customMenuItems, {
    billingMode: resolveSiteBillingMode(appStore.cachedPublicSettings),
  })
}

// Watch for site settings changes and update favicon/title
watch(
  () => appStore.siteLogo,
  (newLogo) => {
    if (newLogo) {
      updateFavicon(newLogo)
    }
  },
  { immediate: true }
)

watch(
  [
    () => route.fullPath,
    () => route.meta.title,
    () => route.meta.titleKey,
    () => appStore.siteName,
    () => appStore.cachedPublicSettings?.custom_menu_items,
    () => appStore.cachedPublicSettings?.subscription_enabled,
    () => appStore.cachedPublicSettings?.payment_balance_disabled,
    () => authStore.isAdmin,
    () => adminSettingsStore.customMenuItems,
  ],
  updateDocumentTitle,
  { deep: true }
)

// Watch for authentication state and manage subscription data + announcements
function onVisibilityChange() {
  if (document.visibilityState === 'visible' && authStore.isAuthenticated) {
    announcementStore.fetchAnnouncements()
    void refreshUserPoints()
    void refreshUserItems()
    void refreshDailyCheckIn()
  }
}

function refreshCurrentUserAfterNavigation() {
  if (!authStore.isAuthenticated || userRefreshInFlight) return

  const now = Date.now()
  if (now - lastUserRefreshAt < USER_REFRESH_MIN_INTERVAL_MS) return
  lastUserRefreshAt = now
  void refreshUserPoints()
  void refreshUserItems()

  userRefreshInFlight = authStore.refreshUser()
    .catch((error) => {
      console.error('Failed to refresh current user after navigation:', error)
    })
    .finally(() => {
      userRefreshInFlight = null
    })
}

function onAdminComplianceRequired(event: Event) {
  const detail = (event as CustomEvent<Record<string, string>>).detail || {}
  adminComplianceStore.requireAcknowledgement(detail)
}

// 订阅功能开关（opt-out）。关闭后不再预加载/轮询订阅接口；开关在登录后才到达时补启动，反向则清空。
const subscriptionFeatureEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))

function startSubscriptionSync() {
  subscriptionStore.fetchActiveSubscriptions().catch((error) => {
    console.error('Failed to preload subscriptions:', error)
  })
  subscriptionStore.startPolling()
}

watch(subscriptionFeatureEnabled, (enabled) => {
  if (!authStore.isAuthenticated) return
  if (enabled) {
    startSubscriptionSync()
  } else {
    subscriptionStore.clear()
  }
})

watch(
  () => authStore.isAuthenticated,
  (isAuthenticated, oldValue) => {
    if (isAuthenticated) {
      if (authStore.isAdmin) {
        adminComplianceStore.fetchStatus().catch((error) => {
          console.error('Failed to fetch admin compliance status:', error)
        })
      }

      // User logged in: preload subscriptions and start polling (skipped when the
      // subscription feature is switched off; see the flag watcher below)
      if (subscriptionFeatureEnabled.value) {
        startSubscriptionSync()
      }

      // Announcements: new login vs page refresh restore
      if (oldValue === false) {
        // New login: delay 3s then force fetch
        setTimeout(() => announcementStore.fetchAnnouncements(true), 3000)
      } else {
        // Page refresh restore (oldValue was undefined)
        announcementStore.fetchAnnouncements()
      }

      // Register visibility change listener
      document.addEventListener('visibilitychange', onVisibilityChange)
      startMenuStatusPolling()
    } else {
      // User logged out: clear data and stop polling
      subscriptionStore.clear()
      announcementStore.reset()
      adminComplianceStore.reset()
      stopMenuStatusPolling()
      document.removeEventListener('visibilitychange', onVisibilityChange)
    }
  },
  { immediate: true }
)

// Route changes refresh balance-bearing user data at most once every five seconds.
const removeRouteAfterEach = router.afterEach(() => {
  if (authStore.isAuthenticated) {
    announcementStore.fetchAnnouncements()
    refreshCurrentUserAfterNavigation()
  }
})

onBeforeUnmount(() => {
  setUserPointsIdentity(null)
  setUserItemsIdentity(null)
  setDailyCheckInIdentity(null)
  stopMenuStatusPolling()
  removeRouteAfterEach()
  document.removeEventListener('visibilitychange', onVisibilityChange)
  window.removeEventListener('admin-compliance-required', onAdminComplianceRequired)
})

onMounted(async () => {
  window.addEventListener('admin-compliance-required', onAdminComplianceRequired)

  // Check if setup is needed
  try {
    const status = await getSetupStatus()
    if (status.needs_setup && route.path !== '/setup') {
      router.replace('/setup')
      return
    }
  } catch {
    // If setup endpoint fails, assume normal mode and continue
  }

  // Load public settings into appStore (will be cached for other components)
  await appStore.fetchPublicSettings()

  // Re-resolve document title now that site settings are available
  updateDocumentTitle()
})
</script>

<template>
  <NavigationProgress />
  <RouterView />
  <ItemUseAnimationHost v-if="authStore.isAuthenticated" />
  <UserPointsHost v-if="authStore.isAuthenticated" />
  <PersistentRemoteWidgets v-if="authStore.isAuthenticated" />
  <!-- 抽奖 / 任务推送连接挂在根上。菜单切换只换 RouterView，这条连接保持不动。 -->
  <LotteryPromptHost v-if="authStore.isAuthenticated" :key="authStore.user?.id" :user-id="authStore.user?.id" />
  <PageNotificationStack />
  <MailCaptchaDialog :key="route.fullPath" />
  <Toast />
  <AnnouncementPopup />
  <AdminComplianceDialog />
</template>
