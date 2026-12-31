<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref } from 'vue'
import { useRouter } from 'vue-router'
import { whenAnnouncementEntrySettled } from '@/stores/announcements'
import { holdEntryPopups, releaseEntryPopups } from '@/composables/entryPopupGate'
import { claimRecapPrompt } from './prompt'

const props = defineProps<{ userId: number }>()
const router = useRouter()
const panel = ref<HTMLDialogElement>()
let cancel = () => {}
let holding = false
function release() {
  if (!holding) return
  holding = false
  releaseEntryPopups()
}
function enter() {
  panel.value?.close()
  void router.push('/recap/2026')
}
onMounted(() => {
  cancel = whenAnnouncementEntrySettled(async () => {
    if (!(await claimRecapPrompt(props.userId)) || !panel.value) return
    holding = true
    holdEntryPopups()
    panel.value.showModal()
  })
})
onBeforeUnmount(() => {
  cancel()
  release()
})
</script>

<template>
  <Teleport to="body">
    <dialog ref="panel" class="recap-invite" aria-labelledby="recap-heading" @close="release"
      @click.self="panel?.close()">
      <div class="voyage">
        <button class="close" aria-label="关闭，不再提醒" @click="panel?.close()">×</button>
        <p class="edition">TokenFree <span>✦</span> 2026 年度报告</p>
        <h2 id="recap-heading">灵感漂流记</h2>
        <p class="line">这一年，你的纸船漂了多远？</p>
        <div class="boat" aria-hidden="true"><img src="/campaign/recap-2026/boat.svg" alt="" /></div>
        <div class="actions">
          <button class="open" autofocus @click="enter">查看我的年度报告 <span>→</span></button>
          <button class="skip" @click="panel?.close()">跳过，不再提醒</button>
        </div>
      </div>
    </dialog>
  </Teleport>
</template>

<style scoped>
.recap-invite {
  position: fixed;
  inset: 0;
  width: min(388px, calc(100vw - 36px), 70dvh);
  max-width: none;
  max-height: 94dvh;
  margin: auto;
  border: none;
  padding: 0;
  border-radius: 26px;
  color: #fff9e9;
  background: #101b39;
  box-shadow: 0 30px 96px #00053266;
  text-align: center;
  font: 15px/1.5 "PingFang SC","Microsoft YaHei",sans-serif;
}
.recap-invite[open] { animation: arrive .46s cubic-bezier(.22,.74,.19,1) both; }
.recap-invite::backdrop { background: #040e2c9e; backdrop-filter: blur(5px); }
.voyage {
  position: relative;
  aspect-ratio: 388/518;
  overflow: hidden;
  container-type: inline-size;
  background: linear-gradient(to bottom,#080f3466,transparent 55%,#09173718 69%,#030d28fa),
    url('/campaign/recap-2026/0.webp') 50% 65% / cover;
  box-shadow: inset 0 0 0 1px #fff4cf44;
  border-radius: inherit;
}
button { color: inherit; cursor: pointer; background: transparent; border: 0; font: inherit; }
button:focus-visible { outline: 2px solid #fff; outline-offset: 3px; }
.close { position: absolute; top: 13px; right: 13px; width: 34px; height: 34px; border-radius: 50%;
  border: 1px solid #fff5; background:#08204645; font: 22px/1 Arial; }
.edition { color:#ffe4b1; font-size:3.5cqw; letter-spacing:.09em; padding-top:16cqw; }
.edition span { margin: 0 .4em; }
h2 { margin: 4cqw 0 2.1cqw; padding-left:.08em; font: bold 12.4cqw/1.25 "Songti SC",STSong,SimSun,serif; letter-spacing:.08em; text-shadow:0 3px 20px #18205596; }
p { margin:0; }
.line { font-size:4.25cqw; letter-spacing:.03em; text-shadow:0 2px 5px #251c56; }
.boat { position:absolute; width:32%; left:34%; bottom:27%; animation:sail 5s ease-in-out infinite; }
.boat img { width:100%; display:block; filter:drop-shadow(0 3px 7px #fca34966); }
.boat::after { content:''; position:absolute; inset:94% 0 -90%; background:url('/campaign/recap-2026/boat.svg') center/contain no-repeat;
  transform:scaleY(-1); opacity:.36; mask-image:linear-gradient(transparent 42%,black); filter:blur(1px); }
.actions { position:absolute; bottom:2.5cqw; left:0; right:0; display:grid; justify-items:center; }
.open { width:76%; height:13.4cqw; font-weight:600; font-size:4.45cqw; border-radius:99px; color:#392519;
  background:linear-gradient(100deg,#fff2cc,#ffda97); box-shadow:0 5px 18px #20122e52; }
.open span { margin-left:1.8cqw; }
.open:hover { filter:brightness(1.07); }
.skip { padding: 3.2cqw 5cqw; color:#fffbef; font-size:3.6cqw; }
@keyframes sail { 50% {transform:translateY(-5px) rotate(2deg)} }
@keyframes arrive { from {opacity:0;transform:translateY(14px) scale(.96)} }
@media (prefers-reduced-motion:reduce) { .recap-invite[open],.boat {animation:none} }
</style>
