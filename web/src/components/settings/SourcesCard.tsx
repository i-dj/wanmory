import { useCallback, useEffect, useState } from 'react'
import SettingsCard from '@/components/settings/SettingsCard'
import { Button } from '@/components/ui/Modal'
import { addSource, listSources, removeSource, scanSource, updateSource, type PhotoSource } from '@/lib/api'
import { EMBEDDED } from '@/lib/base'
import { askConfirm, showError } from '@/lib/dialog'
import { pickHostFolder } from '@/lib/nasImport'
import { t } from '@/i18n'

// SourcesCard 是「照片来源」：每个人在自己的设置里添加照片所在的文件夹（我的文件、共享文件夹、其他存储……），
// 相册只显示这些文件夹里的照片，原地读取、不复制不移动，里面新增的照片过一会儿自动出现。
// 选文件夹交给 YesNAS（只列出这个人能看到的），能不能读也由 YesNAS 确认。只在内嵌进 YesNAS 时显示
export default function SourcesCard() {
  const [list, setList] = useState<PhotoSource[] | null>(null)
  const [busy, setBusy] = useState(false)
  const load = useCallback(() => listSources().then(setList, () => {}), [])
  useEffect(() => {
    load()
    // 刚添加、刚点扫描后，扫描在后台跑，隔几秒刷新一次看进度
    const id = setInterval(load, 8000)
    return () => clearInterval(id)
  }, [load])
  if (!EMBEDDED) return null

  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true)
    try {
      await fn()
      await load()
    } catch (e) {
      showError(t('没有成功'), e)
    } finally {
      setBusy(false)
    }
  }
  const add = async () => {
    const path = await pickHostFolder(t('选择照片所在的文件夹'))
    if (path) await run(() => addSource(path))
  }
  const remove = async (s: PhotoSource) => {
    const ok = await askConfirm(t('移除 {name}？', { name: s.label }), {
      message: t('只是把这个文件夹和它的 {n} 张照片从相册里去掉，原文件不会被删除。', { n: s.photos }),
      confirmLabel: t('移除'),
      danger: true,
    })
    if (ok) await run(() => removeSource(s.id))
  }

  return (
    <SettingsCard
      title={t('照片来源')}
      description={t('相册只显示这些文件夹里的照片，原地读取，不复制也不移动。文件夹里新增的照片会自动出现。')}
      flush
      footer={list && list.length === 0 ? t('还没有添加文件夹') : undefined}
      footerActions={
        <Button primary onClick={add} disabled={busy}>
          {t('添加文件夹')}
        </Button>
      }
    >
      {list && list.length > 0 && (
        <ul className="divide-y divide-line">
          {list.map((s) => (
            <li key={s.id} className="card-px flex flex-wrap items-center gap-3 py-4">
              <div className="min-w-0 flex-1">
                <div className="truncate text-body font-medium">{s.label}</div>
                <div className="truncate font-mono text-caption text-muted">{s.host_path}</div>
                <div className="mt-1 text-caption text-muted">
                  {t('{n} 张', { n: s.photos })}
                  {s.read_only && ` · ${t('只读')}`}
                  {!s.enabled && ` · ${t('已暂停')}`}
                  {s.last_scan_at ? ` · ${t('上次扫描 {time}', { time: new Date(s.last_scan_at).toLocaleString() })}` : ` · ${t('还没有扫描')}`}
                </div>
                {s.last_error && <div className="mt-1 text-caption text-danger">{s.last_error}</div>}
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <Button disabled={busy || !s.enabled} onClick={() => run(() => scanSource(s.id))}>
                  {t('立即扫描')}
                </Button>
                <Button disabled={busy} onClick={() => run(() => updateSource(s.id, { enabled: !s.enabled }))}>
                  {s.enabled ? t('暂停') : t('恢复')}
                </Button>
                {!s.auto && (
                  <Button disabled={busy} onClick={() => remove(s)}>
                    {t('移除')}
                  </Button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </SettingsCard>
  )
}
