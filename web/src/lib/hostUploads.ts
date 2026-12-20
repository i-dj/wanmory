import { t } from '@/i18n'
import { hasHostTasks, onHostTasks, tellHost } from './base'
import { FINISHED, type UploadItem } from './uploadQueue'
import { uploadQueue } from './uploads'

// 内嵌进 YesNAS 时，上传显示在 YesNAS 的后台任务里，开始、传完、失败用它的提示说，页面上的状态胶囊不出现。
// 队列还是自己的：把现在的情况告诉 YesNAS（app:uploads），它那边点了暂停、继续、重试、取消再告诉我们（app:upload）。
// 上传时切到 YesNAS 的别的页面，它会留着我们的框，接着传

const TELL_DELAY = 100 // 毫秒，几百个文件一起加进来时只说一次

const unfinished = (u: UploadItem) => !FINISHED.includes(u.state)
const succeeded = (u: UploadItem) => u.state === 'done' || u.state === 'duplicate'

let samples: { at: number; sent: number }[] = []
// secondsLeft 按最近 15 秒的速度估算还要几秒，样本太少时是 0（不知道）
function secondsLeft(sent: number, total: number) {
  const now = performance.now()
  if (samples.length && sent < samples[samples.length - 1].sent) samples = []
  samples = [...samples.filter((s) => now - s.at <= 15000), { at: now, sent }]
  const took = (now - samples[0].at) / 1000
  const speed = (sent - samples[0].sent) / took
  return took < 3 || speed <= 0 ? 0 : (total - sent) / speed
}

function report(items: UploadItem[]) {
  const counted = items.filter((u) => u.state !== 'canceled')
  if (!counted.length) return null
  const errors = counted.filter((u) => u.state === 'error')
  const running = counted.some((u) => u.state === 'waiting' || u.state === 'uploading')
  const state = running ? 'run' : counted.some(unfinished) ? 'paused' : errors.length ? 'fail' : 'done'
  const total = counted.reduce((n, u) => n + u.file.size, 0)
  const sent = counted.reduce((n, u) => n + u.file.size * (succeeded(u) ? 1 : u.progress), 0)
  if (state !== 'run') samples = []
  const why = new Set(errors.map((u) => u.error))
  return {
    state,
    count: counted.length,
    name: counted[0].file.name,
    sent,
    total,
    left: state === 'run' ? secondsLeft(sent, total) : 0,
    failed: errors.length,
    existing: counted.filter((u) => u.state === 'duplicate').length,
    error: why.size === 1 && errors[0].error ? t(errors[0].error) : '', // 原因都一样才说得清
    retry: errors.some((u) => u.retryable),
  }
}

let last: string | undefined // 上一次说的是哪个阶段
let timer = 0

function tell() {
  timer = 0
  if (!hasHostTasks()) return
  const { items } = uploadQueue.getSnapshot()
  // 上一批失败的还留着（等重试），又拖了新的进来：只说新的这一批，旧的不要了
  if (last === 'fail' && items.some((u) => u.state === 'waiting' || u.state === 'uploading')) {
    last = undefined
    items.filter((u) => u.state === 'error').forEach((u) => uploadQueue.cancel(u.key))
    uploadQueue.clearFinished()
    return
  }
  const state = report(items)
  if (!state && last === undefined) {
    if (items.length) uploadQueue.clearFinished()
    return
  }
  last = state?.state
  tellHost({ type: 'app:uploads', state })
  if (!state || state.state === 'done') uploadQueue.clearFinished() // 说完就清掉，下一次说的是「没有了」
}

const soon = () => {
  if (!timer) timer = window.setTimeout(tell, TELL_DELAY)
}

// connectHostUploads 在应用打开时调用一次；没有内嵌、或者 YesNAS 是还不会显示这些的旧版本时什么都不做
export function connectHostUploads() {
  onHostTasks((order) => {
    if (order === 'pause') uploadQueue.pauseAll()
    if (order === 'resume') uploadQueue.resumeAll()
    if (order === 'cancel' || order === 'dismiss') {
      uploadQueue.cancelAll()
      uploadQueue.clearFinished()
    }
  }, soon)
  uploadQueue.subscribe(soon)
}
