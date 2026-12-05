import { onBeforeUnmount, ref } from 'vue'

export function useAirdropMusic() {
  const playing = ref(false), confirmation = ref(false), error = ref(''), fading = ref(false)
  const dontAskAgain = ref(false)
  let audio: HTMLAudioElement | undefined, confirmed = false, version = 0, fadeTimer = 0
  let currentRun: number | undefined, suppressed = false
  let userID = 0
  try { userID = JSON.parse(localStorage.getItem('auth_user') || 'null')?.id || 0 } catch { /* Use a browser-local preference when identity is unavailable. */ }
  const preferenceKey = `airdrop_music_no_prompt_${userID}`
  const asked = new Set<number>()
  function muted() { try { return suppressed || localStorage.getItem(preferenceKey) === '1' } catch { return suppressed } }
  function hasAsked(runID: number) { try { return asked.has(runID) || sessionStorage.getItem(`airdrop_music_asked_${userID}_${runID}`) === '1' } catch { return asked.has(runID) } }
  function rememberAsked() {
    if (currentRun === undefined) return
    asked.add(currentRun)
    try { sessionStorage.setItem(`airdrop_music_asked_${userID}_${currentRun}`, '1') } catch { /* Keep this run in memory. */ }
  }
  function savePreference() {
    if (dontAskAgain.value) { suppressed = true; try { localStorage.setItem(preferenceKey, '1') } catch { /* Keep the choice for this page. */ } }
    confirmed = true; rememberAsked()
  }
  function selectRun(runID: number) {
    if (currentRun === runID) return
    if (currentRun !== undefined) stop()
    currentRun = runID; confirmed = hasAsked(runID); dontAskAgain.value = muted()
  }
  function invite(runID: number) {
    selectRun(runID)
    if (muted() || confirmed) return false
    confirmed = true; rememberAsked(); confirmation.value = true
    return true
  }
  function stop() {
    version++; window.clearInterval(fadeTimer); fading.value = false
    audio?.pause(); if (audio) audio.volume = 0.5
    playing.value = false; confirmation.value = false
  }
  function fadeOut() {
    confirmation.value = false
    if (fading.value || !audio || !playing.value) return
    fading.value = true
    const start = performance.now(), initial = audio.volume
    fadeTimer = window.setInterval(() => {
      const left = Math.max(0, 1 - (performance.now() - start) / 1500)
      if (audio) audio.volume = initial * left
      if (!left) stop()
    }, 50)
  }
  async function play() {
    confirmation.value = false; error.value = ''
    window.clearInterval(fadeTimer); fading.value = false
    const request = ++version
    if (!audio) {
      audio = new Audio('/tokenfree/audio/battle-theme-a.mp3')
      audio.loop = true
      audio.addEventListener('error', () => { stop(); error.value = '音乐加载失败，请点击喇叭重试' })
    }
    audio.volume = 0.5; playing.value = true
    try { await audio.play(); if (request === version) playing.value = true }
    catch { if (request === version) { playing.value = false; error.value = '音乐未能播放，请点击喇叭重试' } }
  }
  function toggle(runID: number) {
    selectRun(runID)
    if (playing.value) stop()
    else if (!confirmed) { confirmed = true; rememberAsked(); confirmation.value = true }
    else void play()
  }
  function confirm() { savePreference(); void play() }
  function cancel() { savePreference(); confirmation.value = false }
  onBeforeUnmount(() => { stop(); if (audio) { audio.removeAttribute('src'); audio.load() } })
  return { playing, confirmation, dontAskAgain, error, fading, invite, toggle, confirm, cancel, stop, fadeOut }
}
