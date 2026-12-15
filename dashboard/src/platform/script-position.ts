/** Prefer the scene at the reading line, then the nearest visible scene. */
export function sceneDistance(top: number, bottom: number, height: number) {
  if (bottom <= 0 || top >= height || bottom <= top) return Infinity
  const line = Math.min(160, height / 4)
  return Math.max(0, top - line, line - bottom)
}

/** Track only visible sections. The host owns the outer scroll and keyboard focus. */
export function followScriptScene(root: HTMLElement) {
  const nav = root.querySelector<HTMLElement>('.chapter-index')
  const host = root.ownerDocument?.defaultView
  if (!nav || !host || typeof IntersectionObserver === 'undefined') return () => {}
  const buttons = new Map<string, HTMLElement>()
  const key = (episode?: string, scene?: string) => JSON.stringify([episode, scene])
  for (const item of nav.querySelectorAll<HTMLElement>('[data-index-episode]')) {
    for (const button of item.querySelectorAll<HTMLElement>('[data-index-scene]')) {
      buttons.set(key(item.dataset.indexEpisode, button.dataset.indexScene), button)
    }
  }
  const visible = new Set<HTMLElement>()
  let current: HTMLElement | undefined
  let expanded = nav.querySelector<HTMLDetailsElement>('details[open]')
  let frame = 0
  let stopped = false
  function update() {
    frame = 0
    if (!host || !nav || stopped || !root.isConnected) return
    let best = Infinity, next: HTMLElement | undefined
    for (const section of visible) {
      const box = section.getBoundingClientRect()
      const distance = sceneDistance(box.top, box.bottom, host.innerHeight)
      if (distance < best && section.closest('details')?.open) {
        next = buttons.get(key(section.dataset.episode, section.dataset.scene))
        best = distance
      }
    }
    if (next === current) return
    current?.removeAttribute('aria-current')
    current = next
    if (!next) return
    next.setAttribute('aria-current', 'location')
    const chapter = next.closest('details')
    if (chapter !== expanded) {
      // Collapse only the chapter opened by tracking, never a manual selection.
      if (expanded && !expanded.matches(':focus-within')) expanded.open = false
      expanded = chapter && !chapter.open ? chapter : null
    }
    if (chapter) chapter.open = true
    // Only scroll the index. scrollIntoView would move the manuscript as well.
    const bounds = nav.getBoundingClientRect(), row = next.getBoundingClientRect()
    if (row.top < bounds.top || row.bottom > bounds.bottom) {
      nav.scrollTop += row.top - bounds.top - nav.clientHeight / 3
    }
  }
  const schedule = () => {
    if (!stopped && !frame) frame = host.requestAnimationFrame(update)
  }
  const observer = new IntersectionObserver(entries => {
    for (const entry of entries) {
      if (entry.isIntersecting) visible.add(entry.target as HTMLElement)
      else visible.delete(entry.target as HTMLElement)
    }
    schedule()
  })
  const manualToggle = (event: Event) => {
    if (event.target instanceof Element && event.target.closest('summary')?.parentElement === expanded) expanded = null
  }
  nav.addEventListener('click', manualToggle)
  root.querySelectorAll('[data-episode][data-scene]').forEach(element => observer.observe(element))
  host.addEventListener('scroll', schedule, true)
  host.addEventListener('resize', schedule)
  return () => {
    stopped = true
    observer.disconnect()
    nav.removeEventListener('click', manualToggle)
    host.removeEventListener('scroll', schedule, true)
    host.removeEventListener('resize', schedule)
    if (frame) host.cancelAnimationFrame(frame)
    current?.removeAttribute('aria-current')
  }
}
