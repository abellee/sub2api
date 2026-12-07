import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import AirdropHost from '../AirdropHost.vue'
import AirdropConfirmDialog from '../airdrop/AirdropConfirmDialog.vue'
import AirdropEffect from '../airdrop/AirdropEffect.vue'
import type { LotteryClient } from '@/api/lotteryClient'
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
const api=vi.hoisted(()=>({activeAirdrops:vi.fn(),enterAirdrop:vi.fn(),postponeAirdrop:vi.fn(),closeAirdrop:vi.fn(),claimAirdrop:vi.fn()}))
vi.mock('@/api/airdrop',async original=>({...await original<typeof import('@/api/airdrop')>(),...api}))
enableAutoUnmount(afterEach)
const body=new DOMWrapper(document.body)
const run={id:8,name:'Supply',starts_at:'2026-12-05T00:00:00Z',ends_at:'2026-12-05T01:00:00Z'}
let tracks: Array<{loop:boolean;volume:number;play:ReturnType<typeof vi.fn>;pause:ReturnType<typeof vi.fn>;load:ReturnType<typeof vi.fn>;removeAttribute:ReturnType<typeof vi.fn>;addEventListener:ReturnType<typeof vi.fn>}>
beforeEach(()=>{
 vi.clearAllMocks();localStorage.clear();sessionStorage.clear();tracks=[]
 api.activeAirdrops.mockResolvedValue({airdrops:[run],server_time:run.starts_at});api.enterAirdrop.mockResolvedValue({});api.postponeAirdrop.mockResolvedValue({});api.closeAirdrop.mockResolvedValue({})
 vi.stubGlobal('Audio',vi.fn(function(){
  const track={loop:false,volume:1,play:vi.fn().mockResolvedValue(undefined),pause:vi.fn(),load:vi.fn(),removeAttribute:vi.fn(),addEventListener:vi.fn()}
  tracks.push(track);return track
 }))
})
afterEach(()=>{vi.unstubAllGlobals();vi.useRealTimers()})
it('asks on the first invitation, defaults off and shares playback after entry and postponing',async()=>{
 vi.useFakeTimers({toFake:['setTimeout','clearTimeout','setInterval','clearInterval','performance']})
 const wrapper=mount(AirdropHost,{props:{client:{} as LotteryClient,runs:[run],serverTime:run.starts_at},global:{stubs:{AirdropEffect:true}}});await flushPromises()
 expect(tracks).toHaveLength(0)
 await body.get('.battle-invite .battle-panel').trigger('animationend');await flushPromises()
 expect(body.text()).toContain('当前的场景适合播放声音')
 expect(wrapper.findComponent(AirdropEffect).exists()).toBe(false)
 expect(tracks).toHaveLength(0)
 await body.findAll('button').find(b=>b.text()==='取消')!.trigger('click');await flushPromises()
 expect(tracks).toHaveLength(0)
 expect(wrapper.findComponent(AirdropEffect).exists()).toBe(true)
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 expect(tracks[0]).toMatchObject({volume:.5,loop:true});expect(tracks[0]!.play).toHaveBeenCalledOnce()
 expect(body.get('[aria-label="关闭背景音乐"]').attributes('aria-pressed')).toBe('true')
 wrapper.getComponent(AirdropEffect).vm.$emit('loaded');await flushPromises()
 await body.get('.battle-enter').trigger('click');await flushPromises()
 expect(body.get('[data-testid="airdrop-fullscreen"] [aria-label="关闭背景音乐"]').exists()).toBe(true)
 await body.get('[aria-label="关闭背景音乐"]').trigger('click');await flushPromises()
 expect(tracks[0]!.pause).toHaveBeenCalled()
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 expect(tracks[0]!.play).toHaveBeenCalledTimes(2)
 expect(wrapper.findAllComponents(AirdropConfirmDialog)[0]!.props('show')).toBe(false)
 await body.findAll('button').find(b=>b.text()==='离开空投区域')!.trigger('click');await flushPromises()
 expect(tracks[0]!.pause).toHaveBeenCalledTimes(1)
 await body.get('[aria-label="关闭本次空投入口"]').trigger('click');await flushPromises()
 await body.findAll('button').find(b=>b.text()==='确认关闭并放弃')!.trigger('click');await flushPromises()
 await vi.advanceTimersByTimeAsync(1600)
 expect(tracks[0]!.pause).toHaveBeenCalledTimes(2)
 wrapper.unmount();expect(tracks[0]!.removeAttribute).toHaveBeenCalledWith('src')
})
it('handles browser playback failure and lets the user retry',async()=>{
 const wrapper=mount(AirdropHost,{props:{client:{} as LotteryClient,runs:[run],serverTime:run.starts_at},global:{stubs:{AirdropEffect:true}}});await flushPromises()
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 const Original=Audio
 vi.stubGlobal('Audio',vi.fn(function(...args:ConstructorParameters<typeof Audio>){const track=new Original(...args);tracks[0]!.play.mockRejectedValueOnce(new Error('blocked'));return track}))
 await body.findAll('button').find(b=>b.text()==='适合，开启音乐')!.trigger('click');await flushPromises()
 expect(body.get('[role="alert"]').text()).toContain('音乐未能播放')
 expect(body.find('[aria-label="开启背景音乐"]').exists()).toBe(true)
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 expect(tracks[0]!.play).toHaveBeenCalledTimes(2)
 wrapper.unmount()
})

it('fades music out at closing even while minimized, then stops it completely',async()=>{
 vi.useFakeTimers({toFake:['setTimeout','clearTimeout','setInterval','clearInterval','performance']})
 const wrapper=mount(AirdropHost,{props:{client:{} as LotteryClient,runs:[run],serverTime:run.starts_at},global:{stubs:{AirdropEffect:true}}});await flushPromises()
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 expect(body.get('[role="alertdialog"]').classes()).toContain('battle-panel')
 await body.findAll('button').find(b=>b.text()==='适合，开启音乐')!.trigger('click');await flushPromises()
 await body.findAll('button').find(b=>b.text()==='稍等再进入')!.trigger('click');await flushPromises()
 expect(tracks[0]!.pause).not.toHaveBeenCalled()
 await wrapper.setProps({serverTime:run.ends_at})
 await vi.advanceTimersByTimeAsync(750)
 expect(tracks[0]!.volume).toBeCloseTo(.25,1);expect(tracks[0]!.pause).not.toHaveBeenCalled()
 await vi.advanceTimersByTimeAsync(800)
 expect(tracks[0]!.pause).toHaveBeenCalledOnce()
 wrapper.unmount();vi.useRealTimers()
})

it.each(['search-limit','unavailable'] as const)('keeps music while viewing remains possible and fades only when unavailable: %s',async(reason)=>{
 vi.useFakeTimers({toFake:['setTimeout','clearTimeout','setInterval','clearInterval','performance']})
 const wrapper=mount(AirdropHost,{props:{client:{} as LotteryClient,runs:[run],serverTime:run.starts_at},global:{stubs:{AirdropEffect:true}}});await flushPromises()
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 await body.findAll('button').find(b=>b.text()==='适合，开启音乐')!.trigger('click');await flushPromises()
 await body.findAll('button').find(b=>b.text()==='稍等再进入')!.trigger('click');await flushPromises()
 expect(tracks[0]!.pause).not.toHaveBeenCalled()
 await wrapper.setProps({runs:reason==='search-limit'?[{...run,draw_count:1,max_searches_per_user:1}]:[]})
 await vi.advanceTimersByTimeAsync(750)
 if(reason==='search-limit') {
  expect(tracks[0]!.volume).toBe(.5)
  expect(tracks[0]!.pause).not.toHaveBeenCalled()
  expect(body.find('[data-testid="airdrop-dock"]').exists()).toBe(true)
  wrapper.unmount();return
 }
 expect(tracks[0]!.volume).toBeCloseTo(.25,1)
 expect(tracks[0]!.pause).not.toHaveBeenCalled()
 await vi.advanceTimersByTimeAsync(800)
 expect(tracks[0]!.pause).toHaveBeenCalledOnce()
 expect(body.find('[data-testid="airdrop-dock"]').exists()).toBe(false)
 wrapper.unmount()
})

it('fades music when reentry is rejected for missing entry resources',async()=>{
 vi.useFakeTimers({toFake:['setTimeout','clearTimeout','setInterval','clearInterval','performance']})
 const wrapper=mount(AirdropHost,{props:{client:{} as LotteryClient,runs:[run],serverTime:run.starts_at},global:{stubs:{AirdropEffect:true}}});await flushPromises()
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 await body.findAll('button').find(b=>b.text()==='适合，开启音乐')!.trigger('click');await flushPromises()
 await body.findAll('button').find(b=>b.text()==='稍等再进入')!.trigger('click');await flushPromises()
 wrapper.getComponent(AirdropEffect).vm.$emit('loaded');await flushPromises()
 api.enterAirdrop.mockRejectedValueOnce(Object.assign(new Error('积分不足'),{status:409}))
 await body.findAll('button').find(b=>b.text().startsWith('快速进入'))!.trigger('click');await flushPromises()
 expect(body.get('[role="alert"]').text()).toContain('积分不足')
 await vi.advanceTimersByTimeAsync(750);expect(tracks[0]!.volume).toBeCloseTo(.25,1)
 await vi.advanceTimersByTimeAsync(800);expect(tracks[0]!.pause).toHaveBeenCalledOnce()
 wrapper.unmount()
})

it.each(['won','empty'] as const)('keeps music through the %s result and fades only after returning to base',async(outcome)=>{
 vi.useFakeTimers({toFake:['setTimeout','clearTimeout','setInterval','clearInterval','performance']})
 api.claimAirdrop.mockResolvedValue({run_id:8,won:outcome==='won',name:'Supply',quantity:1,wins:outcome==='won'?1:0})
 const wrapper=mount(AirdropHost,{props:{client:{} as LotteryClient,runs:[run],serverTime:run.starts_at},global:{stubs:{AirdropEffect:true}}});await flushPromises()
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 await body.findAll('button').find(b=>b.text()==='适合，开启音乐')!.trigger('click');await flushPromises()
 await body.get('.battle-invite .battle-panel').trigger('animationend');await flushPromises()
 wrapper.getComponent(AirdropEffect).vm.$emit('loaded');await flushPromises()
 await body.get('.battle-enter').trigger('click');await flushPromises()
 wrapper.getComponent(AirdropEffect).vm.$emit('ready');await flushPromises()
 await body.get('[aria-label="领取Supply空投"]').trigger('click');await flushPromises()
 await wrapper.setProps({runs:[]})
 await vi.advanceTimersByTimeAsync(1600)
 expect(tracks[0]!.volume).toBe(.5);expect(tracks[0]!.pause).not.toHaveBeenCalled()
 wrapper.getComponent(AirdropEffect).vm.$emit('opened');await flushPromises()
 expect(body.find('[data-testid="airdrop-'+(outcome==='won'?'found':'empty')+'-dialog"]').exists()).toBe(true)
 await vi.advanceTimersByTimeAsync(1600)
 expect(tracks[0]!.volume).toBe(.5);expect(tracks[0]!.pause).not.toHaveBeenCalled()
 await body.findAll('button').find(b=>b.text()==='返回基地')!.trigger('click');await flushPromises()
 await vi.advanceTimersByTimeAsync(750)
 expect(tracks[0]!.volume).toBeCloseTo(.25,1);expect(tracks[0]!.pause).not.toHaveBeenCalled()
 await vi.advanceTimersByTimeAsync(800)
 expect(tracks[0]!.pause).toHaveBeenCalledOnce()
 wrapper.unmount()
})


it('asks again for a new run, but not when the same run is expanded or refreshed',async()=>{
 const client={} as LotteryClient
 const global={stubs:{AirdropEffect:true}}
 const wrapper=mount(AirdropHost,{props:{client,runs:[run],serverTime:run.starts_at},global});await flushPromises()
 await body.get('.battle-invite .battle-panel').trigger('animationend');await flushPromises()
 expect(body.find('[role="alertdialog"]').exists()).toBe(true)
 await body.findAll('button').find(b=>b.text()==='取消')!.trigger('click');await flushPromises()
 await body.findAll('button').find(b=>b.text()==='稍等再进入')!.trigger('click');await flushPromises()
 await body.get('[data-testid="airdrop-dock"]').trigger('click');await flushPromises()
 await body.get('.battle-invite .battle-panel').trigger('animationend');await flushPromises()
 expect(body.find('[role="alertdialog"]').exists()).toBe(false)
 wrapper.unmount()
 const refreshed=mount(AirdropHost,{props:{client,runs:[run],serverTime:run.starts_at},global});await flushPromises()
 await body.get('[data-testid="airdrop-dock"]').trigger('click');await flushPromises()
 await body.get('.battle-invite .battle-panel').trigger('animationend');await flushPromises()
 expect(body.find('[role="alertdialog"]').exists()).toBe(false)
 const next={...run,id:9}
 api.activeAirdrops.mockResolvedValue({airdrops:[next],server_time:run.starts_at})
 await refreshed.setProps({runs:[next]});await flushPromises()
 await body.get('.battle-invite .battle-panel').trigger('animationend');await flushPromises()
 expect(body.find('[role="alertdialog"]').exists()).toBe(true)
 expect(tracks).toHaveLength(0)
})

it.each(['取消','适合，开启音乐'])('mutes automatic prompts after choosing %s but confirms the first manual enable of the next run',async(choice)=>{
 const client={} as LotteryClient
 const global={stubs:{AirdropEffect:true}}
 const wrapper=mount(AirdropHost,{props:{client,runs:[run],serverTime:run.starts_at},global});await flushPromises()
 await body.get('.battle-invite .battle-panel').trigger('animationend');await flushPromises()
 await body.get('input[type="checkbox"]').setValue(true)
 await body.findAll('button').find(b=>b.text()===choice)!.trigger('click');await flushPromises()
 wrapper.unmount()
 const next={...run,id:9}
 api.activeAirdrops.mockResolvedValue({airdrops:[next],server_time:run.starts_at})
 const refreshed=mount(AirdropHost,{props:{client,runs:[next],serverTime:run.starts_at},global});await flushPromises()
 await body.get('.battle-invite .battle-panel').trigger('animationend');await flushPromises()
 expect(body.find('[role="alertdialog"]').exists()).toBe(false)
 expect(refreshed.findComponent(AirdropEffect).exists()).toBe(true)
 const previousTracks=tracks.length
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 expect(body.find('[role="alertdialog"]').exists()).toBe(true)
 expect(tracks).toHaveLength(previousTracks)
 await body.findAll('button').find(b=>b.text()==='适合，开启音乐')!.trigger('click');await flushPromises()
 expect(body.find('[role="alertdialog"]').exists()).toBe(false)
 expect(tracks).toHaveLength(previousTracks+1)
 expect(tracks.at(-1)!.play).toHaveBeenCalledOnce()
 await body.get('[aria-label="关闭背景音乐"]').trigger('click');await flushPromises()
 await body.get('[aria-label="开启背景音乐"]').trigger('click');await flushPromises()
 expect(body.find('[role="alertdialog"]').exists()).toBe(false)
 expect(tracks.at(-1)!.play).toHaveBeenCalledTimes(2)
})
