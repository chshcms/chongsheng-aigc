import { ref } from 'vue'
import { clientAiApi } from '@cs/api-sdk'

// 音色试听：全局同时只播放一个音色，合成结果按「厂商::模型::音色」缓存，
// 避免重复点击或切换列表时反复请求语音合成接口。
const playingVoice = ref('')
const loadingVoice = ref('')
const cache = new Map<string, string>()
let audio: HTMLAudioElement | null = null

function stop() {
  if (audio) {
    audio.pause()
    audio = null
  }
  playingVoice.value = ''
}

export interface VoicePreviewOptions {
  text: string
  providerKey?: string
  model?: string
  speed?: number
  pitch?: number
  instructions?: string[]
  dialect?: string
  emotion?: string
  role?: string
  tone?: string
}

async function play(voice: string, options: VoicePreviewOptions) {
  if (!voice) return
  // 再次点击正在播放的音色即停止。
  if (playingVoice.value === voice) {
    stop()
    return
  }
  stop()
  const expressionKey = JSON.stringify([
    options.dialect || '', options.emotion || '', options.role || '', options.tone || '',
    options.speed || 0, options.pitch || 0, options.instructions || [],
  ])
  const key = `${options.providerKey || ''}::${options.model || ''}::${voice}::${expressionKey}`
  let url = cache.get(key) || ''
  if (!url) {
    loadingVoice.value = voice
    try {
      // 试听走服务端按租户缓存的接口，不创建用户资产，所有 C 端共用同一份文件。
      const result = await clientAiApi.previewSpeech({
        text: options.text,
        voice,
        ...(options.providerKey ? { providerKey: options.providerKey } : {}),
        ...(options.model ? { model: options.model } : {}),
        ...(options.speed ? { speed: options.speed } : {}),
        ...(options.pitch ? { pitch: options.pitch } : {}),
        ...(options.instructions?.length ? { instructions: options.instructions } : {}),
        ...(options.dialect ? { dialect: options.dialect } : {}),
        ...(options.emotion ? { emotion: options.emotion } : {}),
        ...(options.role ? { role: options.role } : {}),
        ...(options.tone ? { tone: options.tone } : {}),
      })
      url = result.url || ''
      if (url) cache.set(key, url)
    } catch {
      url = ''
    } finally {
      if (loadingVoice.value === voice) loadingVoice.value = ''
    }
  }
  if (!url) return
  const player = new Audio(url)
  audio = player
  player.onended = () => {
    if (audio === player) audio = null
    playingVoice.value = ''
  }
  try {
    await player.play()
    playingVoice.value = voice
  } catch {
    if (audio === player) audio = null
    playingVoice.value = ''
  }
}

export const voicePreview = { playingVoice, loadingVoice, play, stop }
