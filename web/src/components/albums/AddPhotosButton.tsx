import { FolderOpen, ImagePlus, Images, Library, type LucideIcon, MonitorUp } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import Popover from '@/components/ui/Popover'
import { openFilePicker, UPLOAD_ACCEPT } from '@/components/photos/UploadButton'
import { EMBEDDED, TOOLBAR_BUTTON } from '@/lib/base'
import { cx } from '@/lib/cx'
import { t } from '@/i18n'

// AddPhotosButton 是相册里工具栏右边的「添加照片」，样子和相册页的「新建相册」一样（实心主按钮）：弹出两个选择，从图库挑已有的照片，或者从电脑上传新的。
// 内嵌进 YesNAS 时小一些（TOOLBAR_BUTTON），窄屏上只有图标，不把后面的播放挤出去。
// 刚建好相册时自动弹出（autoOpen），直接接着加照片。
export default function AddPhotosButton({
  autoOpen,
  onAutoOpened,
  onPickFromLibrary,
  onFiles,
  onImportFolder,
}: {
  autoOpen: boolean
  onAutoOpened: () => void
  onPickFromLibrary: () => void
  onFiles: (files: FileList) => void
  onImportFolder?: () => void // 内嵌进 YesNAS 时有：从 NAS 上的文件夹导入，代替「从电脑添加」
}) {
  const [open, setOpen] = useState(false)
  const input = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!autoOpen) return
    setOpen(true)
    onAutoOpened()
  }, [autoOpen, onAutoOpened])

  return (
    <>
      <Popover
        open={open}
        onClose={() => setOpen(false)}
        align="end"
        className={EMBEDDED ? 'w-72 p-3' : 'w-72 p-2'}
        trigger={
          <button
            type="button"
            onClick={() => setOpen((o) => !o)}
            className={cx(
              'inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-transparent bg-fg px-3.5 text-body font-medium whitespace-nowrap text-page transition-colors hover:bg-fg/85 disabled:cursor-not-allowed disabled:opacity-40',
              TOOLBAR_BUTTON,
              EMBEDDED && 'max-md:px-2.5',
            )}
          >
            <ImagePlus className={cx('size-4', EMBEDDED && 'pointer-fine:size-3.5')} strokeWidth={2} />
            <span className={cx(EMBEDDED && 'max-md:sr-only')}>{t('添加照片')}</span>
          </button>
        }
      >
        <p className={cx('text-caption text-muted', EMBEDDED ? 'px-3 pt-1 pb-2' : 'px-2.5 pt-1 pb-2 font-semibold')}>
          {EMBEDDED ? t('添加照片到当前相册') : t('添加照片到这个相册')}
        </p>
        <Choice
          icon={EMBEDDED ? Images : Library}
          title={t('从图库添加')}
          detail={EMBEDDED ? t('选择已上传的照片') : t('挑选已经上传过的照片')}
          onClick={() => {
            setOpen(false)
            onPickFromLibrary()
          }}
        />
        {onImportFolder ? (
          <Choice
            icon={FolderOpen}
            title={t('从文件夹导入')}
            detail={t('导入文件夹中的照片和视频')}
            onClick={() => {
              setOpen(false)
              onImportFolder()
            }}
          />
        ) : (
          <Choice
            icon={MonitorUp}
            title={t('从电脑添加')}
            detail={t('上传新的照片和视频，传完自动放进相册')}
            onClick={() => {
              setOpen(false)
              openFilePicker(input.current)
            }}
          />
        )}
      </Popover>
      <input
        ref={input}
        type="file"
        multiple
        accept={UPLOAD_ACCEPT}
        hidden
        onChange={(e) => {
          if (e.target.files?.length) onFiles(e.target.files)
          e.target.value = ''
        }}
      />
    </>
  )
}

function Choice({
  icon: Icon,
  title,
  detail,
  onClick,
}: {
  icon: LucideIcon
  title: string
  detail: string
  onClick: () => void
}) {
  // 内嵌时和工具栏上的菜单一样：灰的图标和字，指上去整行亮一点
  if (EMBEDDED)
    return (
      <button
        type="button"
        role="menuitem"
        onClick={onClick}
        className="mt-1 flex w-full items-center gap-3 rounded-item px-3 py-2.5 text-left text-fg/75 transition-colors hover:bg-fg/[0.05] hover:text-fg focus-visible:bg-fg/[0.05] focus-visible:text-fg focus-visible:outline-none"
      >
        <Icon className="size-4 shrink-0" strokeWidth={1.8} />
        <span className="min-w-0">
          <span className="block text-body font-medium">{title}</span>
          <span className="block text-caption text-muted">{detail}</span>
        </span>
      </button>
    )
  return (
    <button
      type="button"
      role="menuitem"
      onClick={onClick}
      className="group flex w-full items-center gap-3 rounded-control p-2.5 text-left transition hover:bg-accent-soft active:scale-[0.98]"
    >
      <span className="flex size-10 shrink-0 items-center justify-center rounded-control bg-accent-soft text-accent transition group-hover:bg-accent group-hover:text-on-accent">
        <Icon className="size-5" strokeWidth={1.7} />
      </span>
      <span className="min-w-0">
        <span className="block text-body font-medium">{title}</span>
        <span className="block text-caption text-muted">{detail}</span>
      </span>
    </button>
  )
}
