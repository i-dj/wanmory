import {
  ArrowDown,
  ArrowDownUp,
  ArrowUp,
  CalendarPlus,
  Camera,
  Check,
  Clapperboard,
  Funnel,
  Heart,
  Image,
  Layers,
  LayoutGrid,
  type LucideIcon,
  RectangleHorizontal,
  Square,
  Video,
} from 'lucide-react'
import { createContext, type ReactNode, useContext, useEffect, useState } from 'react'
import Popover, {
  choiceClass,
  MenuDivider,
  menuItemClass,
  menuPad,
  menuTitle,
  type PopoverAlign,
} from '@/components/ui/Popover'
import Tooltip from '@/components/ui/Tooltip'
import UserAvatar from '@/components/ui/UserAvatar'
import type { GridLayout } from '@/hooks/useGridLayout'
import { EMBEDDED, TOOLBAR_ICON } from '@/lib/base'
import { cx } from '@/lib/cx'
import { getSharing, listUsers, type MediaKind, type User } from '@/lib/api'
import { useCurrentUser } from '@/lib/session'
import { MEDIA_KINDS } from '@/lib/views'
import { t } from '@/i18n'

// 照片页左上角的几个下拉菜单（日历旁边）：排序、筛选、显示大小。按钮是图标加一个小箭头，菜单里选中的那项前面打勾。
// 内嵌进 YesNAS 时：每组上面一个小标题，每行前面是图标，选中的整行亮一点，不打勾、不画分隔线

// MenuAlign 是这些下拉菜单（和日历）往哪边展开：在工具栏左边时从按钮左边往右展开（start），
// 挪到右边时（「收藏」）从按钮右边往左展开（end），不伸出窗口；group 见 Popover
export const MenuAlign = createContext<PopoverAlign>('start')

// SortBy、SortDir 是「排序」菜单的两组：按拍摄时间、添加时间（「收藏」里是收藏时间）排，升序（旧的在前）还是降序（新的在前）
export type SortBy = 'taken' | 'added' | 'favorited'
export type SortDir = 'desc' | 'asc'
export interface SortChoice {
  by: SortBy
  dir: SortDir
}
export const DEFAULT_SORT: SortChoice = { by: 'taken', dir: 'desc' }
const SORT_LABELS: Record<SortBy, string> = { taken: t('拍摄日期'), added: t('添加日期'), favorited: t('收藏日期') }
const SORT_ICONS: Record<SortBy, LucideIcon> = { taken: Camera, added: CalendarPlus, favorited: Heart }
const KIND_ICONS: Record<MediaKind, LucideIcon> = { photo: Image, video: Video, gif: Clapperboard }

// SortMenu：options 是第一组有哪几种（默认拍摄日期、添加日期；「收藏」里是收藏日期、拍摄日期）
export function SortMenu({
  value,
  onChange,
  options = ['taken', 'added'],
  defaultValue = DEFAULT_SORT,
}: {
  value: SortChoice
  onChange: (value: SortChoice) => void
  options?: SortBy[]
  defaultValue?: SortChoice // 这个分类默认怎么排；选的不是它时按钮亮一点
}) {
  return (
    <MenuButton
      icon={ArrowDownUp}
      label={t('排序')}
      active={value.by !== defaultValue.by || value.dir !== defaultValue.dir}
    >
      {(close) => (
        <>
          <Group label={t('排序依据')}>
            {options.map((by) => (
              <Item
                key={by}
                icon={SORT_ICONS[by]}
                checked={value.by === by}
                onClick={() => (onChange({ ...value, by }), close())}
              >
                {SORT_LABELS[by]}
              </Item>
            ))}
          </Group>
          <Group label={t('排列顺序')} divided>
            <Item
              icon={ArrowUp}
              checked={value.dir === 'asc'}
              onClick={() => (onChange({ ...value, dir: 'asc' }), close())}
            >
              {t('升序')}
              <span className={hintClass}>{t('从旧到新')}</span>
            </Item>
            <Item
              icon={ArrowDown}
              checked={value.dir === 'desc'}
              onClick={() => (onChange({ ...value, dir: 'desc' }), close())}
            >
              {t('降序')}
              <span className={hintClass}>{t('从新到旧')}</span>
            </Item>
          </Group>
        </>
      )}
    </MenuButton>
  )
}

// FilterMenu：全部、照片、视频、动图。照片、视频、动图可以多选，点一下勾上、再点取消；
// 「全部」是都不筛（三种都勾上也算全部）。多选时菜单不收起，方便接着勾
// 下面一组是谁的照片：和「全部」一样，先是「所有人」、一条分隔线，再是我自己和分享了照片给我的人（可以多选，前面是头像）。
// 照片默认只有上传的人看得到，所以这里只列看得到他照片的人；没人分享给我时不显示这一组。
// 竖着一人一行：名字长短不一、人多了也放得下，和上面照片、视频那几行一样
export function FilterMenu({
  value,
  onChange,
  uploaders,
  onUploaders,
  membersOnly = false,
}: {
  value: MediaKind[]
  onChange: (value: MediaKind[]) => void
  uploaders: string[]
  onUploaders: (ids: string[]) => void
  membersOnly?: boolean // 只有「成员」一组，没有全部、照片、视频、动图（足迹用）；没人分享给我时整个按钮都不显示
}) {
  const { user, guest } = useCurrentUser()
  const [members, setMembers] = useState<User[]>([])
  useEffect(() => {
    if (guest) return
    let alive = true
    void Promise.all([listUsers(), getSharing()]).then(([users, sharing]) => {
      if (!alive) return
      // 我在最前，后面是分享给我的人（分享得多的在前）
      const byId = new Map(users.map((u) => [u.id, u]))
      const list = [byId.get(user.id) ?? user]
      for (const s of sharing.sharers)
        list.push(byId.get(s.id) ?? { ...user, id: s.id, name: s.name, avatar: null, avatar_style: '' })
      setMembers(list)
    })
    return () => {
      alive = false
    }
  }, [guest, user])
  const toggle = (kind: MediaKind) => {
    const next = value.includes(kind) ? value.filter((k) => k !== kind) : [...value, kind]
    onChange(next.length === MEDIA_KINDS.length ? [] : MEDIA_KINDS.map((k) => k.kind).filter((k) => next.includes(k)))
  }
  // 勾上、取消一个成员；都勾上了也算「所有人」
  const toggleMember = (id: string) => {
    const next = uploaders.includes(id) ? uploaders.filter((u) => u !== id) : [...uploaders, id]
    onUploaders(next.length === members.length ? [] : members.map((m) => m.id).filter((m) => next.includes(m)))
  }
  if (membersOnly && members.length <= 1) return null
  return (
    <MenuButton icon={Funnel} label={t('筛选')} active={value.length > 0 || uploaders.length > 0}>
      {(close) => (
        <>
          {!membersOnly && (
            <Group label={t('媒体类型')}>
              <Item
                icon={Layers}
                checked={value.length === 0}
                onClick={() => {
                  onChange([])
                  close()
                }}
              >
                {t('全部')}
              </Item>
              {!EMBEDDED && <MenuDivider />}
              {MEDIA_KINDS.map(({ kind, label }) => (
                <Item
                  key={kind}
                  icon={KIND_ICONS[kind]}
                  role="menuitemcheckbox"
                  checked={value.includes(kind)}
                  onClick={() => toggle(kind)}
                >
                  {label}
                </Item>
              ))}
            </Group>
          )}
          {members.length > 1 && (
            <Group label={t('成员')} divided={!membersOnly}>
              {/* 内嵌时不写「所有人」：一个都没勾就是所有人 */}
              {!EMBEDDED && (
                <>
                  <Item checked={uploaders.length === 0} onClick={() => (onUploaders([]), close())}>
                    {t('所有人')}
                  </Item>
                  <MenuDivider />
                </>
              )}
              {members.map((m) => (
                <Item
                  key={m.id}
                  role="menuitemcheckbox"
                  checked={uploaders.includes(m.id)}
                  onClick={() => toggleMember(m.id)}
                >
                  <span className={cx('flex min-w-0 items-center', EMBEDDED ? '-ml-0.5 gap-2.5' : 'gap-2')}>
                    <UserAvatar user={m} className="size-5.5 text-micro" />
                    <span className="truncate">{m.id === user.id ? t('我') : m.name}</span>
                  </span>
                </Item>
              ))}
            </Group>
          )}
        </>
      )}
    </MenuButton>
  )
}

// SIZES 是「显示大小」的几档，对应大约每行几张；窗口窄放不下时 useGridLayout 会再少一些
const SIZES: { label: string; columns: number }[] = [
  { label: t('小'), columns: 8 },
  { label: t('中等'), columns: 5 },
  { label: t('大'), columns: 3 },
  { label: t('超大'), columns: 2 },
]

export function SizeMenu({ layout }: { layout: GridLayout }) {
  // 现在是哪一档：每行张数最接近的那档（以前用滑块调过的不一定正好是某一档）
  const current = SIZES.reduce((best, s) =>
    Math.abs(s.columns - layout.columns) < Math.abs(best.columns - layout.columns) ? s : best,
  )
  return (
    <MenuButton icon={LayoutGrid} label={t('显示大小')}>
      {(close) => (
        <>
          <Group label={t('缩略图大小')}>
            {SIZES.map((s, i) => (
              <Item
                key={s.label}
                art={<GridArt columns={5 - i} />}
                checked={s === current}
                disabled={s.columns > layout.maxColumns && s !== current} // 窗口太窄放不下这么多列
                onClick={() => {
                  layout.setColumns(s.columns)
                  close()
                }}
              >
                {s.label}
              </Item>
            ))}
          </Group>
          {EMBEDDED && (
            <Group label={t('显示比例')} divided>
              {[true, false].map((square) => (
                <Item
                  key={String(square)}
                  icon={square ? Square : RectangleHorizontal}
                  checked={layout.square === square}
                  onClick={() => (layout.setSquare(square), close())}
                >
                  {square ? t('方形') : t('原比例')}
                </Item>
              ))}
            </Group>
          )}
        </>
      )}
    </MenuButton>
  )
}

// GridArt 是「显示大小」每一档前面的小图：横竖各 columns 格
function GridArt({ columns }: { columns: number }) {
  const gap = columns > 3 ? 1.2 : 2
  const side = (16 - gap * (columns - 1)) / columns
  return (
    <svg viewBox="0 0 16 16" className="size-4 shrink-0" aria-hidden="true">
      {Array.from({ length: columns * columns }, (_, i) => (
        <rect
          key={i}
          x={(i % columns) * (side + gap) + 0.5}
          y={Math.floor(i / columns) * (side + gap) + 0.5}
          width={side - 1}
          height={side - 1}
          rx={0.6}
          fill={columns > 3 ? 'currentColor' : 'none'}
          stroke="currentColor"
        />
      ))}
    </svg>
  )
}

// MenuButton 是工具组里的圆形图标按钮，点开下拉菜单。active 时（选的不是默认）底色亮一点、右上角一个小点，看得出筛过、排过
function MenuButton({
  icon: Icon,
  label,
  active,
  children,
}: {
  icon: LucideIcon
  label: string
  active?: boolean
  children: (close: () => void) => ReactNode
}) {
  const [open, setOpen] = useState(false)
  const close = () => setOpen(false)
  const align = useContext(MenuAlign)
  return (
    <Popover
      open={open}
      onClose={close}
      align={align}
      className={cx(EMBEDDED ? 'min-w-52' : 'min-w-40', menuPad)}
      trigger={
        <Tooltip label={open ? null : label}>
          <button
            type="button"
            aria-label={label}
            aria-haspopup="menu"
            aria-expanded={open}
            onClick={() => setOpen((o) => !o)}
            className={cx(
              'relative flex size-7 items-center justify-center rounded-full text-muted transition-colors hover:bg-fg/[0.06] hover:text-fg',
              TOOLBAR_ICON,
              (open || active) && 'bg-fg/[0.07] text-fg',
            )}
          >
            <Icon className="size-4" strokeWidth={1.8} />
            {/* 排过、筛过（不是默认的）：右上角一个橙色小点 */}
            {active && <span className="absolute top-1.5 right-1.5 size-1.5 rounded-full bg-accent" />}
          </button>
        </Tooltip>
      }
    >
      <div role="none">{children(close)}</div>
    </Popover>
  )
}

const hintClass = EMBEDDED ? 'text-caption opacity-80' : 'text-caption text-muted'

// Group 是菜单里的一组。内嵌时上面写着小标题；单独运行时不写，和上一组之间（divided）画一条分隔线
function Group({ label, divided, children }: { label: string; divided?: boolean; children: ReactNode }) {
  if (!EMBEDDED)
    return (
      <>
        {divided && <MenuDivider />}
        {children}
      </>
    )
  return (
    <div role="group" aria-label={label} className={cx('flex flex-col gap-1', divided && 'mt-4')}>
      <div className={menuTitle} aria-hidden="true">
        {label}
      </div>
      {children}
    </div>
  )
}

// Item 是菜单里的一项：前面留一格放勾，选中的打勾。内嵌时前面是图标（icon，或者现成的小图 art），选中的整行亮一点
function Item({
  icon: Icon,
  art,
  checked,
  disabled,
  role = 'menuitemradio',
  onClick,
  children,
}: {
  icon?: LucideIcon
  art?: ReactNode
  checked: boolean
  role?: 'menuitemradio' | 'menuitemcheckbox' // 单选的一组还是可以多选的
  disabled?: boolean
  onClick: () => void
  children: ReactNode
}) {
  return (
    <button
      type="button"
      role={role}
      aria-checked={checked}
      disabled={disabled}
      onClick={onClick}
      className={cx(menuItemClass, EMBEDDED ? choiceClass(checked) : 'text-fg')}
    >
      {EMBEDDED ? (
        (art ?? (Icon && <Icon className="size-4 shrink-0" strokeWidth={1.8} />))
      ) : (
        <Check className={cx('size-4 shrink-0 text-accent', !checked && 'invisible')} strokeWidth={2.4} />
      )}
      <span className="flex min-w-0 flex-1 items-baseline justify-between gap-3">{children}</span>
    </button>
  )
}
