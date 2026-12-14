// Studio checks the session before each navigation. Do not race two checks
// against the same URL: an earlier acknowledgement can undo a later click.
export function hostNavigation(send: (path: string) => Promise<void>, restore: () => void) {
  let active = '', pending = '', stopped = false
  async function request(path: string) {
    if (stopped) return
    if (active) { pending = path; return }
    active = path
    try {
      await send(path)
    } catch {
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
      if (path !== active) pending = '' // Browser Back or a host menu change wins.
      return !pending || pending === path
    },
    stop() { stopped = true; pending = '' },
  }
}
