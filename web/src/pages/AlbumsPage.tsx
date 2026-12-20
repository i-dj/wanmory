import PageHeader from '@/components/layout/PageHeader'
import { ALBUM_GRID } from '@/components/ui/CoverCard'
import { CirclePlus, ImageIcon, Lock, Plus, Sparkles } from 'lucide-react'
import { useState } from 'react'
import EmptyState from '@/components/ui/EmptyState'
import SoftImage from '@/components/ui/SoftImage'
import { cx } from '@/lib/cx'
import AlbumMenu from '@/components/albums/AlbumMenu'
import CoverPicker from '@/components/albums/CoverPicker'
import PrivacyDialog from '@/components/albums/PrivacyDialog'
import { Button } from '@/components/ui/Modal'
import { type Album, assetThumbUrl, isSynced } from '@/lib/api'
import { filesFromDrop } from '@/hooks/useFileDrop'
import { uploadQueue } from '@/lib/uploads'
import { useCurrentUser } from '@/lib/session'
import { albumPath } from '@/lib/views'
import { t } from '@/i18n'
import { EMBEDDED, withBase } from '@/lib/base'

// AlbumsPage 是「相册」：所有相册一张张方形封面卡片，名字和张数写在封面下方。
// 点卡片打开相册；鼠标移上去右上角出现「…」，在卡片上右键也是同一个菜单（修改封面、重命名 / 智能相册的条件、删除）。
// 私有相册封面左上角一把锁；别人建的共享相册，张数后面写建的人的名字。右上角「新建相册」。
// 把照片、视频（或者整个文件夹）拖到某个相册的封面上松开，就传进这个相册；按条件自动同步的智能相册不能拖
export default function AlbumsPage({
  albums,
  navigate,
  onNew,
  onEdit,
  onDelete,
  onChanged,
}: {
  albums: Album[] | null // 还没读到时为 null
  navigate: (to: string) => void
  onNew: () => void
  onEdit: (album: Album) => void
  onDelete: (album: Album) => void
  onChanged: () => void // 改了封面：刷新相册列表
}) {
  const [context, setContext] = useState<{ id: string; x: number; y: number } | null>(null) // 右键的哪个相册、在哪
  const [picking, setPicking] = useState<Album | null>(null) // 正在给哪个相册选封面
  const [privacy, setPrivacy] = useState<Album | null>(null) // 正在改哪个相册的「谁能看」
  const { user, guest } = useCurrentUser() // 访客：不能新建、改相册
  const [dropOn, setDropOn] = useState<string | null>(null) // 文件正拖在哪个相册的封面上
  const hasFiles = (e: React.DragEvent) => e.dataTransfer.types.includes('Files')
  return (
    <section>
      <PageHeader
        title={t('相册')}
        subtitle={albums?.length ? t('{v0} 个相册', { v0: albums.length.toLocaleString() }) : ''}
        right={
          !guest && (
            <Button primary toolbar onClick={onNew}>
              <span className="flex items-center gap-1">
                <Plus className="size-4" strokeWidth={2.2} />
                {t('新建相册')}
              </span>
            </Button>
          )
        }
      />

      {albums && albums.length === 0 && (
        <EmptyState
          icon={EMBEDDED ? CirclePlus : ImageIcon}
          title={t('还没有相册')}
          hint={t('点右上角「新建相册」，或者在图库里选中照片后放进新相册。')}
        />
      )}

      <ul className={cx('mt-6', ALBUM_GRID)}>
        {albums?.map((album) => (
          <li
            key={album.id}
            onDragOver={(e) => {
              if (guest || isSynced(album) || !hasFiles(e)) return
              e.preventDefault()
              e.stopPropagation()
              e.dataTransfer.dropEffect = 'copy'
              if (dropOn !== album.id) setDropOn(album.id)
            }}
            onDragLeave={(e) => {
              if (!e.currentTarget.contains(e.relatedTarget as Node)) setDropOn((d) => (d === album.id ? null : d))
            }}
            onDrop={(e) => {
              if (guest || isSynced(album) || !hasFiles(e)) return
              e.preventDefault()
              e.stopPropagation() // 不让整页的拖放再传一遍（那里会传到图库）
              setDropOn(null)
              void filesFromDrop(e.dataTransfer).then((files) => {
                if (files.length) uploadQueue.add(files, { album: album.id })
              })
            }}
            onContextMenu={(e) => {
              if (guest) return
              e.preventDefault()
              setContext({ id: album.id, x: e.clientX, y: e.clientY })
            }}
            className="group relative"
          >
            <a
              href={withBase(albumPath(album.id))}
              onClick={(e) => {
                e.preventDefault()
                navigate(albumPath(album.id))
              }}
              aria-label={album.name}
              className="block rounded-[16px] outline-none"
            >
              {/* 封面 */}
              <span className="relative block aspect-square overflow-hidden rounded-[16px] bg-line ring-accent ring-offset-2 ring-offset-page transition group-has-[a:focus-visible]:ring-2">
                {album.cover ? (
                  <SoftImage
                    key={album.cover}
                    blur={album.cover_blur}
                    src={assetThumbUrl(album.cover)}
                    alt=""
                    loading="lazy"
                    draggable={false}
                    className="absolute inset-0 size-full object-cover transition-transform duration-300 group-hover:scale-105"
                  />
                ) : (
                  <span className="flex size-full items-center justify-center bg-radial from-accent/10 to-transparent to-75%">
                    {album.kind === 'smart' ? (
                      <Sparkles className="size-14 text-accent/50" strokeWidth={1.1} />
                    ) : (
                      <ImageIcon className="size-14 text-muted/50" strokeWidth={1.1} />
                    )}
                  </span>
                )}
                {/* 拖着文件停在这个封面上：盖一层提示，松开就传进这个相册 */}
                {dropOn === album.id && (
                  <span className="absolute inset-0 flex items-center justify-center rounded-[16px] border-2 border-dashed border-accent bg-page/75 px-3 text-center text-body font-medium">
                    {t('松开放进{name}', { name: album.name })}
                  </span>
                )}
                {/* 私有相册：封面左上角一把锁 */}
                {album.private && (
                  <span
                    className="absolute top-2 left-2 flex size-7 items-center justify-center rounded-full bg-black/45 text-white backdrop-blur-md"
                    aria-label={t('仅自己可见')}
                  >
                    <Lock className="size-3.5" strokeWidth={2.2} />
                  </span>
                )}
              </span>
              {/* 名字和张数在封面下方 */}
              <span className="mt-3 block px-0.5">
                <span className="flex items-center gap-1.5">
                  <span className="truncate text-body font-medium">{album.name}</span>
                  {album.kind === 'smart' && (
                    <Sparkles className="size-3.5 shrink-0 text-accent" strokeWidth={2} aria-label={t('智能相册')} />
                  )}
                </span>
                <span className="mt-0.5 block truncate text-caption text-muted tabular-nums">
                  {t('{n} 项', { n: album.count })}
                  {album.owner && album.owner !== user.id && album.owner_name && ` · ${album.owner_name}`}
                </span>
              </span>
            </a>
            {/* 「…」在封面右上角：深色圆底，白色三个点 */}
            {!guest && (
              <div className="absolute top-2 right-2 rounded-full bg-black/45 opacity-0 backdrop-blur-md transition-opacity group-hover:opacity-100 pointer-coarse:opacity-100 focus-within:opacity-100 has-[[aria-expanded=true]]:opacity-100 [&_button]:text-white [&_button:hover]:bg-white/20">
                <AlbumMenu
                  album={album}
                  visible={false}
                  onEdit={() => onEdit(album)}
                  onDelete={() => onDelete(album)}
                  onChangeCover={() => setPicking(album)}
                  onPrivacy={() => setPrivacy(album)}
                  contextAt={context?.id === album.id ? context : null}
                  onContextClose={() => setContext(null)}
                />
              </div>
            )}
          </li>
        ))}
      </ul>
      {picking && <CoverPicker album={picking} onDone={onChanged} onClose={() => setPicking(null)} />}
      {privacy && <PrivacyDialog album={privacy} onDone={onChanged} onClose={() => setPrivacy(null)} />}
    </section>
  )
}
