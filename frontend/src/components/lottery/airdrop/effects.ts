import { defineAsyncComponent } from 'vue'

export const airdropEffects = [
  { id: 'military', name: '军用补给空投 · 3D', layout: 'fullscreen', description: '全屏空投融入后台，泥地草木、真实材质与景深；伞布自然覆盖，开箱后滑落', component: defineAsyncComponent(() => import('./MilitaryAirdrop.vue')) }
] as const

export type AirdropEffect = typeof airdropEffects[number]['id']
export function resolveAirdropEffect(value?: string): AirdropEffect {
  return airdropEffects.find(effect => effect.id === value)?.id || 'military'
}
export function getAirdropEffect(value?: string) {
  return airdropEffects.find(effect => effect.id === value) || airdropEffects[0]
}
export type AirdropPhase = 'airborne' | 'landing' | 'landed' | 'won' | 'empty'
