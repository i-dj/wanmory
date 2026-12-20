import { EMBEDDED, tellHost, withBase } from '@/lib/base'
import { t } from '@/i18n'
import { serverText } from '@/i18n/server'

// 网页上的问题（没接住的错误、找不到页面）上报到发布中心：
// 内嵌进 YesNAS 时告诉它（app:error），由它补上用户、设备再报；单独运行时交给相册的服务器（POST /api/feedback），
// 由它补上用户和这台的编号，连不上发布中心时先存着（server/internal/report）。服务器出错（5xx）服务器自己会报

const APP = 'wanmory' // 在发布中心里的 ID

// 页面关掉、下载中断、布局抖动这些不算出错
const NOISE = /ResizeObserver loop|^Script error\.?$|AbortError|NotAllowedError|The operation was aborted|Load failed$|Failed to fetch|NetworkError/

const seen = new Set<string>() // 同样的问题，打开一次页面只报一次
let version: Promise<string | undefined> | undefined

export function report(p: { kind: '404' | 'error'; message: string; detail?: string; status?: number }) {
  if (!p.message || NOISE.test(p.message)) return
  const url = location.href
  const key = `${p.kind}\n${p.kind === '404' ? url : p.message}`
  if (seen.has(key) || seen.size >= 50) return
  seen.add(key)
  if (!EMBEDDED || window.parent === window) {
    const body = JSON.stringify({ ...p, detail: p.detail?.slice(0, 5000), url })
    void fetch(withBase('/api/feedback'), { method: 'POST', body, keepalive: true }).catch(() => {})
    return
  }
  version ??= fetch(withBase('/api/version'))
    .then((r) => r.json())
    .then((r: { version?: string }) => r.version)
    .catch(() => undefined)
  void version.then((v) =>
    tellHost({ type: 'app:error', app: APP, version: v, kind: p.kind, title: p.message, desc: p.detail, url, status: p.status }),
  )
}

// reportResponse：服务器出错（5xx）由服务器自己报（server/internal/report/watch.go），带着用户和这台的编号，
// 这里不再报一遍
export function reportResponse(_res: Response, _method: string, _url: string, _error: unknown) {}

// sendFeedback 把用户写的反馈交给服务器，由它发到发布中心（连不上时先存着，之后自己发）
export async function sendFeedback(message: string) {
  const res = await fetch(withBase('/api/feedback'), {
    method: 'POST',
    body: JSON.stringify({ kind: 'feedback', message, url: location.href }),
  }).catch(() => null)
  if (res?.ok) return
  const out = (await res?.json().catch(() => null)) as { error?: string } | null
  throw new Error(out?.error ? serverText(out.error) : t('连不上服务器'))
}

// feedbackOn：这个版本会不会发（本机开发的版本不发，设置里就不显示「反馈问题」）
export const feedbackOn = () =>
  fetch(withBase('/api/feedback'))
    .then((r) => (r.ok ? r.json() : null))
    .then((r: { on?: boolean } | null) => !!r?.on)
    .catch(() => false)

function thrown(e: unknown) {
  const err = e instanceof Error ? e : null
  report({ kind: 'error', message: err ? `${err.name}: ${err.message}` : String(e), detail: err?.stack })
}

// watchErrors 上报没有被接住的错误，包括画页面时出的错
export function watchErrors() {
  window.addEventListener('error', (e) => thrown(e.error ?? e.message))
  window.addEventListener('unhandledrejection', (e) => thrown(e.reason))
}
