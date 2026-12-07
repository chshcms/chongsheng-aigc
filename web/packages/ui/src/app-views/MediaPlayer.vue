<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { t } from '../i18n'

// 自定义音视频播放器：统一站点内的播放样式，不依赖浏览器原生 controls。
const props = withDefaults(
  defineProps<{
    src: string
    kind?: 'video' | 'audio'
    poster?: string
  }>(),
  {
    kind: 'video',
    poster: '',
  },
)

const media = ref<HTMLVideoElement | HTMLAudioElement | null>(null)
const shell = ref<HTMLElement | null>(null)
const playing = ref(false)
const current = ref(0)
const duration = ref(0)
const volume = ref(1)
const muted = ref(false)
const failed = ref(false)

const progress = computed(() =>
  duration.value > 0 ? Math.min(100, Math.max(0, (current.value / duration.value) * 100)) : 0,
)

function toggle() {
  const el = media.value
  if (!el) return
  if (el.paused) {
    void el.play().catch(() => {
      failed.value = true
    })
  } else {
    el.pause()
  }
}

function onPlay() {
  playing.value = true
}

function onPause() {
  playing.value = false
}

function onTime() {
  current.value = media.value?.currentTime ?? 0
}

function onDuration() {
  duration.value = media.value?.duration ?? 0
}

function onEnded() {
  playing.value = false
  current.value = 0
}

function seek(event: MouseEvent) {
  const el = media.value
  const bar = event.currentTarget as HTMLElement
  if (!el || !Number.isFinite(el.duration) || el.duration <= 0) return
  const rect = bar.getBoundingClientRect()
  const ratio = Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width))
  el.currentTime = ratio * el.duration
  current.value = el.currentTime
}

function setVolume(value: number) {
  const el = media.value
  if (!el) return
  el.volume = value
  el.muted = value === 0
  volume.value = value
  muted.value = value === 0
}

function toggleMute() {
  const el = media.value
  if (!el) return
  el.muted = !el.muted
  muted.value = el.muted
}

async function toggleFullscreen() {
  if (props.kind !== 'video') return
  try {
    if (document.fullscreenElement) {
      await document.exitFullscreen()
    } else if (shell.value?.requestFullscreen) {
      await shell.value.requestFullscreen()
    }
  } catch {
    // 浏览器不支持全屏时忽略。
  }
}

function fmt(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return '00:00'
  const total = Math.floor(sec)
  const m = Math.floor(total / 60)
  const s = total % 60
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
}

// 打开播放器后自动播放；浏览器拦截有声播放时，视频静音重试。
async function autoplay() {
  await nextTick()
  const el = media.value
  if (!el) return
  try {
    await el.play()
  } catch {
    if (props.kind !== 'video') return
    el.muted = true
    muted.value = true
    try {
      await el.play()
    } catch {
      // 仍被拦截时保留手动播放。
    }
  }
}

onMounted(autoplay)

// 更换资源时复位播放状态并重新自动播放。
watch(
  () => props.src,
  () => {
    playing.value = false
    current.value = 0
    duration.value = 0
    failed.value = false
    void autoplay()
  },
)
</script>

<template>
  <div ref="shell" class="cmp-media" :class="[`is-${kind}`, { 'is-playing': playing }]">
    <video
      v-if="kind === 'video'"
      ref="media"
      class="cmp-media__video"
      :src="src"
      :poster="poster || undefined"
      playsinline
      preload="metadata"
      controlslist="nodownload noremoteplayback"
      disablepictureinpicture
      @click="toggle"
      @contextmenu.prevent
      @play="onPlay"
      @pause="onPause"
      @timeupdate="onTime"
      @loadedmetadata="onDuration"
      @durationchange="onDuration"
      @ended="onEnded"
      @error="failed = true"
    />
    <audio
      v-else
      ref="media"
      :src="src"
      preload="metadata"
      @contextmenu.prevent
      @play="onPlay"
      @pause="onPause"
      @timeupdate="onTime"
      @loadedmetadata="onDuration"
      @durationchange="onDuration"
      @ended="onEnded"
      @error="failed = true"
    />

    <template v-if="kind === 'audio'">
      <div class="cmp-media__disc">
        <span v-for="i in 4" :key="i" :style="{ animationDelay: `${i * 0.12}s` }"></span>
      </div>
      <span class="cmp-media__label">{{ t('media.audio') }}</span>
    </template>

    <button
      v-if="kind === 'video' && !playing"
      class="cmp-media__center"
      type="button"
      :aria-label="t('media.play')"
      @click="toggle"
    >
      <svg viewBox="0 0 24 24" width="28" height="28" aria-hidden="true">
        <path d="M8 5.2v13.6L19 12z" fill="currentColor" />
      </svg>
    </button>

    <div class="cmp-media__bar">
      <button type="button" class="cmp-media__btn" :aria-label="playing ? t('media.pause') : t('media.play')" @click="toggle">
        <svg v-if="playing" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true">
          <path d="M7 5h4v14H7zM13 5h4v14h-4z" fill="currentColor" />
        </svg>
        <svg v-else viewBox="0 0 24 24" width="16" height="16" aria-hidden="true">
          <path d="M8 5.2v13.6L19 12z" fill="currentColor" />
        </svg>
      </button>

      <span class="cmp-media__time">{{ fmt(current) }}</span>

      <div class="cmp-media__progress" role="slider" :aria-valuenow="Math.round(progress)" @click="seek">
        <div class="cmp-media__track"></div>
        <div class="cmp-media__fill" :style="{ width: `${progress}%` }"></div>
        <span class="cmp-media__thumb" :style="{ left: `${progress}%` }"></span>
      </div>

      <span class="cmp-media__time">{{ fmt(duration) }}</span>

      <button type="button" class="cmp-media__btn" :aria-label="muted ? t('media.unmute') : t('media.mute')" @click="toggleMute">
        <svg v-if="muted" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true">
          <path d="M4 9v6h4l5 4V5L8 9H4z" fill="currentColor" />
          <path d="M16 9l5 6M21 9l-5 6" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
        </svg>
        <svg v-else viewBox="0 0 24 24" width="16" height="16" aria-hidden="true">
          <path d="M4 9v6h4l5 4V5L8 9H4z" fill="currentColor" />
          <path d="M16.5 8.5a5 5 0 010 7M19 6a8.5 8.5 0 010 12" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" fill="none" />
        </svg>
      </button>

      <input
        class="cmp-media__volume"
        type="range"
        min="0"
        max="1"
        step="0.05"
        :value="muted ? 0 : volume"
        :aria-label="t('media.volume')"
        @input="setVolume(Number(($event.target as HTMLInputElement).value))"
      />

      <button v-if="kind === 'video'" type="button" class="cmp-media__btn" :aria-label="t('media.fullscreen')" @click="toggleFullscreen">
        <svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true">
          <path
            d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            fill="none"
          />
        </svg>
      </button>
    </div>

    <p v-if="failed" class="cmp-media__error">{{ t('media.error') }}</p>
  </div>
</template>

<style scoped>
.cmp-media {
  width: 100%;
  color: #fff;
}

.is-video {
  position: relative;
  aspect-ratio: 16 / 9;
  background: #05070d;
  border-radius: 12px;
  overflow: hidden;
}

.is-video:fullscreen {
  border-radius: 0;
  background: #000;
}

.cmp-media__video {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: contain;
  cursor: pointer;
}

.cmp-media__center {
  position: absolute;
  top: 50%;
  left: 50%;
  display: grid;
  place-items: center;
  width: 60px;
  height: 60px;
  margin: -30px 0 0 -30px;
  color: #fff;
  cursor: pointer;
  background: rgb(15 23 42 / 55%);
  border: 1px solid rgb(255 255 255 / 35%);
  border-radius: 50%;
  backdrop-filter: blur(6px);
  transition: transform 0.18s ease, background 0.18s ease;
}

.cmp-media__center:hover {
  background: rgb(15 23 42 / 72%);
  transform: scale(1.06);
}

.cmp-media__bar {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 10px 14px;
}

.is-video .cmp-media__bar {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  background: linear-gradient(180deg, transparent, rgb(3 7 18 / 78%));
}

.is-audio {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 14px 18px;
  background: linear-gradient(135deg, #1b2436, #0d1320);
  border: 1px solid rgb(255 255 255 / 8%);
  border-radius: 14px;
}

.is-audio .cmp-media__bar {
  flex: 1;
  padding: 0;
}

.cmp-media__disc {
  display: flex;
  gap: 3px;
  align-items: flex-end;
  justify-content: center;
  width: 40px;
  height: 40px;
  padding: 10px 8px;
  background: rgb(91 140 255 / 14%);
  border-radius: 12px;
}

.cmp-media__disc span {
  width: 3px;
  height: 30%;
  background: #6aa1ff;
  border-radius: 2px;
}

.is-playing .cmp-media__disc span {
  animation: cmp-media-wave 0.9s ease-in-out infinite alternate;
}

@keyframes cmp-media-wave {
  from {
    height: 25%;
  }

  to {
    height: 100%;
  }
}

.cmp-media__label {
  font-size: 13px;
  color: rgb(255 255 255 / 62%);
  letter-spacing: 0.04em;
  white-space: nowrap;
}

.cmp-media__btn {
  display: grid;
  place-items: center;
  width: 28px;
  height: 28px;
  padding: 0;
  color: rgb(255 255 255 / 88%);
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 8px;
  transition: background 0.16s ease, color 0.16s ease;
}

.cmp-media__btn:hover {
  color: #fff;
  background: rgb(255 255 255 / 12%);
}

.cmp-media__time {
  font-size: 12px;
  color: rgb(255 255 255 / 68%);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.cmp-media__progress {
  position: relative;
  flex: 1;
  height: 16px;
  cursor: pointer;
}

.cmp-media__track,
.cmp-media__fill {
  position: absolute;
  top: 6px;
  right: 0;
  left: 0;
  height: 4px;
  border-radius: 2px;
}

.cmp-media__track {
  background: rgb(255 255 255 / 22%);
}

.cmp-media__fill {
  background: linear-gradient(90deg, #6aa1ff, #2f6bff);
}

.cmp-media__thumb {
  position: absolute;
  top: 3px;
  width: 10px;
  height: 10px;
  margin-left: -5px;
  background: #fff;
  border-radius: 50%;
  box-shadow: 0 0 0 3px rgb(47 107 255 / 35%);
}

.cmp-media__volume {
  width: 68px;
  height: 4px;
  cursor: pointer;
  accent-color: #5b8cff;
}

.cmp-media__error {
  margin: 6px 0 0;
  font-size: 12px;
  color: #ff9a9a;
}

@media (width <= 560px) {
  .cmp-media__volume {
    display: none;
  }

  .cmp-media__label {
    display: none;
  }
}
</style>
