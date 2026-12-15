import { Pause, Play, Volume2, VolumeX } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/i18n'

// 看视频：不用浏览器自带的播放控件（各浏览器的控件样式不一样，Safari 会把全屏、画中画、音量条画到视频区域的上面，
// 盖住大图查看器自己的工具栏），自己画一条：播放 / 暂停、进度、时间、静音
const clock = (s: number) => {
  if (!Number.isFinite(s)) return '0:00'
  const m = Math.floor(s / 60)
  return `${m}:${String(Math.floor(s % 60)).padStart(2, '0')}`
}

export default function VideoPlayer({ src, poster }: { src: string; poster?: string }) {
  const video = useRef<HTMLVideoElement>(null)
  const [playing, setPlaying] = useState(false)
  const [time, setTime] = useState(0)
  const [duration, setDuration] = useState(0)
  const [muted, setMuted] = useState(false)
  const seeking = useRef(false)

  useEffect(() => {
    // 换一个视频（key 变了会重建），状态跟着清零
    setPlaying(false)
    setTime(0)
    setDuration(0)
  }, [src])

  const toggle = () => {
    const v = video.current
    if (!v) return
    if (v.paused || v.ended) void v.play().catch(() => {})
    else v.pause()
  }

  return (
    <div className="absolute inset-0">
      <video
        ref={video}
        src={src}
        poster={poster}
        autoPlay
        playsInline
        disablePictureInPicture
        className="size-full object-contain"
        onClick={toggle}
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onLoadedMetadata={(e) => setDuration(e.currentTarget.duration)}
        onDurationChange={(e) => setDuration(e.currentTarget.duration)}
        onTimeUpdate={(e) => {
          if (!seeking.current) setTime(e.currentTarget.currentTime)
        }}
        onVolumeChange={(e) => setMuted(e.currentTarget.muted)}
      />
      <div className="pointer-events-none absolute inset-x-0 bottom-5 flex justify-center px-4">
        <div className="pointer-events-auto flex w-full max-w-xl items-center gap-3 rounded-full bg-black/55 px-4 py-2 text-white shadow-lg shadow-black/30 backdrop-blur-xl backdrop-saturate-150">
          <button
            type="button"
            onClick={toggle}
            aria-label={playing ? t('暂停') : t('播放')}
            className="flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-full transition hover:bg-white/15"
          >
            {playing ? <Pause className="size-4.5" fill="currentColor" /> : <Play className="size-4.5" fill="currentColor" />}
          </button>
          <span className="w-10 shrink-0 text-right text-caption tabular-nums">{clock(time)}</span>
          <input
            type="range"
            min={0}
            max={duration || 0}
            step={0.05}
            value={time}
            aria-label={t('进度')}
            className="h-1 min-w-0 flex-1 cursor-pointer accent-white"
            onPointerDown={() => (seeking.current = true)}
            onPointerUp={() => (seeking.current = false)}
            onChange={(e) => {
              const v = Number(e.target.value)
              setTime(v)
              if (video.current) video.current.currentTime = v
            }}
          />
          <span className="w-10 shrink-0 text-caption tabular-nums">{clock(duration)}</span>
          <button
            type="button"
            onClick={() => {
              if (video.current) video.current.muted = !video.current.muted
            }}
            aria-label={muted ? t('取消静音') : t('静音')}
            className="flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-full transition hover:bg-white/15"
          >
            {muted ? <VolumeX className="size-4.5" /> : <Volume2 className="size-4.5" />}
          </button>
        </div>
      </div>
    </div>
  )
}
