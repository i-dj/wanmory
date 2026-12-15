import { useEffect } from 'react'
import { BASE } from '@/lib/base'

// 播放幻灯片、成长延时的时候让屏幕一直亮着。
// HTTPS（和 localhost）下用浏览器的 Wake Lock；内网用 http 打开时浏览器不给这个接口，
// 就循环放一段看不见的小视频（带一条静音的声轨）：手机把它当作正在看视频，不会自动变暗、锁屏。
// iPhone 只允许在用户点击的那一下开始放视频，所以点「播放」时要先同步调用 unlockAwake（unlockAudio 里调了）。

let video: HTMLVideoElement | null = null
let users = 0 // 现在有几个画面要求亮屏

function player() {
  if (!video) {
    video = document.createElement('video')
    video.src = new URL(`${BASE}/music/awake.mp4`, location.href).href
    video.loop = true
    video.playsInline = true
    video.preload = 'auto'
    video.setAttribute('aria-hidden', 'true')
    video.style.cssText = 'position:fixed;left:0;bottom:0;width:1px;height:1px;opacity:0.01;pointer-events:none'
    document.body.appendChild(video)
  }
  return video
}

export function unlockAwake() {
  if ('wakeLock' in navigator) return
  const v = player()
  if (v.paused)
    void v
      .play()
      .then(() => users === 0 && v.pause())
      .catch(() => {})
}

export function useKeepAwake(active: boolean) {
  useEffect(() => {
    if (!active) return
    users++
    let lock: WakeLockSentinel | null = null
    let done = false
    // 切到别的 App 再回来，锁和视频都会停掉，回来时重新开
    const start = () => {
      if (document.visibilityState !== 'visible') return
      if ('wakeLock' in navigator) {
        void navigator.wakeLock
          .request('screen')
          .then((l) => {
            if (done) void l.release()
            else lock = l
          })
          .catch(() => {})
      } else void player().play().catch(() => {})
    }
    start()
    // 点一下屏幕时再试一次：之前被浏览器挡掉的话，这一下能开起来
    const retry = () => !('wakeLock' in navigator) && player().paused && start()
    document.addEventListener('visibilitychange', start)
    document.addEventListener('pointerup', retry)
    return () => {
      done = true
      users--
      document.removeEventListener('visibilitychange', start)
      document.removeEventListener('pointerup', retry)
      void lock?.release()
      if (users === 0) video?.pause()
    }
  }, [active])
}
