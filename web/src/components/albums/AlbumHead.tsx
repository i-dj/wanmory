import { Images, Lock } from 'lucide-react'
import type { ReactNode } from 'react'
import SoftImage from '@/components/ui/SoftImage'
import { type Album, assetThumbUrl } from '@/lib/api'
import { t } from '@/i18n'

// AlbumHead 是内嵌进 YesNAS 时相册页顶上那一行：小封面、相册名，下面一行灰字写私有、照片数量和大小；
// 右边（children）是播放回忆、添加照片。底下一条分割线，日历、排序这些在分割线下面第一个月份那一行
export default function AlbumHead({
  album,
  summary,
  children,
}: {
  album: Album
  summary: string // 「1079 张照片 · 41 个视频 · 12.1 GB」
  children?: ReactNode
}) {
  return (
    <section className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-3 border-b border-divider pb-5">
      <div className="relative size-16 shrink-0 overflow-hidden rounded-lg bg-line md:size-19">
        {album.cover ? (
          <SoftImage
            key={album.cover}
            blur={album.cover_blur}
            src={assetThumbUrl(album.cover)}
            alt=""
            draggable={false}
            className="absolute inset-0 size-full object-cover"
          />
        ) : (
          <Images className="absolute inset-0 m-auto size-6 text-muted" strokeWidth={1.6} />
        )}
      </div>
      <div className="min-w-0 flex-1">
        <h2 className="truncate text-[20px] leading-tight font-semibold tracking-tight md:text-[24px]">{album.name}</h2>
        <p className="mt-1.5 flex min-w-0 items-center gap-1.5 text-chip text-muted tabular-nums">
          {album.private && <Lock className="size-3.5 shrink-0" strokeWidth={1.8} />}
          <span className="truncate">
            {[album.kind === 'smart' && t('智能相册'), album.private && t('私有'), summary].filter(Boolean).join(' · ')}
          </span>
        </p>
      </div>
      <div className="flex shrink-0 items-center gap-3">{children}</div>
    </section>
  )
}
