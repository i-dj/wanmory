// GET /api/updates：相册「设置 → 系统更新」检查新版本用（见 server/internal/version/update.go）。
// 相册的服务器只问这里，不直接问 GitHub：GitHub 在有些地方连不上，没登录的接口每个 IP 一小时也只能问 60 次。
//
// 「发布了」以 GitHub Release 为准：Images 工作流把 Docker 镜像推上去以后才建 Release，
// 所以这里列出的版本一定拉得到镜像（只看 CHANGELOG.md 的话，写好说明、镜像还没构建完时就会提示升级）。
// 这里由 Vercel 的服务器去问 GitHub，CDN 缓存 10 分钟（GitHub 出错时先用旧的），再合上官网的译文（/releases.json）。
//
// 回答 {"releases": [{version, name, notes, url, published_at, translations}]}，新的在前，字段和 Go 的 version.Release 一样。
// 可选环境变量 GITHUB_TOKEN（只读）提高 GitHub 接口的次数上限，不设也够用

const REPO = 'yuzbit/wanmory'

type GitHubRelease = {
  tag_name: string
  name: string | null
  body: string | null
  html_url: string
  draft: boolean
  prerelease: boolean
  published_at: string | null
}

export type Release = {
  version: string
  name: string
  notes: string
  url: string
  published_at: string
  translations?: Record<string, string[]>
}

const parse = (v: string) => {
  const m = /^(\d+)\.(\d+)\.(\d+)$/.exec(v)
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null
}

const newer = (a: number[], b: number[]) => a[0] - b[0] || a[1] - b[1] || a[2] - b[2]

// buildReleases 把 GitHub 的版本列表整理好：去掉草稿、预发布、版本号不对的，按版本号排（新的在前），合上译文
export function buildReleases(raw: GitHubRelease[], translations: Record<string, Record<string, string[]>>): Release[] {
  const list: { v: number[]; r: Release }[] = []
  for (const g of raw) {
    const version = g.tag_name.replace(/^v/, '')
    const v = parse(version)
    if (g.draft || g.prerelease || !v || !g.published_at) continue
    const r: Release = {
      version,
      name: g.name || g.tag_name,
      notes: g.body ?? '',
      url: g.html_url,
      published_at: g.published_at,
    }
    const tr = translations[`v${version}`]
    if (tr) r.translations = tr
    list.push({ v, r })
  }
  // 按版本号排：GitHub 按发布时间排，补发旧版本时会乱
  return list.sort((a, b) => newer(b.v, a.v)).map((x) => x.r)
}

export async function GET(request: Request): Promise<Response> {
  const headers: Record<string, string> = { Accept: 'application/vnd.github+json', 'User-Agent': 'wanmory.com' }
  if (process.env.GITHUB_TOKEN) headers.Authorization = `Bearer ${process.env.GITHUB_TOKEN}`
  const [gh, tr] = await Promise.all([
    fetch(`https://api.github.com/repos/${REPO}/releases?per_page=30`, { headers }),
    fetch(new URL('/releases.json', request.url)).catch(() => null),
  ])
  if (!gh.ok) {
    // 不缓存错误：下一次再去问；相册那边这时会自己退回直接问 GitHub
    return Response.json({ error: `GitHub returned ${gh.status}` }, { status: 502, headers: { 'Cache-Control': 'no-store' } })
  }
  const translations = tr?.ok ? await tr.json().catch(() => ({})) : {}
  const releases = buildReleases(await gh.json(), translations)
  return Response.json(
    { releases },
    {
      headers: {
        'Cache-Control': 'public, max-age=0, s-maxage=600, stale-while-revalidate=86400, stale-if-error=86400',
        'Access-Control-Allow-Origin': '*',
      },
    },
  )
}
