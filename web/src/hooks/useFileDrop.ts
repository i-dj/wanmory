import { useEffect, useRef, useState } from 'react'
import { isMedia } from '@/components/photos/UploadButton'
import { t } from '@/i18n'
import { showAlert } from '@/lib/dialog'

// useFileDrop 让文件拖到窗口任意位置都能放下，返回现在是不是正拖着文件（用来显示提示）：
// 'media' 是能传的（或者还看不出来），'other' 是肯定传不了的（例如 PDF），没在拖是 false。
// 拖进来的可以是文件，也可以是文件夹：文件夹会一层层往里找，里面所有的照片、视频都传；别的文件跳过并提示，见 filesFromDrop。
// enabled 为 false 时不接收（例如在设置页）。
export function useFileDrop(enabled: boolean, onFiles: (files: File[]) => void) {
  const [dragging, setDragging] = useState<false | 'media' | 'other'>(false)
  const callback = useRef(onFiles)
  callback.current = onFiles

  useEffect(() => {
    if (!enabled) return
    let depth = 0 // dragenter / dragleave 在子元素之间移动时也会触发，计数判断是不是真的离开了窗口
    const hasFiles = (e: DragEvent) => e.dataTransfer?.types.includes('Files') ?? false

    const onEnter = (e: DragEvent) => {
      if (!hasFiles(e)) return
      depth++
      setDragging(onlyOther(e.dataTransfer!) ? 'other' : 'media')
    }
    const onOver = (e: DragEvent) => {
      if (hasFiles(e)) e.preventDefault() // 不阻止的话浏览器会直接打开文件
    }
    const onLeave = (e: DragEvent) => {
      if (!hasFiles(e)) return
      depth = Math.max(0, depth - 1)
      if (depth === 0) setDragging(false)
    }
    const onDrop = (e: DragEvent) => {
      if (!hasFiles(e)) return
      e.preventDefault()
      depth = 0
      setDragging(false)
      if (!e.dataTransfer) return
      void filesFromDrop(e.dataTransfer).then((files) => {
        if (files.length) callback.current(files)
      })
    }

    const events = { dragenter: onEnter, dragover: onOver, dragleave: onLeave, drop: onDrop }
    for (const [name, fn] of Object.entries(events)) window.addEventListener(name, fn as EventListener)
    return () => {
      for (const [name, fn] of Object.entries(events)) window.removeEventListener(name, fn as EventListener)
      setDragging(false)
    }
  }, [enabled])

  return dragging
}

// onlyOther：拖着的肯定都不是照片、视频。松开之前浏览器不给文件名，只给类型；
// 文件夹和浏览器不认识的格式类型是空的，这时看不出来，不算
function onlyOther(dt: DataTransfer) {
  const items = Array.from(dt.items)
  return items.length > 0 && items.every((x) => x.type !== '' && !/^(image|video)\//.test(x.type))
}

// filesFromDrop 取出拖进来的照片和视频：文件夹一层层往里找。跳过了别的文件、或者文件夹里一张照片都没有时提示一声。
// 要在 drop 事件当下调用（之后 dataTransfer 就空了），相册卡片这些地方自己接拖放时也用它
export async function filesFromDrop(dt: DataTransfer): Promise<File[]> {
  const entries = Array.from(dt.items)
    .map((item) => item.webkitGetAsEntry?.())
    .filter((x): x is FileSystemEntry => !!x)
  const hasFolder = entries.some((x) => x.isDirectory)
  const all = hasFolder ? await collect(entries) : Array.from(dt.files)
  const files = all.filter(isMedia)
  const skipped = all.filter((f) => !isMedia(f)).map((f) => f.name)
  if (hasFolder && !files.length) {
    showAlert(t('文件夹里没有照片或视频'), undefined, 'warn')
  } else if (skipped.length) {
    const title = skipped.length === 1 ? t('不支持这种格式') : t('{n} 个文件的格式不支持', { n: skipped.length })
    showAlert(title, skipped.slice(0, 3).join(', ') + (skipped.length > 3 ? '…' : ''), 'warn')
  }
  return files
}

// collect 把拖进来的文件和文件夹展开成文件列表：文件夹一层层往里找，隐藏文件（.DS_Store 这些）不要
async function collect(entries: FileSystemEntry[]): Promise<File[]> {
  const out: File[] = []
  const walk = async (entry: FileSystemEntry): Promise<void> => {
    if (entry.name.startsWith('.')) return
    if (entry.isFile) {
      const file = await new Promise<File | null>((res) => (entry as FileSystemFileEntry).file(res, () => res(null)))
      if (file) out.push(file)
      return
    }
    if (entry.isDirectory) {
      const reader = (entry as FileSystemDirectoryEntry).createReader()
      // readEntries 一次最多给 100 个左右，要一直读到空
      for (;;) {
        const batch = await new Promise<FileSystemEntry[]>((res) => reader.readEntries(res, () => res([])))
        if (batch.length === 0) break
        for (const child of batch) await walk(child)
      }
    }
  }
  for (const entry of entries) await walk(entry)
  return out
}
