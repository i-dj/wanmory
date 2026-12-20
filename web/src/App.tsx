import { type RefObject, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import AlbumDialog from '@/components/albums/AlbumDialog'
import Sidebar, { ACCOUNT_PATH, SETTINGS_PATH } from '@/components/layout/Sidebar'
import { BackContext, MenuContext } from '@/components/layout/PageHeader'
import { EMBEDDED } from '@/lib/base'
import { useAlbums } from '@/hooks/useAlbums'
import { usePeople } from '@/hooks/usePeople'
import { useFileDrop } from '@/hooks/useFileDrop'
import DropOverlay from '@/components/photos/DropOverlay'
import { usePath } from '@/hooks/usePath'
import { markPageEnter } from '@/lib/pageEnter'
import {
  type Album,
  type AssetStats,
  createAlbum,
  deleteAlbum,
  type Sharing,
  type SmartOptions,
  updateAlbum,
} from '@/lib/api'
import {
  albumPath,
  ALBUMS_PATH,
  BURSTS_PATH,
  DELETED,
  findRoute,
  HIDDEN,
  LIBRARY,
  PEOPLE_PATH,
  PLACES_PATH,
} from '@/lib/views'
import { useCurrentUser } from '@/lib/session'
import AlbumsPage from '@/pages/AlbumsPage'
import PeoplePage from '@/pages/PeoplePage'
import PersonPage from '@/pages/PersonPage'
import PhotosPage from '@/pages/PhotosPage'
import PlacesPage from '@/pages/PlacesPage'
import BurstsPage from '@/pages/BurstsPage'
import SettingsPage from '@/pages/SettingsPage'
import AccountPage from '@/pages/AccountPage'
import { showError } from '@/lib/dialog'
import { report } from '@/lib/report'
import { SearchScope } from '@/components/photos/GlobalSearch'
import { t } from '@/i18n'

// 相册对话框：新建（可以带上选中的照片）或编辑（重命名、改智能相册的条件）
type AlbumDialogState = { mode: 'create'; assetIds: string[] } | { mode: 'edit'; album: Album }

export default function App() {
  const [stats, setStats] = useState<AssetStats | null>(null)
  const mainRef = useRef<HTMLElement>(null)
  // 上传：队列在照片页里（切到别的页也不中断），照片页把「加进队列」放在这里，左边菜单的上传按钮调用它
  const uploadRef = useRef<((files: FileList | File[]) => void) | null>(null)
  const { albums, refresh: refreshAlbums } = useAlbums()
  const { people, refresh: refreshPeople } = usePeople()
  const [path, navigate] = usePath()
  const [dialog, setDialog] = useState<AlbumDialogState | null>(null)
  const [justCreated, setJustCreated] = useState<string | null>(null) // 刚建好的相册，打开后自动弹出「添加照片」
  const [albumVersion, setAlbumVersion] = useState(0) // 改了智能相册的条件后加一，照片页据此重新加载
  // 设置页、相册列表、人物列表和人物的「成长」「足迹」「合影」不是照片页；其他地址都是照片页的某个分类
  const found = findRoute(path, albums ?? [], people ?? [])
  const route = found ?? { view: LIBRARY }
  const personTab = route.person && route.tab && route.tab !== 'photos' ? route.tab : null
  const page =
    path === SETTINGS_PATH
      ? 'settings'
      : path === ACCOUNT_PATH
        ? 'account'
        : path === PEOPLE_PATH
          ? 'people'
          : path === ALBUMS_PATH
            ? 'albums'
            : path === PLACES_PATH
              ? 'places'
              : path === BURSTS_PATH
                ? 'bursts'
                : personTab
                  ? 'person'
                  : 'photos'
  // 访客打开了用不了的页面（设置、连拍整理、已隐藏、最近删除，例如别人发来的链接）：回到图库
  const { guest } = useCurrentUser()
  const guestBlocked =
    guest &&
    (page === 'settings' || page === 'account' || page === 'bursts' || path === HIDDEN.path || path === DELETED.path)
  useEffect(() => {
    if (guestBlocked) navigate(LIBRARY.path)
  }, [guestBlocked, navigate])
  const onSettings = page !== 'photos'
  // 在相册列表、人物、足迹这些页拖文件进来：传到图库，并跳回图库看进度（照片页自己接拖放；相册封面上松开的进那个相册）
  const pageDrop = useFileDrop(onSettings && page !== 'settings' && page !== 'account' && !guest, (files) => {
    uploadRef.current?.(files)
    navigate(LIBRARY.path)
  })
  usePageEnter(mainRef, path)

  // 统计每次刷新时（上传、改了照片之后）顺便刷新相册的数量和封面
  const onStats = useCallback(
    (s: AssetStats) => {
      setStats(s)
      void refreshAlbums()
    },
    [refreshAlbums],
  )

  const closeDialog = useCallback(() => setDialog(null), [])
  const clearJustCreated = useCallback(() => setJustCreated(null), [])
  const submitAlbum = async (name: string, smart?: SmartOptions, sharing?: Sharing & { hide_mine?: boolean }) => {
    if (dialog?.mode === 'create') {
      const album = await createAlbum(name, dialog.assetIds, smart, sharing)
      await refreshAlbums() // 列表里有了它，地址才认得出来
      if (!smart) setJustCreated(album.id) // 普通相册建好后接着弹出「添加照片」
      navigate(albumPath(album.id))
    } else if (dialog?.mode === 'edit') {
      await updateAlbum(dialog.album.id, name, smart)
      await refreshAlbums()
      setAlbumVersion((v) => v + 1) // 条件变了，相册里的照片要重新加载
    }
    setDialog(null)
  }

  const removeAlbum = useCallback(
    async (album: Album) => {
      try {
        await deleteAlbum(album.id)
        navigate(ALBUMS_PATH)
        await refreshAlbums()
      } catch (e) {
        showError(t('删除相册没有成功'), e)
      }
    },
    [navigate, refreshAlbums],
  )

  // 各页顶上的全局搜索框要用的人物列表和跳转（见 GlobalSearch）
  const searchScope = useMemo(() => ({ people: people ?? [], navigate }), [people, navigate])
  // 内嵌进 YesNAS：相册、人物、地点这些二级页面收起左边菜单，顶栏左边给「返回」
  const backTo = EMBEDDED && (!onSettings || page === 'person') ? route.back : undefined // 人物的成长、足迹、合影也算
  const back = useMemo(() => (backTo ? { to: backTo, go: navigate } : null), [backTo, navigate])

  const [menuOpen, setMenuOpen] = useState(false) // 窄屏上的菜单
  const openMenu = useCallback(() => setMenuOpen(true), [])

  // 直接打开相册地址时，等相册列表加载出来再显示，免得先闪一下图库
  const waiting = (albums === null && path.startsWith('/album/')) || (people === null && path.startsWith('/person/'))

  // 地址对不上任何页面（显示的是图库）：上报 404。等 3 秒，刚删掉、刚换页时的一瞬间不算
  const missing = !found && page === 'photos' && !waiting
  useEffect(() => {
    if (!missing) return
    const timer = window.setTimeout(() => report({ kind: '404', message: 'Page not found', status: 404 }), 3000)
    return () => clearTimeout(timer)
  }, [missing, path])

  // 从别的页面回到图库时：浏览器把隐藏期间的图片解码数据丢了，直接显示会一张张慢慢出来。
  // 先让屏幕里这一屏的图片解码好（最多等 0.45 秒），再把整个图库淡入，看着就是整体柔和地出现
  const libraryRef = useRef<HTMLDivElement>(null)
  const libraryShown = !(onSettings || waiting)
  const wasShown = useRef(libraryShown)
  useLayoutEffect(() => {
    const el = libraryRef.current
    const was = wasShown.current
    wasShown.current = libraryShown
    if (!el || !libraryShown || was) return
    el.style.transition = 'none'
    el.style.opacity = '0'
    let alive = true
    const imgs = [...el.querySelectorAll('img')]
      .filter((i) => {
        const r = i.getBoundingClientRect()
        return r.bottom > 0 && r.top < window.innerHeight + 200
      })
      .slice(0, 80)
    void Promise.race([
      Promise.all(imgs.map((i) => i.decode().catch(() => undefined))),
      new Promise((done) => setTimeout(done, 450)),
    ]).then(() => {
      if (!alive) return
      requestAnimationFrame(() => {
        el.style.transition = 'opacity 260ms ease-out'
        el.style.opacity = '1'
        setTimeout(() => {
          el.style.transition = ''
          el.style.opacity = ''
        }, 300)
      })
    })
    return () => {
      alive = false
      el.style.transition = ''
      el.style.opacity = ''
    }
  }, [libraryShown])

  return (
    <SearchScope.Provider value={searchScope}>
      <BackContext.Provider value={back}>
      <MenuContext.Provider value={openMenu}>
      <div className="min-h-screen overflow-x-clip md:flex">
        <Sidebar
          hidden={!!back}
          open={menuOpen}
          setOpen={setMenuOpen}
          contentRef={mainRef}
          path={
            route.person
              ? PEOPLE_PATH // 在某个人的照片、成长、足迹、合影里时，侧边栏的「人物」亮着
              : onSettings
                ? path
                : (route.sidebar ?? route.view.path)
          }
          stats={stats}
          navigate={navigate}
          onUpload={(files) => {
            uploadRef.current?.(files)
            if (page !== 'photos') navigate(LIBRARY.path) // 在人物、相册列表这些页上传：回到图库，看得到上传进度
          }}
        />
        {/* 相册列表上不盖整页提示：要看得到拖到了哪个相册的封面上 */}
        {pageDrop && page !== 'albums' && <DropOverlay unsupported={pageDrop === 'other'} />}
        <main ref={mainRef} className="min-w-0 flex-1 px-4 pb-16 md:px-8">
          {/* 照片页一直挂着，只是在设置页、人物页时隐藏：上传队列在里面，切过去也不会中断上传 */}
          {/* 隐藏时不用 display:none（浏览器会把里面图片解码好的数据丢掉，回来时一张张重新出来），
              而是挪到屏幕外、不能点不能聚焦，图片留着，回到图库就和刚离开时一样快 */}
          <div
            ref={libraryRef}
            inert={onSettings || waiting}
            aria-hidden={onSettings || waiting || undefined}
            className={onSettings || waiting ? 'pointer-events-none fixed top-0 -left-[300vw] h-dvh w-screen overflow-hidden [contain:layout_paint]' : undefined}
          >
            <PhotosPage
              route={route}
              albums={albums ?? []}
              active={!onSettings}
              navigate={navigate}
              onStats={onStats}
              onAlbumsChanged={refreshAlbums}
              people={people ?? []}
              onPeopleChanged={refreshPeople}
              onCreateAlbum={(assetIds) => setDialog({ mode: 'create', assetIds })}
              onEditAlbum={(album) => setDialog({ mode: 'edit', album })}
              albumVersion={albumVersion}
              autoAddTo={justCreated}
              onAutoAdded={clearJustCreated}
              uploadRef={uploadRef}
            />
          </div>
          {page === 'settings' && <SettingsPage />}
          {page === 'account' && <AccountPage />}
          {page === 'places' && <PlacesPage navigate={navigate} />}
          {page === 'bursts' && <BurstsPage />}
          {page === 'albums' && (
            <AlbumsPage
              albums={albums}
              navigate={navigate}
              onNew={() => setDialog({ mode: 'create', assetIds: [] })}
              onEdit={(album) => setDialog({ mode: 'edit', album })}
              onDelete={removeAlbum}
              onChanged={refreshAlbums}
            />
          )}
          {page === 'people' && <PeoplePage people={people} navigate={navigate} onChanged={refreshPeople} />}
          {route.person && personTab && (
            <PersonPage
              key={route.person.id}
              person={route.person}
              people={people}
              tab={personTab}
              navigate={navigate}
              onChanged={refreshPeople}
            />
          )}
        </main>
        {dialog && (
          <AlbumDialog
            album={dialog.mode === 'edit' ? dialog.album : undefined}
            count={dialog.mode === 'create' ? dialog.assetIds.length : undefined}
            allowSmart={dialog.mode === 'create' && dialog.assetIds.length === 0}
            albums={albums ?? []}
            onSubmit={submitAlbum}
            onClose={closeDialog}
          />
        )}
      </div>
      </MenuContext.Provider>
      </BackContext.Provider>
    </SearchScope.Provider>
  )
}

const ENTER_MS = 600 // 渐显 320ms，留够时间再去掉标记

// usePageEnter：每次切换页面，标题栏下面的内容渐显出来（index.css 的 page-in）。
// data-enter 在 a、b 之间轮换：动画名变了，留在页面上的元素（例如图库的网格）也会重新播放
function usePageEnter(main: RefObject<HTMLElement | null>, path: string) {
  const first = useRef(true)
  useLayoutEffect(() => {
    const el = main.current
    if (!el) return
    markPageEnter()
    if (first.current) {
      first.current = false // 刚打开网页时不用，照片本来就会一张张淡入
      return
    }
    el.dataset.enter = el.dataset.enter === 'a' ? 'b' : 'a'
    const timer = window.setTimeout(() => delete el.dataset.enter, ENTER_MS)
    return () => clearTimeout(timer)
  }, [main, path])
}
