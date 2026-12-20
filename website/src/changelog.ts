import { useEffect, useMemo, useState } from 'react'
import raw from '../../CHANGELOG.md?raw'

// 版本数据：构建时直接读仓库根目录的 CHANGELOG.md（英文，每次发布 GitHub Release 用的也是它；各语言的译文在 locales/<语言>/changelog.ts），
// 不在浏览器里请求 GitHub API：内容预渲染进 HTML 利于搜索引擎收录，也不受 API 频率限制

export type Release = {
  version: string // v0.2.9
  date: string // 2026-11-09
  notes: { text: string; fix: boolean }[]
}

export const releases: Release[] = []
let cur: Release | null = null
for (const line of raw.split('\n')) {
  const h = line.match(/^## (v\d+\.\d+\.\d+) — (\d{4}-\d{2}-\d{2})/)
  if (h) {
    cur = { version: h[1], date: h[2], notes: [] }
    releases.push(cur)
  } else if (cur && line.startsWith('- ')) {
    const text = line.slice(2).trim()
    cur.notes.push({ text: text.replace(/^Fix:\s*/, ''), fix: /^Fix:/.test(text) })
  }
}

// 0.2.x 这样的版本线
export const lineOf = (v: string) => v.replace(/^v(\d+\.\d+)\..*$/, '$1.x')
// x.y.0：新的版本线的第一个版本
export const isMinor = (v: string) => /\.0$/.test(v)

// 发布中心（up.yuzbit.com）说了算：在那里撤回的版本，打开页面后就不再列出（比它最新的那个还新的都不算）。
// 预渲染的 HTML 里还是 CHANGELOG.md 的全部；问不到（没联网、还没登记过）就照旧全部显示
const CENTER = 'https://up.yuzbit.com/v1/wanmory/stable?platform=image'
export const buildOf = (v: string) => {
  const [a, b, c] = v.replace(/^v/, '').split('.').map(Number)
  return a * 1_000_000 + b * 1_000 + c
}

export function useReleases() {
  const [max, setMax] = useState(Infinity)
  useEffect(() => {
    fetch(CENTER)
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        const m = d && JSON.parse(d.manifest)
        if (m?.app === 'wanmory' && m.build > 0) setMax(m.build)
      })
      .catch(() => {})
  }, [])
  return useMemo(() => {
    const live = releases.filter((r) => buildOf(r.version) <= max)
    return live.length ? live : releases
  }, [max])
}
