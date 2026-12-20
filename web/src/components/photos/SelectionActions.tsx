import {
  CalendarClock,
  Download,
  Ellipsis,
  Eye,
  EyeOff,
  FolderMinus,
  FolderPlus,
  Heart,
  MapPin,
  RotateCcw,
  Share,
  Star,
  Trash2,
  UserMinus,
  UserPlus,
  UserRound,
  UserRoundCog,
  UsersRound,
} from 'lucide-react'
import { type ReactNode, useCallback, useRef, useState } from 'react'
import Popover, {
  MenuDivider,
  MenuItem,
  menuItemClass,
  menuPad,
  menuTitle,
  ToolbarButton,
} from '@/components/ui/Popover'
import { useDismiss } from '@/hooks/useDismiss'
import AlbumCover from '@/components/albums/AlbumCover'
import {
  type Album,
  type Asset,
  type AssetPatch,
  faceThumbUrl,
  isSynced,
  type MoveTarget,
  type Person,
  purgePreview,
} from '@/lib/api'
import { askHost, EMBEDDED, hasHostTasks, TOOLBAR_BUTTON } from '@/lib/base'
import { cx } from '@/lib/cx'
import { deleteText } from '@/lib/deleteText'
import { shareAssets } from '@/lib/share'
import { useCurrentUser } from '@/lib/session'
import { useMembers } from '@/hooks/useMembers'
import { askConfirm, showAlert } from '@/lib/dialog'
import DeleteConfirm from './DeleteConfirm'
import ShareDialog from './ShareDialog'
import { t } from '@/i18n'

type Scope = 'normal' | 'hidden' | 'deleted'

// SelectionActions 是选中照片后工具栏上出现的按钮：删除、收藏、星级、放进相册，其余的（下载、批量调整
// 日期和时间、批量修改位置、隐藏、从相册移除）收在「更多」里。「最近删除」里是恢复、下载和永久删除。大图查看器的顶栏也用它，操作的是当前那一张。
export default function SelectionActions({
  assets,
  scope,
  busy,
  albums,
  album,
  onApply,
  onDownload,
  onAddToAlbum,
  onCreateAlbum,
  onRemoveFromAlbum,
  onPurge,
  person,
  people,
  onMovePerson,
  onEditDate,
  onEditLocation,
  menuExtra,
}: {
  assets: Asset[] // 选中的照片
  scope: Scope
  busy: boolean // 正在保存，按钮先不能点
  albums: Album[]
  album?: Album // 正在看的相册，更多菜单里多一项「从相册移除」
  onApply: (patch: AssetPatch) => void
  onDownload: () => void
  onAddToAlbum: (album: Album) => void
  onCreateAlbum: () => void // 用选中的照片新建相册
  onRemoveFromAlbum: () => void
  onPurge?: (originals?: boolean) => void // 「最近删除」里永久删除
  person?: Person // 正在看某个人的照片：多一个「人物」按钮，「不是这个人」或者移到别人
  people?: Person[]
  onMovePerson?: (target: MoveTarget) => void
  onEditDate?: () => void // 批量调整日期和时间（选了好几张时；一张的在信息栏里改）
  onEditLocation?: () => void // 批量修改位置
  menuExtra?: (close: () => void) => ReactNode // 放在「更多」菜单最上面的几项（大图查看器的照片信息等），close 收起菜单
}) {
  const [sharing, setSharing] = useState(false)
  const { user } = useCurrentUser()
  const members = useMembers()
  // 分享给成员：没有别的成员、选的都是别人分享给我的，就只在左下角说一句，不弹窗口
  const openShare = () => {
    if (![...members.keys()].some((id) => id !== user.id)) showAlert(t('暂无成员可分享'))
    else if (!assets.some((a) => a.uploaded_by === user.id)) showAlert(t('只能分享自己上传的照片'))
    else setSharing(true)
  }
  if (scope === 'deleted') {
    return (
      <div className="flex items-center gap-0.5">
        <ToolbarButton icon={RotateCcw} label={t('恢复')} disabled={busy} onClick={() => onApply({ deleted: false })} />
        <ToolbarButton icon={Download} label={t('下载')} onClick={onDownload} />
        {onPurge && <DeleteButton assets={assets} permanent disabled={busy} onConfirm={onPurge} />}
        {menuExtra && <MenuButton>{menuExtra}</MenuButton>}
      </div>
    )
  }

  const allFavorite = assets.every((a) => a.favorite)
  const rating = assets.every((a) => a.rating === assets[0]?.rating) ? (assets[0]?.rating ?? 0) : 0
  return (
    <div className="flex items-center gap-0.5">
      <DeleteButton assets={assets} disabled={busy} onConfirm={() => onApply({ deleted: true })} />
      <ToolbarButton
        icon={Heart}
        label={allFavorite ? t('取消收藏') : t('收藏')}
        filled={allFavorite}
        disabled={busy}
        onClick={() => onApply({ favorite: !allFavorite })}
      />
      <RatingButton rating={rating} disabled={busy} onRate={(r) => onApply({ rating: r })} />
      <AlbumButton albums={albums} current={album} disabled={busy} onAdd={onAddToAlbum} onCreate={onCreateAlbum} />
      <ToolbarButton icon={UsersRound} label={t('分享给成员')} disabled={busy} onClick={openShare} />
      {sharing && <ShareDialog assets={assets} onClose={() => setSharing(false)} />}
      {person && onMovePerson && (
        <PersonButton person={person} people={people ?? []} disabled={busy} onMove={onMovePerson} />
      )}
      <MoreButton
        count={assets.length}
        video={assets.every((a) => a.type === 'video')}
        hidden={scope === 'hidden'}
        inAlbum={!!album && !isSynced(album)} // 自动同步的智能相册不能手动移除
        disabled={busy}
        onDownload={onDownload}
        onShare={() => shareAssets(assets, onDownload)}
        onHide={(hidden) => onApply({ hidden })}
        onRemoveFromAlbum={onRemoveFromAlbum}
        onEditDate={onEditDate}
        onEditLocation={onEditLocation}
        extra={menuExtra}
      />
    </div>
  )
}

// DeleteButton 先在按钮下面弹出确认，确认后放进「最近删除」。点外面或按 Esc 取消
// permanent 是「最近删除」里的永久删除；label 给了时是一个文字按钮（「全部永久删除」），不然是垃圾桶图标
export function DeleteButton({
  assets,
  total,
  permanent,
  label,
  disabled,
  onConfirm,
}: {
  assets: Asset[]
  total?: number
  permanent?: boolean
  label?: string
  disabled: boolean
  onConfirm: (originals?: boolean) => void // originals：永久删除时勾没勾「同时删除源文件」，没问过是空的
}) {
  const [open, setOpen] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  const anchor = useRef<HTMLDivElement>(null)
  useDismiss(anchor, open, close)
  // 成员只能删除自己传的照片，管理员能删任何人的（服务器也会检查）：选了别人的，点了只说明为什么不能删
  const { user } = useCurrentUser()
  const blocked = !user.is_admin && total === undefined && assets.some((a) => a.uploaded_by !== user.id)
  // 内嵌进 YesNAS 时用它的确认框（不能删时是一句提示），不弹自己那张卡片
  const ask = async () => {
    if (!hasHostTasks()) return setOpen((o) => !o)
    const text = deleteText(assets, total, permanent)
    if (blocked) return showAlert(text.blocked, t('只能删除自己上传的内容。') + t('如需删除，请联系管理员。'), 'warn')
    if (!permanent) {
      if (await askConfirm(text.title, { message: text.message, confirmLabel: text.confirm, danger: true })) onConfirm()
      return
    }
    // 永久删除：有来自照片来源的，原文件默认留着，能删的给一个复选框；问不到时也留着
    const p = await purgePreview(total === undefined ? assets.map((a) => a.id) : undefined).catch(() => null)
    const answer = await askHost({
      title: text.title,
      desc: p && !p.in_sources ? text.message : t('删除后无法恢复'),
      confirmText: text.confirm,
      cancelText: t('取消'),
      danger: true,
      ...(p?.deletable && {
        checkText: t('同时删除源文件'),
        checkHint: p.others
          ? t('还有 {m} 位成员也添加了这个文件夹，他们的相册里这些照片也会找不到原文件。', { m: p.others })
          : undefined,
      }),
    })
    if (answer) onConfirm(answer.checked)
  }
  return (
    <div ref={anchor} className="relative">
      {label ? (
        <button
          type="button"
          disabled={disabled}
          onClick={() => void ask()}
          className={cx(
            'inline-flex h-9 items-center gap-1.5 rounded-lg border border-danger/25 bg-danger/10 px-3.5 text-body font-medium whitespace-nowrap text-danger transition-colors hover:bg-danger/15 disabled:cursor-not-allowed disabled:opacity-40',
            TOOLBAR_BUTTON,
          )}
        >
          <Trash2 className="size-4" strokeWidth={1.8} />
          {label}
        </button>
      ) : (
        <ToolbarButton
          icon={Trash2}
          label={permanent ? t('永久删除') : t('删除')}
          disabled={disabled}
          pressed={open}
          onClick={() => void ask()}
        />
      )}
      {open && (
        <DeleteConfirm
          assets={assets}
          total={total}
          permanent={permanent}
          align={label ? 'end' : 'center'}
          blocked={blocked}
          onConfirm={onConfirm}
          onClose={close}
        />
      )}
    </div>
  )
}

// RatingButton 弹出一排星星，点第几颗就是几星；选中的照片星级都一样时把它标出来
function RatingButton({
  rating,
  disabled,
  onRate,
}: {
  rating: number
  disabled: boolean
  onRate: (rating: number) => void
}) {
  const [open, setOpen] = useState(false)
  const [hover, setHover] = useState(0)
  const shown = hover || rating
  const rate = (r: number) => {
    setOpen(false)
    onRate(r)
  }
  return (
    <Popover
      open={open}
      onClose={() => setOpen(false)}
      className="p-3"
      trigger={
        <ToolbarButton
          icon={Star}
          label={t('星级')}
          filled={rating > 0}
          disabled={disabled}
          pressed={open}
          onClick={() => setOpen((o) => !o)}
        />
      }
    >
      <div className="flex items-center" onMouseLeave={() => setHover(0)}>
        {[1, 2, 3, 4, 5].map((n) => (
          <button
            key={n}
            type="button"
            aria-label={t('{n} 星', { n })}
            onMouseEnter={() => setHover(n)}
            onClick={() => rate(n)}
            className="flex size-7 items-center justify-center text-accent hover:scale-110"
          >
            <Star className={cx('size-5', n <= shown && 'fill-current')} strokeWidth={1.6} />
          </button>
        ))}
      </div>
      <button
        type="button"
        onClick={() => rate(0)}
        className="mt-2 w-full rounded-control py-1 text-caption text-muted hover:bg-line/60 hover:text-fg"
      >
        {t('清除星级')}
      </button>
    </Popover>
  )
}

// AlbumButton 弹出「新建相册」和已有的相册，点一个就把选中的照片放进去
function AlbumButton({
  albums,
  current,
  disabled,
  onAdd,
  onCreate,
}: {
  albums: Album[]
  current?: Album
  disabled: boolean
  onAdd: (album: Album) => void
  onCreate: () => void
}) {
  const [open, setOpen] = useState(false)
  const pick = (fn: () => void) => () => {
    setOpen(false)
    fn()
  }
  const others = albums.filter((a) => a.id !== current?.id && !isSynced(a)) // 自动同步的智能相册不能手动加
  return (
    <Popover
      open={open}
      onClose={() => setOpen(false)}
      className={cx('w-60', menuPad)}
      trigger={
        <ToolbarButton
          icon={FolderPlus}
          label={t('添加到相册')}
          disabled={disabled}
          pressed={open}
          onClick={() => setOpen((o) => !o)}
        />
      }
    >
      <MenuItem icon={FolderPlus} label={t('新建相册…')} onClick={pick(onCreate)} />
      {others.length > 0 && (
        <>
          <MenuDivider />
          <p className={menuTitle}>{t('添加到')}</p>
          <div className="max-h-64 overflow-y-auto">
            {others.map((a) => (
              <button
                key={a.id}
                type="button"
                role="menuitem"
                onClick={pick(() => onAdd(a))}
                className={cx(menuItemClass, EMBEDDED ? 'text-fg/75' : 'px-2')}
              >
                <AlbumCover album={a} className="size-6 rounded-item" />
                <span className="min-w-0 flex-1 truncate">{a.name}</span>
                <span className="text-caption text-muted tabular-nums">{a.count}</span>
              </button>
            ))}
          </div>
        </>
      )}
    </Popover>
  )
}

// PersonButton 在看某个人的照片时出现：这几张里其实不是他（认错了），或者应该是另一个人（两个人被认混了）。
// 「新的人物」把这几张单独拆成一个人，之后可以在人物页给他起名
function PersonButton({
  person,
  people,
  disabled,
  onMove,
}: {
  person: Person
  people: Person[]
  disabled: boolean
  onMove: (target: MoveTarget) => void
}) {
  const [open, setOpen] = useState(false)
  const pick = (target: MoveTarget) => () => {
    setOpen(false)
    onMove(target)
  }
  const others = people.filter((p) => p.id !== person.id)
  const name = person.name || t('这个人')
  return (
    <Popover
      open={open}
      onClose={() => setOpen(false)}
      className={cx('w-64', menuPad)}
      trigger={
        <ToolbarButton
          icon={UserRoundCog}
          label={t('人物')}
          disabled={disabled}
          pressed={open}
          onClick={() => setOpen((o) => !o)}
        />
      }
    >
      <MenuItem icon={UserMinus} label={t('不是「{name}」', { name })} onClick={pick(null)} />
      <MenuDivider />
      <p className={menuTitle}>{t('移到')}</p>
      <MenuItem icon={UserPlus} label={t('新的人物')} onClick={pick({ newName: '' })} />
      <div className="max-h-64 overflow-y-auto">
        {others.map((p) => (
          <button
            key={p.id}
            type="button"
            role="menuitem"
            onClick={pick({ person: p.id })}
            className={cx(menuItemClass, EMBEDDED ? 'text-fg/75' : 'px-2')}
          >
            <span className="flex size-6 shrink-0 items-center justify-center overflow-hidden rounded-full bg-line">
              {p.cover ? (
                <img src={faceThumbUrl(p.cover)} alt="" className="size-full object-cover" />
              ) : (
                <UserRound className="size-4 text-muted" />
              )}
            </span>
            <span className={cx('min-w-0 flex-1 truncate', !p.name && 'text-muted')}>{p.name || t('未命名的人')}</span>
            <span className="text-caption text-muted tabular-nums">{p.assets}</span>
          </button>
        ))}
      </div>
    </Popover>
  )
}

// MoreButton 是「更多」菜单：下载、分享、调整日期和时间、修改位置、隐藏（或取消隐藏）、从相册移除；extra 放在最上面
function MoreButton({
  count,
  video,
  hidden,
  inAlbum,
  disabled,
  onDownload,
  onShare,
  onHide,
  onRemoveFromAlbum,
  onEditDate,
  onEditLocation,
  extra,
}: {
  count: number
  video: boolean // 选的都是视频：菜单里不说「原图」
  hidden: boolean // 在「已隐藏」里
  inAlbum: boolean
  disabled: boolean
  onDownload: () => void
  onShare: () => void
  onHide: (hidden: boolean) => void
  onRemoveFromAlbum: () => void
  onEditDate?: () => void
  onEditLocation?: () => void
  extra?: (close: () => void) => ReactNode
}) {
  return (
    <MenuButton>
      {(close) => {
        const pick = (fn: () => void) => () => {
          close()
          fn()
        }
        return (
          <>
            {extra && (
              <>
                {extra(close)}
                <MenuDivider />
              </>
            )}
            <MenuItem
              icon={Download}
              label={count > 1 ? t('下载 {count} 项', { count }) : video ? t('下载原视频') : t('下载原图')}
              onClick={pick(onDownload)}
            />
            <MenuItem icon={Share} label={t('外部分享…')} onClick={pick(onShare)} />
            {onEditDate && (
              <MenuItem
                icon={CalendarClock}
                label={t('调整日期和时间')}
                disabled={disabled}
                onClick={pick(onEditDate)}
              />
            )}
            {onEditLocation && (
              <MenuItem icon={MapPin} label={t('修改位置')} disabled={disabled} onClick={pick(onEditLocation)} />
            )}
            {hidden ? (
              <MenuItem icon={Eye} label={t('取消隐藏')} disabled={disabled} onClick={pick(() => onHide(false))} />
            ) : (
              <MenuItem icon={EyeOff} label={t('隐藏')} disabled={disabled} onClick={pick(() => onHide(true))} />
            )}
            {inAlbum && (
              <>
                <MenuDivider />
                <MenuItem
                  icon={FolderMinus}
                  label={t('从相册移除')}
                  danger
                  disabled={disabled}
                  onClick={pick(onRemoveFromAlbum)}
                />
              </>
            )}
          </>
        )
      }}
    </MenuButton>
  )
}

// MenuButton 是工具栏最右边的「…」按钮和它弹出的菜单；children 拿到 close，点了某一项后收起菜单
function MenuButton({ children }: { children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  return (
    <Popover
      open={open}
      onClose={close}
      align="end"
      className={cx(EMBEDDED ? 'w-56' : 'w-48', menuPad)}
      trigger={<ToolbarButton icon={Ellipsis} label={t('更多')} pressed={open} onClick={() => setOpen((o) => !o)} />}
    >
      {children(close)}
    </Popover>
  )
}
