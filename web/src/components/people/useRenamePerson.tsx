import { type ReactNode, useState } from 'react'
import DialogButton from '@/components/ui/DialogButton'
import Modal, { DialogActions } from '@/components/ui/Modal'
import { facePortraitUrl, mergePeople, type Person, renamePerson } from '@/lib/api'
import { showError } from '@/lib/dialog'
import { t } from '@/i18n'

// useRenamePerson 给人物起名字（人物页、人物的页面都用）：和别人重名时先问是不是同一个人，是就合并。
// dialog 放进页面里；合并以后调 onMerged，告诉并到了谁那里
export function useRenamePerson(
  people: Person[] | null,
  onChanged: () => void | Promise<void>,
  onMerged?: (into: Person) => void,
): { rename: (person: Person, name: string) => Promise<void>; dialog: ReactNode } {
  const [duplicate, setDuplicate] = useState<{ person: Person; other: Person; name: string } | null>(null)
  const rename = async (person: Person, name: string) => {
    const other = people?.find((o) => o.id !== person.id && o.name && sameName(o.name, name))
    if (other) {
      setDuplicate({ person, other, name })
      return
    }
    await saveName(person, name)
  }
  const saveName = async (person: Person, name: string) => {
    try {
      await renamePerson(person.id, name)
      await onChanged()
    } catch (e) {
      showError(t('名字没有保存成功'), e)
    }
  }
  const dialog = duplicate && (
    <DuplicateNameDialog
      {...duplicate}
      onClose={() => setDuplicate(null)}
      onSeparate={async () => {
        setDuplicate(null)
        await saveName(duplicate.person, duplicate.name)
      }}
      onMerged={async (into) => {
        setDuplicate(null)
        onMerged?.(into)
        await onChanged()
      }}
    />
  )
  return { rename, dialog }
}

// DuplicateNameDialog：起的名字已经有人用了，问是不是同一个人。是就合并（合到照片多的那个），
// 不是就照样起这个名字（两个人同名）
function DuplicateNameDialog({
  person,
  other,
  name,
  onClose,
  onSeparate,
  onMerged,
}: {
  person: Person
  other: Person
  name: string
  onClose: () => void
  onSeparate: () => Promise<void>
  onMerged: (into: Person) => Promise<void>
}) {
  const [busy, setBusy] = useState(false)
  const merge = async () => {
    setBusy(true)
    const into = person.assets > other.assets ? person : other
    try {
      await mergePeople([person.id, other.id], into.id, name)
      await onMerged(into)
    } catch (e) {
      showError(t('没有合并成功'), e)
      setBusy(false)
    }
  }
  return (
    <Modal title={t('已经有叫「{name}」的人了', { name })} onClose={onClose}>
      <div>
        <div className="flex gap-3">
          {[person, other].map((p) => (
            <span key={p.id} className="aspect-3/4 w-24 overflow-hidden rounded-item bg-line">
              {p.cover && <img src={facePortraitUrl(p.cover)} alt="" className="size-full object-cover" />}
            </span>
          ))}
        </div>
        <p className="mt-3 text-body">
          {t('是同一个人吗？合并后他们的 {n} 张照片会归到「{name}」下面。', { n: person.assets + other.assets, name })}
        </p>
      </div>
      <DialogActions>
        <DialogButton disabled={busy} onClick={() => void onSeparate()}>
          {t('不是同一个人')}
        </DialogButton>
        <DialogButton variant="primary" disabled={busy} onClick={merge}>
          {busy ? t('合并中…') : t('是，合并')}
        </DialogButton>
      </DialogActions>
    </Modal>
  )
}

// sameName：名字一样（不管前后空格、大小写）
const sameName = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase()
