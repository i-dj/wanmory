import { CircleCheck, Copy, ExternalLink, LoaderCircle, RefreshCw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Modal'
import { type Release, aiStatus } from '@/lib/api'
import { cx } from '@/lib/cx'
import { refreshUpdate, useUpdate, useVersion, versionLabel } from '@/lib/version'
import SettingsCard from './SettingsCard'
import { copyText } from '@/lib/clipboard'
import { locale, t } from '@/i18n'

const SHOWN = 3
const UPDATE_COMMAND = 'docker compose pull && docker compose up -d'

const date = (s: string) => new Date(s).toLocaleDateString(locale(), { year: 'numeric', month: 'long', day: 'numeric' })
const ago = (s: string) => {
  const min = Math.round((Date.now() - new Date(s).getTime()) / 60000)
  if (min < 1) return t('刚刚')
  if (min < 60) return t('{min} 分钟前', { min })
  if (min < 60 * 24) return t('{v0} 小时前', { v0: Math.round(min / 60) })
  return date(s)
}

// SystemUpdate 是设置页的「系统更新」：相册程序和 AI 服务的版本，GitHub 上有没有新版本；有的话列出新版本更新了什么
// （跳了几版就列几版），下面是怎么更新（Docker 部署：拉新镜像、重建容器）
export default function SystemUpdate() {
  const version = useVersion()
  const update = useUpdate(true)
  const [aiVersion, setAIVersion] = useState<string | null | undefined>(undefined) // undefined 还在问，null 连不上
  const [checking, setChecking] = useState(false)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState('') // 检查、复制没成功的原因，写在底栏
  const [showAll, setShowAll] = useState(false) // 跳了很多版时先只列最新的 SHOWN 个

  useEffect(() => {
    aiStatus()
      .then((s) => setAIVersion(s.connected ? (s.health?.version ?? null) : null))
      .catch(() => setAIVersion(null))
  }, [])
  // 从菜单顶上的「有新版本」点过来（#update）：滚到这里。上面几块（AI 服务、性能）是后来才加载出来的，
  // 会把这里往下推，过一会儿再对一次
  useEffect(() => {
    if (location.hash !== '#update') return
    const go = () => document.getElementById('update')?.scrollIntoView({ block: 'start' })
    go()
    const timers = [400, 1200].map((ms) => window.setTimeout(go, ms))
    return () => timers.forEach(clearTimeout)
  }, [])

  const check = async () => {
    setChecking(true)
    setError('')
    try {
      await refreshUpdate(true)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setChecking(false)
    }
  }
  const copy = async () => {
    if (!(await copyText(UPDATE_COMMAND))) return setError(t('没有复制成功，手动选中命令复制吧'))
    setCopied(true)
    setTimeout(() => setCopied(false), 1500)
  }

  const mismatch =
    version && aiVersion && version !== 'dev' && aiVersion !== 'dev' && version !== aiVersion ? aiVersion : null

  return (
    <SettingsCard
      id="update"
      title={t('系统更新')}
      footer={
        error || update?.error ? (
          <span className="text-danger">{error || update?.error}</span>
        ) : update?.checked_at ? (
          t('上次检查：{v0}', { v0: ago(update.checked_at) })
        ) : null
      }
      footerActions={
        <Button primary onClick={check} disabled={checking}>
          <span className="flex items-center gap-1.5">
            {checking ? (
              <LoaderCircle className="size-3.5 animate-spin" />
            ) : (
              <RefreshCw className="size-3.5" strokeWidth={2} />
            )}
            {t('检查更新')}
          </span>
        </Button>
      }
    >
      <dl className="grid grid-cols-[6rem_1fr] gap-x-3 gap-y-1.5 text-body">
        <dt className="text-muted">{t('相册程序')}</dt>
        <dd className="tabular-nums">{version ? versionLabel(version) : '…'}</dd>
        <dt className="text-muted">{t('AI 服务')}</dt>
        <dd className="tabular-nums">
          {aiVersion === undefined ? '…' : aiVersion === null ? t('连不上') : versionLabel(aiVersion)}
          {mismatch && <span className="ml-2 text-caption text-warn">{t('和相册程序不一样，更新时一起更新')}</span>}
        </dd>
        <dt className="text-muted">{t('最新版本')}</dt>
        <dd className="tabular-nums">
          {update?.latest ? (
            <>
              {versionLabel(update.latest.version)} · {t('{v0}发布', { v0: date(update.latest.published_at) })}
            </>
          ) : update?.error ? (
            <span className="text-muted">{t('不知道')}</span>
          ) : update ? (
            <span className="text-muted">{t('还没有发布过')}</span>
          ) : (
            '…'
          )}
        </dd>
      </dl>
      {update && !update.error && !update.update_available && update.latest && version !== 'dev' && (
        <p className="mt-3 flex items-center gap-1.5 text-body text-ok">
          <CircleCheck className="size-4" strokeWidth={2} />
          {t('已经是最新版本')}
        </p>
      )}

      {update?.update_available && (
        <div className="mt-5 border-t border-line pt-5">
          <div className="font-medium">
            {t('有新版本')} <span className="text-accent">{versionLabel(update.releases[0].version)}</span>
            {update.releases.length > 1 && (
              <span className="ml-2 text-caption font-normal text-muted">
                {t('比现在新 {n} 个版本', { n: update.releases.length })}
              </span>
            )}
          </div>
          {update.required && (
            <p className="mt-1 text-body text-danger">{t('必须升级：现在的版本有严重问题，请尽快更新')}</p>
          )}
          <div className="mt-3 space-y-4">
            {(showAll ? update.releases : update.releases.slice(0, SHOWN)).map((r) => (
              <ReleaseNotes key={r.version} release={r} />
            ))}
            {!showAll && update.releases.length > SHOWN && (
              <button
                type="button"
                onClick={() => setShowAll(true)}
                className="text-caption text-accent hover:underline"
              >
                {t('展开更早的 {n} 个版本', { n: update.releases.length - SHOWN })}
              </button>
            )}
          </div>

          <div className="mt-5 rounded-control border border-line px-3 py-3">
            <p className="text-body font-medium">{t('怎么更新')}</p>
            <p className="mt-1 text-body text-muted">{t('在放 docker-compose.yml 的目录里运行：')}</p>
            <div className="mt-2 flex items-center gap-2 rounded-control bg-fg/[0.04] py-1.5 pr-1.5 pl-3">
              <code className="min-w-0 flex-1 overflow-x-auto font-mono text-caption whitespace-nowrap">
                {UPDATE_COMMAND}
              </code>
              <button
                type="button"
                onClick={copy}
                aria-label={t('复制命令')}
                className="flex shrink-0 items-center gap-1 rounded-control px-2 py-1 text-caption text-muted hover:bg-line/60 hover:text-fg"
              >
                {copied ? <CircleCheck className="size-3.5" /> : <Copy className="size-3.5" />}
                {copied ? t('已复制') : t('复制')}
              </button>
            </div>
            <p className="mt-2 text-caption text-muted">
              {t(
                '会下载新的相册程序和 AI 服务，再重新启动，中间一两分钟打不开。照片、数据库、下载好的模型都在挂载的目录和卷里，不会丢。',
              )}
            </p>
          </div>
        </div>
      )}
    </SettingsCard>
  )
}

// ReleaseNotes 是一个版本的说明：版本号、日期，下面是 CHANGELOG 里那一段（「- 」开头的是一条，别的是一段话）
function ReleaseNotes({ release }: { release: Release }) {
  const lines = localNotes(release)
  return (
    <div>
      <div className="flex items-center gap-2 text-body">
        <span className="font-medium tabular-nums">{versionLabel(release.version)}</span>
        <span className="text-caption text-muted">{date(release.published_at)}</span>
        {release.url && (
          <a
            href={release.url}
            target="_blank"
            rel="noreferrer"
            className="ml-auto flex items-center gap-1 text-caption text-muted hover:text-fg"
          >
            GitHub
            <ExternalLink className="size-3" />
          </a>
        )}
      </div>
      <ul className="mt-1.5 space-y-1 text-body text-muted">
        {lines.map((l, i) => {
          const item = /^[-*]\s+/.test(l)
          return (
            <li key={i} className={cx(item && 'relative pl-4')}>
              {item && <span className="absolute top-[0.6em] left-1 size-1 rounded-full bg-muted" />}
              {plain(l.replace(/^[-*]\s+/, ''))}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

// localNotes 是按现在的语言显示的说明：GitHub Release 里是英文原文（早期版本是中文），官网上有各语言的译文。
// 有这种语言的译文、而且条数对得上就用译文（「Fix: 」开头的条目译文里没写，补上这种语言的「修复：」）；
// 繁体中文没有译文时用简体中文，其他语言用英文，都没有就显示原文
function localNotes(release: Release): string[] {
  const lines = release.notes
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
  const lang = locale()
  const all = release.translations
  const tr = all?.[lang] ?? (lang === 'zh-TW' ? all?.['zh-CN'] : all?.en)
  const items = lines.filter((l) => /^[-*]\s+/.test(l))
  if (!tr || tr.length !== items.length || items.length !== lines.length) return lines
  return items.map((l, i) => `- ${/^[-*]\s+(修复：|Fix:)/.test(l) ? t('修复：') : ''}${tr[i]}`)
}

// plain 去掉简单的 Markdown 记号（**粗体**、`代码`、[文字](链接)），说明里只显示文字
const plain = (s: string) =>
  s
    .replace(/\*\*(.+?)\*\*/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
