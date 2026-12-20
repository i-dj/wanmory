import { Cake, MoreHorizontal, Pencil, UserRound } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import Popover, { MenuItem } from '@/components/ui/Popover'
import Tooltip from '@/components/ui/Tooltip'
import { usePersonProfile } from '@/hooks/usePersonProfile'
import { ageAt } from '@/lib/age'
import { facePortraitUrl, type Person } from '@/lib/api'
import { withBase } from '@/lib/base'
import { cx } from '@/lib/cx'
import { useCurrentUser } from '@/lib/session'
import { PERSON_TABS, personName, personPath, type PersonTab } from '@/lib/views'
import BirthdayDialog from './BirthdayDialog'
import { useRenamePerson } from './useRenamePerson'
import { t } from '@/i18n'

// PersonHead 是内嵌进 YesNAS 时人物页的顶上（独立的是 PersonHero），和相册页的 AlbumHead 一个样子：
// 圆头像、名字（旁边铅笔改名），下面一行灰字写年龄和照片数量；右边是播放（action）和「…」（生日）。
// 再下面一行是四个标签，右边是日历、排序这些图标（tools），底下一条分割线，选中的标签下面是蓝线
export default function PersonHead({
  person,
  people,
  tab,
  action,
  tools,
  navigate,
  onChanged,
}: {
  person: Person
  people: Person[] | null // 改名时看有没有重名
  tab: PersonTab
  action?: ReactNode
  tools?: ReactNode
  navigate: (to: string) => void
  onChanged: () => void | Promise<void> // 改了名字、生日，刷新人物列表
}) {
  const { guest } = useCurrentUser()
  const { profile } = usePersonProfile(person.id)
  const [menu, setMenu] = useState(false)
  const [editingBirthday, setEditingBirthday] = useState(false)
  const { rename, dialog } = useRenamePerson(people, onChanged, (into) => {
    if (into.id !== person.id) navigate(personPath(into.id, tab))
  })

  const videos = profile?.moments.filter((m) => m.video).length ?? 0
  const photos = (profile?.moments.length ?? 0) - videos
  const summary = [
    person.birthday && ageAt(person.birthday, new Date()),
    profile && t('{v0} 张照片', { v0: photos.toLocaleString() }),
    videos > 0 && t('{v0} 个视频', { v0: videos.toLocaleString() }),
  ]

  return (
    <>
      <section className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-3">
        <div className="size-16 shrink-0 overflow-hidden rounded-full bg-line md:size-19">
          {person.cover ? (
            <img src={facePortraitUrl(person.cover)} alt="" draggable={false} className="size-full object-cover" />
          ) : (
            <UserRound className="size-full p-4 text-muted" strokeWidth={1.4} />
          )}
        </div>
        <div className="min-w-0 flex-1">
          <NameLine key={person.id} person={person} readOnly={guest} onRename={(name) => rename(person, name)} />
          <p className="mt-1.5 h-5 truncate text-chip text-muted tabular-nums">{summary.filter(Boolean).join(' · ')}</p>
        </div>
        <div className="flex shrink-0 items-center gap-3">
          {action}
          {!guest && (
            <Popover
              open={menu}
              onClose={() => setMenu(false)}
              align="end"
              trigger={
                <button
                  type="button"
                  aria-label={t('更多')}
                  aria-expanded={menu}
                  onClick={() => setMenu((o) => !o)}
                  className="flex h-9 w-10 items-center justify-center rounded-md border border-line bg-fg/[0.04] transition-colors hover:bg-fg/[0.08] pointer-fine:h-8"
                >
                  <MoreHorizontal className="size-4" strokeWidth={2} />
                </button>
              }
            >
              <MenuItem
                icon={Cake}
                label={person.birthday ? t('修改生日') : t('设置生日')}
                onClick={() => {
                  setMenu(false)
                  setEditingBirthday(true)
                }}
              />
            </Popover>
          )}
        </div>
      </section>

      <div className="relative z-32 mt-4 flex items-center justify-between gap-3 border-b border-divider">
        <div
          role="tablist"
          aria-label={t('人物')}
          className="flex min-w-0 [scrollbar-width:none] gap-4 overflow-x-auto md:gap-7"
        >
          {PERSON_TABS.map((item) => (
            <a
              key={item.tab}
              role="tab"
              aria-selected={item.tab === tab}
              href={withBase(personPath(person.id, item.tab))}
              onClick={(e) => {
                e.preventDefault()
                navigate(personPath(person.id, item.tab))
              }}
              className={cx(
                'relative flex h-12 shrink-0 items-center px-1 text-body whitespace-nowrap transition-colors',
                item.tab === tab
                  ? 'font-medium text-fg after:absolute after:inset-x-0 after:bottom-0 after:h-0.5 after:bg-accent'
                  : 'text-muted hover:text-fg',
              )}
            >
              {item.label}
            </a>
          ))}
        </div>
        {tools && <div className="-mr-1 shrink-0">{tools}</div>}
      </div>

      {dialog}
      {editingBirthday && (
        <BirthdayDialog
          person={person}
          suggest={profile?.moments.length ? new Date(profile.moments[0].taken) : null}
          onClose={() => setEditingBirthday(false)}
          onSaved={async () => {
            await onChanged()
          }}
        />
      )}
    </>
  )
}

const NAME = 'text-[20px] leading-tight font-semibold tracking-tight md:text-[24px]'

// NameLine 是名字和旁边的铅笔：点铅笔变成输入框，回车或点别处保存，Esc 放弃
function NameLine({
  person,
  readOnly,
  onRename,
}: {
  person: Person
  readOnly?: boolean
  onRename: (name: string) => Promise<void>
}) {
  const [draft, setDraft] = useState<string | null>(null)
  if (draft !== null) {
    return (
      <input
        autoFocus
        value={draft}
        maxLength={40}
        placeholder={t('名字')}
        aria-label={t('名字')}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          setDraft(null)
          if (draft.trim() !== person.name) void onRename(draft.trim())
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && !e.nativeEvent.isComposing) e.currentTarget.blur()
          if (e.key === 'Escape') setDraft(null)
        }}
        className={cx(
          NAME,
          '-mx-1.5 block w-72 max-w-full rounded-control bg-surface px-1.5 ring-2 ring-accent/50 outline-none placeholder:text-muted',
        )}
      />
    )
  }
  return (
    <div className="flex min-w-0 items-center gap-2">
      <h2 className={cx('truncate', NAME)}>{personName(person)}</h2>
      {!readOnly && (
        <Tooltip label={t('重命名')}>
          <button
            type="button"
            aria-label={t('重命名')}
            onClick={() => setDraft(person.name)}
            className="flex size-7 shrink-0 items-center justify-center rounded-full text-muted transition-colors hover:bg-fg/5 hover:text-fg"
          >
            <Pencil className="size-4" strokeWidth={1.7} />
          </button>
        </Tooltip>
      )}
    </div>
  )
}
