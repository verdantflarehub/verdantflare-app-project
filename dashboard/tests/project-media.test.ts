import test from 'node:test'
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { effectScope, nextTick, reactive, ref } from 'vue'
import { renderer } from './vue-render.ts'
import { accessStatus } from '../src/platform/client.ts'

const require = createRequire(import.meta.url)
const { parse, compileScript } = require('vue/compiler-sfc')
const ts = require('typescript')
const filename = fileURLToPath(new URL('../src/components/ProjectMedia.vue', import.meta.url))
const { descriptor } = parse(readFileSync(filename, 'utf8'), { filename })
const source = compileScript(descriptor, { id: 'project-media-interaction' }).content
const code = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText

// Exercise the real SFC handlers and watchers without a browser or media service.
function videoComponent(media: (fileId: string, kind: string) => Promise<string>, kind = 'video', thumbnail?: (fileId: string, edge: number) => Promise<string>) {
  const visible = ref(false)
  const cleanup: Array<() => void> = []
  const module = { exports: {} as any }
  const dependencies = {
    vue: { ...require('vue'), onBeforeUnmount: (fn: () => void) => cleanup.push(fn), onServerPrefetch() {} },
    '../platform/original-download': { useOriginalDownload: () => ({ cancelDownload() {} }) },
    '../platform/client': { accessStatus },
    '../platform/visible': { useVisible: () => visible },
    '../platform/host': { useHost: () => ({ appSDK: {} }) },
    '../platform/project-reader': { readerError: (error: Error) => error.message },
    '../platform/media-preview': { closePreview() {}, previewImage: async () => true },
    '../platform/set-viewer-entry': { findSetPackageForFile: () => null },
  }
  new Function('require', 'module', 'exports', code)((name: string) => {
    assert(name in dependencies, `unexpected component dependency: ${name}`)
    return dependencies[name as keyof typeof dependencies]
  }, module, module.exports)
  const props = reactive({ reader: { media, thumbnail }, fileId: 'first-video', kind, label: '机位预演', thumbnail: true })
  const scope = effectScope()
  const state = scope.run(() => module.exports.default.setup(props, { expose() {} }))
  const dialog = { opens: 0, closes: 0, pauses: 0, showModal() { this.opens++ }, close() { this.closes++ }, querySelector() { return { pause: () => dialog.pauses++ } } }
  state.videoViewer.value = dialog
  const previousHTMLElement = globalThis.HTMLElement
  globalThis.HTMLElement = class {} as typeof HTMLElement
  return { props, state, dialog, visible, dispose() { cleanup.forEach(fn => fn()); scope.stop(); globalThis.HTMLElement = previousHTMLElement } }
}

test('video tiles render an on-demand entry without reading media or creating a player', async () => {
  let reads = 0
  const reader = { media: async () => { reads++; return 'blob:video' }, thumbnail: async () => { throw new Error('video must not request image thumbnails') } }
  const html = await renderer().render('components/ProjectMedia.vue', { reader, fileId: 'video', kind: 'video', label: '机位预演', thumbnail: true })
  assert.equal(reads, 0)
  assert.match(html, /播放机位预演/)
  assert.doesNotMatch(html, /<video\b|autoplay|blob:video/)
})

test('opening a video loads once, closing stops playback, and reopening uses the cached source', async () => {
  const reads: string[] = []
  const view = videoComponent(async (file, kind) => { reads.push(`${file}:${kind}`); return 'blob:video' })
  try {
    assert.deepEqual(reads, [])
    assert.equal(view.state.videoOpen.value, false)
    await view.state.openVideo()
    assert.deepEqual(reads, ['first-video:video'])
    assert.equal(view.dialog.opens, 1)
    assert.equal(view.state.videoOpen.value, true)
    view.state.closeVideo()
    assert.equal(view.dialog.pauses, 1)
    assert.equal(view.dialog.closes, 1)
    assert.equal(view.state.videoOpen.value, false)
    await view.state.openVideo()
    assert.deepEqual(reads, ['first-video:video'])
    assert.equal(view.dialog.opens, 2)
    assert.equal(view.state.videoOpen.value, true)
  } finally { view.dispose() }
})

test('switching a video while its read is pending prevents a late dialog and resets playback', async () => {
  let finish!: (url: string) => void
  const view = videoComponent(() => new Promise(resolve => { finish = resolve }))
  try {
    const pending = view.state.openVideo()
    assert.equal(view.state.busy.value, true)
    view.props.fileId = 'second-video'
    await nextTick()
    finish('blob:old-video')
    await pending
    assert.equal(view.dialog.opens, 0)
    assert.equal(view.state.source.value, '')
    assert.equal(view.state.videoOpen.value, false)
  } finally { view.dispose() }
})

test('failed video reads leave the tile closed and allow a user retry', async () => {
  let reads = 0
  const view = videoComponent(async () => { if (++reads === 1) throw new Error('读取失败'); return 'blob:video' })
  try {
    await view.state.openVideo()
    assert.equal(view.state.error.value, '读取失败')
    assert.equal(view.dialog.opens, 0)
    assert.equal(view.state.videoOpen.value, false)
    await view.state.openVideo()
    assert.equal(reads, 2)
    assert.equal(view.dialog.opens, 1)
    assert.equal(view.state.videoOpen.value, true)
  } finally { view.dispose() }
})

test('image preview waits for visibility and failures never trigger an automatic original download', async () => {
  let previews = 0, originals = 0
  const view = videoComponent(async () => { originals++; return 'blob:original' }, 'image', async () => { previews++; throw Object.assign(new Error('busy'), { status: 503 }) })
  try {
    await nextTick(); assert.equal(previews, 0)
    view.visible.value = true; await nextTick(); await new Promise(resolve => setImmediate(resolve))
    assert.equal(previews, 1); assert.equal(originals, 0); assert.equal(view.state.source.value, '')
    assert.equal(view.state.error.value, 'busy')
    view.visible.value = false; await nextTick(); assert.equal(previews, 1)
  } finally { view.dispose() }
})

test('visible image uses a thumbnail and only an explicit lightbox action reads the original', async () => {
  let previews = 0, originals = 0
  const view = videoComponent(async () => { originals++; return 'blob:original' }, 'image', async () => { previews++; return 'blob:preview' })
  try {
    assert.equal(previews, 0)
    view.visible.value = true; await nextTick(); await new Promise(resolve => setImmediate(resolve))
    assert.equal(previews, 1); assert.equal(originals, 0); assert.equal(view.state.source.value, 'blob:preview')
    await view.state.openLightbox(); assert.equal(originals, 1)
  } finally { view.dispose() }
})

test('closing a preview restores focus once without scrolling; later visibility cleanup never refocuses old tiles', async () => {
  const view = videoComponent(async () => 'blob:original', 'image', async () => 'blob:preview')
  const focusCalls: unknown[] = []
  const trigger = Object.assign(new HTMLElement(), { isConnected: true, focus: (options: unknown) => focusCalls.push(options) })
  try {
    view.visible.value = true; await nextTick()
    await view.state.openLightbox({ currentTarget: trigger })
    view.state.closeLightbox()
    assert.deepEqual(focusCalls, [{ preventScroll: true }])
    view.visible.value = false; await nextTick()
    view.visible.value = true; await nextTick()
    view.visible.value = false; await nextTick()
    view.props.fileId = 'another-image'; await nextTick()
    assert.equal(focusCalls.length, 1)
  } finally { view.dispose() }
  assert.equal(focusCalls.length, 1)
})

test('hiding an active preview cancels it without pulling focus back into an offscreen tile', async () => {
  const view = videoComponent(async () => 'blob:original', 'image', async () => 'blob:preview')
  let focuses = 0
  const trigger = Object.assign(new HTMLElement(), { isConnected: true, focus: () => focuses++ })
  try {
    view.visible.value = true; await nextTick()
    await view.state.openLightbox({ currentTarget: trigger })
    view.visible.value = false; await nextTick()
    view.state.closeLightbox()
    assert.equal(focuses, 0)
  } finally { view.dispose() }
})


test('a cancelled queued image resumes after reentry without an original fallback', async () => {
  let reject!: (cause: Error) => void, attempts = 0
  const view = videoComponent(async () => { throw new Error('must not fetch original') }, 'image', async () => {
    if (++attempts === 1) return new Promise<string>((_resolve, fail) => { reject = fail })
    return 'blob:resumed'
  })
  try {
    view.visible.value = true; await nextTick()
    view.visible.value = false; await nextTick()
    view.visible.value = true; await nextTick()
    reject(new DOMException('left viewport', 'AbortError'))
    await new Promise(resolve => setImmediate(resolve))
    assert.equal(attempts, 2); assert.equal(view.state.source.value, 'blob:resumed')
  } finally { view.dispose() }
})

test('unsupported and oversized previews remain manual entries without retry storms', async () => {
  for (const status of [415,422]) {
    let attempts = 0
    const view = videoComponent(async () => { throw new Error('original not requested') }, 'image', async () => { attempts++; throw Object.assign(new Error('unsupported'), { status }) })
    try {
      view.visible.value=true; await new Promise(resolve => setImmediate(resolve))
      view.visible.value=false; await nextTick(); view.visible.value=true
      await new Promise(resolve => setImmediate(resolve))
      assert.equal(attempts,1)
    } finally {view.dispose()}
  }
})

test('thumbnail edge resolves explicit overrides and auto-upgrades wide HiDPI containers to 640', async () => {
  const previousDPR = Object.getOwnPropertyDescriptor(globalThis, 'devicePixelRatio')
  Object.defineProperty(globalThis, 'devicePixelRatio', { configurable: true, value: 2 })
  const requestedEdges: number[] = []
  const view = videoComponent(async () => 'blob:original', 'image', async (_fileId, edge) => {
    requestedEdges.push(edge)
    return `blob:thumb-${edge}`
  })
  try {
    // Unspecified edge in a zero-size DOM defaults to 320.
    view.visible.value = true
    await nextTick()
    await new Promise(resolve => setImmediate(resolve))
    assert.deepEqual(requestedEdges, [320])

    // Wide container (> 320 physical pixels at DPR=2) auto-selects 640 when edge is unspecified.
    view.state.root.value = { clientWidth: 220, clientHeight: 140 }
    view.props.fileId = 'wide-card-cover'
    await nextTick()
    await new Promise(resolve => setImmediate(resolve))
    assert.deepEqual(requestedEdges, [320, 640])

    // Explicit edge=320 overrides container size; explicit edge=640 overrides compact container.
    ;(view.props as any).edge = 320
    view.props.fileId = 'compact-strip-cover'
    await nextTick()
    await new Promise(resolve => setImmediate(resolve))
    assert.deepEqual(requestedEdges, [320, 640, 320])

    view.state.root.value = { clientWidth: 80, clientHeight: 80 }
    ;(view.props as any).edge = 640
    view.props.fileId = 'explicit-wide-cover'
    await nextTick()
    await new Promise(resolve => setImmediate(resolve))
    assert.deepEqual(requestedEdges, [320, 640, 320, 640])
  } finally {
    view.dispose()
    if (previousDPR) Object.defineProperty(globalThis, 'devicePixelRatio', previousDPR)
    else Reflect.deleteProperty(globalThis, 'devicePixelRatio')
  }
})

test('file export uses a fresh grant per click and ignores late responses after hiding', async t => {
  const clicks: string[] = []
  const doc = Object.assign(new EventTarget(), {
    visibilityState: 'visible',
    body: { appendChild() {} },
    createElement: () => ({ download: '', click() { clicks.push(this.download) }, remove() {} })
  })
  for (const [key, value] of Object.entries({
    document: doc, location: { origin: 'https://studio.test' },
    IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} }
  })) {
    const old = Object.getOwnPropertyDescriptor(globalThis, key)
    Object.defineProperty(globalThis, key, { value, configurable: true })
    t.after(() => { if (old) Object.defineProperty(globalThis, key, old); else Reflect.deleteProperty(globalThis, key) })
  }
  let finish!: () => void
  const wait = new Promise<void>(resolve => { finish = resolve })
  const signals: AbortSignal[] = []
  const reader = {
    file: () => ({ path: 'files/剪辑.prproj' }),
    downloadOriginal: async (id: string, signal: AbortSignal) => {
      assert.equal(id, 'edit')
      signals.push(signal)
      if (signals.length === 1) await wait
      if (signals.length === 3) throw Object.assign(Error(), { status: 403 })
      return { content_path: '/studio/media/' + 'a'.repeat(64) + '/' + 'b'.repeat(64) + '/original-v1' }
    }
  }
  const page = await renderer().mount('components/ProjectMedia.vue', { reader, fileId: 'edit', kind: 'file', label: '剪辑.prproj' })
  try {
    assert.match(page.html(), /剪辑\.prproj/)
    assert.doesNotMatch(page.html(), /准备下载|href=/)
    await page.click('download-file')
    await page.click('download-file')
    assert.equal(signals.length, 1)
    doc.visibilityState = 'hidden'
    doc.dispatchEvent(new Event('visibilitychange'))
    doc.visibilityState = 'visible'
    assert.ok(signals[0].aborted)
    finish()
    await page.settle()
    assert.deepEqual(clicks, [])
    await page.click('download-file')
    assert.deepEqual(clicks, ['剪辑.prproj'])
    await page.click('download-file')
    assert.match(page.html(), /权限/)
    assert.deepEqual(clicks, ['剪辑.prproj'])
    assert.equal(signals.length, 3)
  } finally { finish(); page.unmount() }
})
