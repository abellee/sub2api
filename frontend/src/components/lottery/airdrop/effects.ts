import { defineAsyncComponent } from 'vue'

export const airdropEffects = [
  { id: 'classic', name: '经典礼盒', layout: 'floating', description: '原有降落伞礼盒', component: defineAsyncComponent(() => import('./ClassicAirdrop.vue')) },
  { id: 'military', name: '军用补给空投 · 3D', layout: 'fullscreen', description: '全屏空投融入后台，泥地草木、真实材质与景深；伞布自然覆盖，开箱后滑落', component: defineAsyncComponent(() => import('./MilitaryAirdrop.vue')) }
] as const

export type AirdropEffect = typeof airdropEffects[number]['id']
export function resolveAirdropEffect(value?: string): AirdropEffect {
  return airdropEffects.find(effect => effect.id === value)?.id || 'classic'
}
export function getAirdropEffect(value?: string) {
  return airdropEffects.find(effect => effect.id === value) || airdropEffects[0]
}
export type AirdropPhase = 'airborne' | 'landing' | 'landed' | 'won' | 'empty'
