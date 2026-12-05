export const usageRequestTypes = ['ws_v2', 'live', 'stream', 'sync', 'cyber'] as const
export const usageBillingModes = ['token', 'per_request', 'image', 'video', 'content_safety'] as const

export const usageRequestTypeLabel = (value: string, t: (key: string) => string) => t('usage.' + (value === 'ws_v2' ? 'ws' : value))
export function usageBillingModeLabel(value: string, t: (key: string) => string) {
  const keys: Record<string, string> = { token: 'Token', per_request: 'PerRequest', image: 'Image', video: 'Video', content_safety: 'ContentSafety' }
  return t('admin.usage.billingMode' + keys[value])
}
