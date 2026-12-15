import { BASE, fromHost } from '@/lib/base'

// 从文件导入（只在内嵌进 YesNAS 时有）：选文件夹、导入都交给 YesNAS 做，万象只发指令。
//   - pickHostFolder：请 YesNAS 弹出它自己的「选择文件夹」窗口（列出的是当前用户在 YesNAS「文件」里能看到的存储和文件夹），
//     选好了回一条 app:folder-picked，带上路径；取消了路径是 null
//   - importFolder：告诉 YesNAS「把这个文件夹里的照片、视频导进这个相册」；它检查这个人能不能读那个文件夹，
//     然后在后台一张张传给万象（进度在 YesNAS 的后台任务里），传好的自动放进相册
let seq = 0

export function pickHostFolder(title: string): Promise<string | null> {
  const id = `pick-${Date.now()}-${++seq}`
  return new Promise((resolve) => {
    const onMessage = (e: MessageEvent) => {
      const m = e.data as { type?: string; id?: unknown; path?: unknown } | null
      if (e.origin !== location.origin || !fromHost(e) || m?.type !== 'app:folder-picked' || m.id !== id) return
      window.removeEventListener('message', onMessage)
      resolve(typeof m.path === 'string' && m.path ? m.path : null)
    }
    window.addEventListener('message', onMessage)
    window.parent.postMessage({ type: 'app:pick-folder', id, title }, location.origin)
  })
}

// 万象在 YesNAS 里的应用编号，就是挂载路径的最后一段（/apps/photos → photos）
const appId = () => BASE.split('/').filter(Boolean).pop() ?? ''

// canImport：YesNAS 里这个应用设了导入令牌（GET /api/v1/webapps 里 canImport 为真）才显示「从文件导入」
export async function canImport(): Promise<boolean> {
  try {
    const res = await fetch('/api/v1/webapps')
    if (!res.ok) return false
    const list = (await res.json()) as { id?: string; canImport?: boolean }[]
    return Array.isArray(list) && list.some((a) => a.id === appId() && a.canImport === true)
  } catch {
    return false
  }
}

export async function importFolder(album: string, path: string): Promise<void> {
  const res = await fetch(`/api/v1/webapps/${encodeURIComponent(appId())}/import`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, album }),
  })
  if (res.ok) return
  let message = `HTTP ${res.status}`
  try {
    const data = (await res.json()) as { error?: unknown; message?: unknown }
    const text = data.error ?? data.message
    if (typeof text === 'string' && text) message = text
  } catch {
    /* 不是 JSON 就用状态码 */
  }
  throw new Error(message)
}
