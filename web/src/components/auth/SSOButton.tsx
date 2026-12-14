import { ssoStartURL } from '@/lib/api'
import { cx } from '@/lib/cx'
import { t } from '@/i18n'

// SSOButton 是登录页、登录窗口里的「用 YesNAS 登录」：整页跳去 YesNAS，登录完回到现在这一页。
// 上面一条「或」分隔线，和下面的名字、密码登录分开
export default function SSOButton({ className }: { className?: string }) {
  return (
    <div className={className}>
      <a
        href={ssoStartURL(location.pathname + location.search + location.hash)}
        className={cx(
          'flex h-12 w-full items-center justify-center rounded-full border border-line bg-surface text-body font-semibold',
          'transition hover:bg-fg/5 active:scale-[0.99]',
        )}
      >
        {t('用 NAS 账号登录')}
      </a>
      <div className="my-6 flex items-center gap-3 text-caption text-muted">
        <span className="h-px flex-1 bg-line" />
        {t('或者用万象的名字和密码')}
        <span className="h-px flex-1 bg-line" />
      </div>
    </div>
  )
}
