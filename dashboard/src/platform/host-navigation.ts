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
