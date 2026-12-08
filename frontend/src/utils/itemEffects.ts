export const itemEffectKinds = ['grant_points', 'grant_item', 'grant_balance', 'usage_credit'] as const
export type ItemEffectKind = typeof itemEffectKinds[number]
