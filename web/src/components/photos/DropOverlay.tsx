import { t } from '@/i18n'
import { EMBEDDED } from '@/lib/base'
import { cx } from '@/lib/cx'

// DropOverlay 是把文件拖进窗口时盖满整个窗口的提示。unsupported：拖着的文件传不了（例如 PDF）。
// 内嵌在 YesNAS 里时从它的顶栏下面开始（--host-top，见 lib/base.ts），不然上边的框会被顶栏盖住；
// 四周也不染色：右边滚动条那一条盖不到，染了会露出一道边
export default function DropOverlay({ unsupported }: { unsupported?: boolean }) {
  return (
    <div
      className={cx(
        'pointer-events-none fixed inset-0 z-50 flex items-center justify-center',
        EMBEDDED ? 'bg-page/80 p-4' : 'bg-accent/15 p-6',
      )}
      style={{ top: 'var(--host-top, 0px)' }}
    >
      <div
        className={cx(
          'flex size-full items-center justify-center rounded-dialog border-2 border-dashed border-accent text-center',
          EMBEDDED ? 'bg-accent/10' : 'bg-page/80',
        )}
      >
        <div>
          <p className="text-lg font-semibold">{unsupported ? t('不支持这种格式') : t('松开即可上传')}</p>
          <p className="mt-1 text-body text-muted">
            {unsupported
              ? t('支持 JPG、PNG、HEIC、WebP、MP4、MOV 等')
              : t('支持 JPG、PNG、HEIC、WebP、MP4、MOV 等，内容相同的文件不会重复保存')}
          </p>
        </div>
      </div>
    </div>
  )
}
