import { t as tr } from '@/i18n'
import { BASE } from '@/lib/base'
import { unlockAwake } from '@/lib/keepAwake'
// 幻灯片的背景音乐曲库：内置 8 首真实乐器录制的曲子（Kevin MacLeod，incompetech.com，CC BY 4.0，
// 文件在 public/music，署名见那里的 CREDITS.txt），按气氛分成温馨、轻快、抒情、欢快。
// 每首都知道速度（BPM），照片按小节切换，画面和节拍对得上。
//
// 浏览器只允许在用户点击的那一下开始出声音（自动播放限制），而且点击之后如果又请求了全屏，
// 这次点击的「许可」就用掉了。所以整个页面共用一个 AudioContext，在点「播放幻灯片」的处理函数里同步调用
// unlockAudio 把它解锁；之后换曲子、暂停、继续都不再需要点击。
// 曲子解码成 AudioBuffer 来放，不用 <audio>：iPhone 上同时只能有一个出声的播放元素，
// 用 <audio> 的话，让屏幕常亮的那段视频（见 keepAwake.ts）一开始放，音乐就被停掉了。

export type Mood = 'warm' | 'light' | 'lyrical' | 'joyful'

export const MOOD_LABELS: Record<Mood, string> = {
  warm: tr('温馨'),
  light: tr('轻快'),
  lyrical: tr('抒情'),
  joyful: tr('欢快'),
}

interface Track {
  id: string
  title: string
  mood: Mood
  bpm: number
  file: string // public/music 下的文件名
}

export const TRACKS: Track[] = [
  { id: 'carefree', title: 'Carefree', mood: 'warm', bpm: 96, file: 'carefree.m4a' },
  { id: 'easy-lemon', title: 'Easy Lemon', mood: 'warm', bpm: 82, file: 'easy-lemon.m4a' },
  { id: 'life-of-riley', title: 'Life of Riley', mood: 'light', bpm: 102, file: 'life-of-riley.m4a' },
  { id: 'daily-beetle', title: 'Daily Beetle', mood: 'light', bpm: 100, file: 'daily-beetle.m4a' },
  { id: 'dreamer', title: 'Dreamer', mood: 'lyrical', bpm: 100, file: 'dreamer.m4a' },
  { id: 'heartwarming', title: 'Heartwarming', mood: 'lyrical', bpm: 82, file: 'heartwarming.m4a' },
  { id: 'happy-alley', title: 'Happy Alley', mood: 'joyful', bpm: 112, file: 'happy-alley.m4a' },
  {
    id: 'monkeys-spinning-monkeys',
    title: 'Monkeys Spinning Monkeys',
    mood: 'joyful',
    bpm: 144,
    file: 'monkeys-spinning-monkeys.m4a',
  },
]

export const MUSIC_CREDIT = tr('音乐：Kevin MacLeod（incompetech.com），CC BY 4.0')

// trackFor 按选项选一首：'track:<id>' 是指定的那首，其他（'random'、'none'、以前存的合成音乐名字）随便挑一首。
// 不放音乐时也要一首的速度来定照片切换的节奏
export function trackFor(value: string): Track {
  const id = value.startsWith('track:') ? value.slice('track:'.length) : ''
  return TRACKS.find((t) => t.id === id) ?? TRACKS[Math.floor(Math.random() * TRACKS.length)]
}

const MAX_GAIN = 0.9 // 音量拉满时的增益：真实录音本身已经做过响度处理，不用放大
const FADE = 0.4 // 开始、暂停、继续时淡入淡出的秒数，不会咔哒一声

interface Output {
  ctx: AudioContext
  gain: GainNode // 声音经过它再出去：音量和淡入淡出都很平滑
  src: string // 现在这首曲子的地址
  offset: number // 放到第几秒了（暂停时记下，继续时接着放）
  node: AudioBufferSourceNode | null // 正在出声的那一段，停住时是 null
  startedAt: number
  wanted: boolean // 现在应该出声（曲子还在下载、解码时也算）
}

let output: Output | null = null
let owner: TrackPlayer | null = null // 现在是哪个播放器在用这个输出
const buffers = new Map<string, Promise<AudioBuffer>>()

function getOutput(): Output {
  if (!output) {
    const ctx = new AudioContext()
    const gain = ctx.createGain()
    gain.gain.value = 0
    gain.connect(ctx.destination)
    output = { ctx, gain, src: '', offset: 0, node: null, startedAt: 0, wanted: false }
  }
  return output
}

function load(ctx: AudioContext, src: string) {
  let buffer = buffers.get(src)
  if (!buffer) {
    buffer = fetch(src)
      .then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(r.statusText))))
      .then((data) => ctx.decodeAudioData(data))
    buffer.catch(() => buffers.delete(src)) // 没下载到的话下次再试
    buffers.set(src, buffer)
  }
  return buffer
}

// playOutput 从记下的位置循环放现在这首
function playOutput() {
  const o = getOutput()
  o.wanted = true
  const src = o.src
  void load(o.ctx, src)
    .then((buffer) => {
      if (!o.wanted || o.node || o.src !== src) return
      const node = o.ctx.createBufferSource()
      node.buffer = buffer
      node.loop = true
      node.connect(o.gain)
      o.offset %= buffer.duration
      node.start(0, o.offset)
      o.startedAt = o.ctx.currentTime
      o.node = node
    })
    .catch(() => {})
}

function haltOutput() {
  const o = getOutput()
  o.wanted = false
  if (!o.node) return
  o.offset += o.ctx.currentTime - o.startedAt
  o.node.stop()
  o.node = null
}

// unlockAudio 必须在用户点击、按键的处理函数里同步调用：在这一下里放一个静音的采样，
// 浏览器就记住它是用户允许出声的。audioSession 设成 playback：iPhone 拨到静音时音乐照样放（和放视频一样）
export function unlockAudio() {
  unlockAwake()
  const session = (navigator as Navigator & { audioSession?: { type: string } }).audioSession
  if (session) session.type = 'playback'
  const { ctx } = getOutput()
  void ctx.resume()
  const silent = ctx.createBufferSource()
  silent.buffer = ctx.createBuffer(1, 1, ctx.sampleRate)
  silent.connect(ctx.destination)
  silent.start()
}

// TrackPlayer 循环播放一首内置曲子：start / pause / resume / setVolume / stop。
// 同一时间只有一个播放器在用共用的输出，后开始的接管；先前的那个之后再调什么都不起作用
export class TrackPlayer {
  private volume = 1
  private paused = true
  private timer = 0

  constructor(private track: Track) {}

  start() {
    const o = getOutput()
    owner = this
    this.paused = false
    window.clearTimeout(this.timer)
    const src = new URL(`${BASE}/music/${this.track.file}`, location.href).href
    if (o.src !== src) {
      haltOutput()
      o.src = src
      o.offset = 0
    }
    void o.ctx.resume() // 万一还是被挡住，用户在幻灯片里点一下时 unlock 会再试
    playOutput()
    this.fade(this.volume * MAX_GAIN)
  }

  // pause 淡出后停住，resume 从停住的地方接着放并淡入
  pause() {
    if (owner !== this) return
    this.paused = true
    this.fade(0)
    window.clearTimeout(this.timer)
    this.timer = window.setTimeout(() => owner === this && haltOutput(), FADE * 1000 + 50)
  }

  resume() {
    if (owner === this || owner === null) this.start()
  }

  setVolume(volume: number) {
    this.volume = Math.min(1, Math.max(0, volume))
    if (owner === this && !this.paused) this.fade(this.volume * MAX_GAIN, 0.15)
  }

  // unlock 在用户点击、按键时调：之前被浏览器挡掉了的话，这一下能放出来
  unlock() {
    unlockAudio()
    if (owner === this && !this.paused) this.start()
  }

  stop() {
    if (owner !== this) return
    this.pause()
    owner = null
    this.timer = window.setTimeout(() => owner === null && haltOutput(), FADE * 1000 + 50)
  }

  private fade(to: number, seconds = FADE) {
    const g = getOutput().gain.gain
    const now = getOutput().ctx.currentTime
    g.cancelScheduledValues(now)
    g.setValueAtTime(g.value, now)
    g.linearRampToValueAtTime(to, now + seconds)
  }
}
