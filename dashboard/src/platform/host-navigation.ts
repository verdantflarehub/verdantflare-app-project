import type { Router } from 'vue-router'
import type { AppSDK } from './types.ts'
import { canonicalRoute } from './route-links.ts'
import { parseDramaPath } from './drama-route.ts'

// Studio checks the session before each navigation. Do not race two checks
// against the same URL: an earlier acknowledgement can undo a later click.
export function hostNavigation(send: (path: string) => Promise<void>, restore: () => void) {
  let active = '', pending = '', stopped = false
  // A successful SDK request can resolve before its route notification.
  // Track unobserved destinations so an old echo cannot cancel the next click.
  const awaiting: string[] = []
  async function request(path: string) {
    if (stopped) return
    if (active) { pending = path; return }
    active = path
    awaiting.push(path)
    try {
      await send(path)
    } catch {
      if (awaiting.at(-1) === path) awaiting.pop()
      if (!stopped && (!pending || pending === path)) restore()
    } finally {
      const next = pending
      active = pending = ''
      if (!stopped && next && next !== path) await request(next)
    }
  }
  return {
    request,
    accept(path: string) {
      const index = awaiting.indexOf(path)
      if (index < 0) {
        // Browser Back or a host menu change wins.
        awaiting.length = 0
        pending = ''
        return true
      }
      awaiting.splice(0, index + 1)
      if (awaiting.length) return false
      return !pending || pending === path
    },
    stop() { stopped = true; pending = ''; awaiting.length = 0 },
  }
}

export function bindProjectNavigation(router: Router, host: AppSDK['navigation']) {
  let disposed = false, revision = host.get().revision
  const hostPaths = new Set<string>()
  function localPath(path: string) {
    // router.replace serializes the parsed query again. Compare its spelling
    // for both the pending request and the echoed route (shot/SH002 vs %2F).
    const route = router.resolve(canonicalRoute('project', path))
    return router.resolve({ path: route.path, query: route.query }).fullPath
  }
  function followHost(path: string) {
    if (path === router.currentRoute.value.fullPath) return
    hostPaths.add(path)
    void router.replace(path).finally(() => hostPaths.delete(path))
  }
  const navigation = hostNavigation(
    path => host.request({ target: 'app', path }),
    () => followHost(localPath(host.get().path)),
  )
  const stopRoute = host.subscribe(route => {
    if (disposed || route.revision <= revision) return
    revision = route.revision
    const path = localPath(route.path)
    if (navigation.accept(path)) followHost(path)
  })
  // Visible storyboards and shooting must survive a reload. As with
  // the cut and its download target, wait for the host's route notification.
  const stopGuard = router.beforeResolve((to, from) => {
    if (disposed || hostPaths.has(to.fullPath)) return
    const target = parseDramaPath(to.path)
    const current = parseDramaPath(from.path)
    const sameDrama = target?.projectId && current?.projectId === target.projectId
    const changingCut = sameDrama && target.view === 'editing' && to.path !== from.path
    const changingDelivery = sameDrama && target.tab === 'delivery' &&
      (to.path !== from.path || to.query.version !== from.query.version)
    const enteringBoards = sameDrama && target.view === 'boards' && current?.view !== 'boards'
    const enteringDesk = sameDrama && target.tab === 'desk' && current?.tab !== 'desk'
    const sameFilm = to.path === '/projects' && from.path === to.path &&
      (to.query.category === 'creative_video' || to.query.category === 'video') &&
      !!to.query.project && to.query.project === from.query.project
    const tab = to.query.tab
    const changingStage = from.query.tab !== tab
    const enteringFilmStage = sameFilm && (
      ((tab === 'storyboards' || tab === 'desk') && changingStage) ||
      (tab === 'edit' && (changingStage || to.query.edit !== from.query.edit)) ||
      (tab === 'delivery' && (changingStage || to.query.variant !== from.query.variant ||
        to.query.package !== from.query.package))
    )
    if (!changingCut && !changingDelivery && !enteringBoards && !enteringDesk && !enteringFilmStage) return
    void navigation.request(to.fullPath)
    return false
  })
  const stopAfter = router.afterEach((to, _from, failure) => {
    if (failure || disposed || hostPaths.has(to.fullPath)) return
    void navigation.request(to.fullPath)
  })
  return () => {
    disposed = true
    navigation.stop()
    stopRoute()
    stopGuard()
    stopAfter()
  }
}
