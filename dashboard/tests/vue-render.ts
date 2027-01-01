import { createRequire } from 'node:module'
import { readFileSync, existsSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createHash } from 'node:crypto'

// Compile the real SFCs in memory for service-free rendering tests, using existing dependencies.
const frontend = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const require = createRequire(resolve(frontend, 'package.json'))
const { parse, compileScript, compileStyle } = require('vue/compiler-sfc')
const ts = require('typescript')
const { createSSRApp, createRenderer, h, markRaw } = require('vue')
const { renderToString } = require('vue/server-renderer')
const { createMemoryHistory, createRouter } = require('vue-router')
const context = { userId: 'test-user', organizationId: 'test-org', stationId: 'test-station', appId: 'project', installationId: 'test-installation', contextRevision: 1 }
const host = { appSDK: { context: { get: () => context, subscribe: () => () => {} }, lifecycle: { subscribe: () => () => {} } }, dashboardHost: { setDirty() {}, getScroll: () => 0, restoreScroll() {} } }

type HostRead = (name: string, args: Record<string, unknown>) => Promise<unknown>
interface Node { tag: string; text?: string; children: Node[]; parent?: Node; props: Record<string, unknown> }

/** Minimal in-memory DOM for client-mode mounts: lets async loads settle and re-render without a browser. */
function memoryOps() {
  // Native DOM nodes keep their identity when assigned to template refs.
  const node = (tag: string, text?: string): Node => markRaw({ tag, text, children: [], props: {} })
  const remove = (child: Node) => { const parent = child.parent; if (parent) { parent.children.splice(parent.children.indexOf(child), 1); child.parent = undefined } }
  return {
    // Element refs may call common DOM methods during mount/unmount (e.g. dialog.close()); keep them inert.
    createElement: (tag: string) => Object.assign(node(tag), { options: [], selectedIndex: -1, value: '', close() {}, showModal() {}, querySelector(this:Node, tag:string) { return this.children.find(el=>el.tag===tag) ?? null }, pause() {}, load() {}, removeAttribute(this: Node, name: string) { delete this.props[name] }, focus() {}, blur() {}, addEventListener() {}, removeEventListener() {} }),
    createText: (text: string) => node('#text', text),
    createComment: (text: string) => node('#comment', text),
    setText: (n: Node, text: string) => { n.text = text },
    setElementText: (el: Node, text: string) => { el.children.forEach(c => { c.parent = undefined }); el.children = []; if (text) { const t = node('#text', text); t.parent = el; el.children.push(t) } },
    insert: (child: Node, parent: Node, anchor?: Node | null) => { if (child.parent) remove(child); const at = anchor ? parent.children.indexOf(anchor) : -1; if (at >= 0) parent.children.splice(at, 0, child); else parent.children.push(child); child.parent = parent },
    remove,
    parentNode: (n: Node) => n.parent || null,
    nextSibling: (n: Node) => n.parent ? n.parent.children[n.parent.children.indexOf(n) + 1] || null : null,
    patchProp: (el: Node, key: string, _prev: unknown, next: unknown) => { el.props[key] = next },
    setScopeId() {},
    root: () => node('#root'),
  }
}
const escape = (value: string) => value.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;')
function serialize(n: Node): string {
  if (n.tag === '#text') return escape(n.text || '')
  if (n.tag === '#comment') return ''
  const inner = n.children.map(serialize).join('')
  if (n.tag === '#root') return inner
  const attrs = Object.entries(n.props).filter(([key, value]) => !key.startsWith('on') && value != null && value !== false && typeof value !== 'function' && typeof value !== 'object').map(([key, value]) => ` ${key}="${escape(String(value))}"`).join('')
  return `<${n.tag}${attrs}>${inner}</${n.tag}>`
}

export function renderer(options: { capability?: (name:string,target:unknown,options:{signal:AbortSignal})=>Promise<unknown>; request?: (args: unknown) => Promise<unknown>; read?: HostRead; scroll?: { get: () => number; restore: (top: number) => void } } = {}) {
  const cache = new Map<string, any>(), styles = new Map<string, string>()
  const pageHost = options.scroll ? { ...host, dashboardHost: { ...host.dashboardHost, getScroll: options.scroll.get, restoreScroll: options.scroll.restore } } : host
  const listeners = new Set<(event:string)=>void>()
  const lifecycle = {subscribe(fn:(event:string)=>void){listeners.add(fn);return ()=>listeners.delete(fn)}}
  const scopedHost = { ...pageHost, appSDK: { ...pageHost.appSDK, lifecycle, capabilities:{ call:options.capability }, app: { request: options.request } } }
  const hostModule = { useHost: () => scopedHost, read: options.read || (() => Promise.reject(new Error('测试未提供读取。'))) }
  function load(filename: string, ssr = true): any {
    const cacheKey = (ssr ? 'ssr:' : 'dom:') + filename
    if (cache.has(cacheKey)) return cache.get(cacheKey)
    if (filename.endsWith('/platform/host.ts') || filename.endsWith('\\platform\\host.ts')) return hostModule
    let source = readFileSync(filename, 'utf8'), scope = ''
    if (filename.endsWith('.vue')) {
      const { descriptor, errors } = parse(source, { filename })
      if (errors.length) throw errors[0]
      scope = 'data-v-' + createHash('sha256').update(filename).digest('hex').slice(0, 8)
      source = compileScript(descriptor, { id: scope, inlineTemplate: true, templateOptions: { ssr, compilerOptions: ssr ? undefined : { hoistStatic: false } } }).content
      styles.set(filename, descriptor.styles.map((style: any) => {
        const result = compileStyle({ source: style.content, filename, id: scope, scoped: style.scoped })
        if (result.errors.length) throw result.errors[0]
        return result.code
      }).join('\n'))
    }
    const code = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true } }).outputText
    const module = { exports: {} as any }
    cache.set(cacheKey, module.exports)
    const localRequire = (name: string) => {
      if (!name.startsWith('.')) return require(name)
      const target = resolve(dirname(filename), name)
      const path = [target, target + '.ts', target + '.vue'].find(file => existsSync(file))
      if (!path) throw Error('Missing test dependency: ' + name)
      return load(path, ssr)
    }
    new Function('require', 'module', 'exports', code)(localRequire, module, module.exports)
    if (scope) module.exports.default.__scopeId = scope
    cache.set(cacheKey, module.exports)
    return module.exports
  }
  return {
    lifecycle(event:string) { for(const fn of listeners) fn(event) },
    async render(component: string, props: Record<string, unknown>, path = '/projects') {
      const view = load(resolve(frontend, 'src', component)).default
      const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: { render: () => null } }] })
      await router.push(path); await router.isReady()
      return await renderToString(createSSRApp({ render: () => h(view, props) }).use(router))
    },
    /** Client-mode mount with lifecycle hooks; `html()` reflects the latest state after async loads settle. */
    /** `routerView: true` renders the page as the matched route component, so route guards (onBeforeRouteUpdate) run as in the app. */
    async mount(component: string, props: Record<string, unknown>, path = '/projects', mountOptions: { routerView?: boolean } = {}) {
      const g = globalThis as Record<string, unknown>
      if (!g.IntersectionObserver) g.IntersectionObserver = class { observe() {} unobserve() {} disconnect() {} }
      const view = load(resolve(frontend, 'src', component), false).default
      const { RouterView } = require('vue-router')
      const routed = !!mountOptions.routerView
      const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: routed ? view : { render: () => null }, props: routed ? () => props : undefined }] })
      await router.push(path); await router.isReady()
      const ops = memoryOps(), root = ops.root()
      const app = createRenderer(ops).createApp({ render: () => routed ? h(RouterView) : h(view, props) }).use(router)
      app.mount(root)
      const settle = async (rounds = 20) => { for (let i = 0; i < rounds; i++) await new Promise(done => setTimeout(done, 0)) }
      await settle()
      const find = (testid: string, n: Node = root): Node | undefined => n.props['data-testid'] === testid ? n : n.children.map(c => find(testid, c)).find(Boolean)
      async function click(testid: string) {
        const target = find(testid)
        if (!target || typeof target.props.onClick !== 'function') throw Error('Missing clickable test id: ' + testid)
        ;(target.props.onClick as (event: unknown) => void)({ preventDefault() {}, stopPropagation() {} })
        await settle()
      }
      async function toggle(testid: string, open: boolean) {
        const target = find(testid)
        if (target?.tag !== 'details' || typeof target.props.onToggle !== 'function') throw Error('Missing disclosure: ' + testid)
        target.props.onToggle({ currentTarget: Object.assign(target, { open }) })
        await settle()
      }
      async function imageLoaded(label: string) {
        function findImage(n:Node):Node|undefined {
          return n.tag==='img' && n.props.alt===label ? n : n.children.map(findImage).find(Boolean)
        }
        const el=findImage(root)
        if(!el || typeof el.props.onLoad!=='function')throw Error('Missing image: '+label)
        el.props.onLoad({target:{naturalWidth:640,naturalHeight:360}})
        await settle(2)
      }
      async function mediaMetadata(testid: string, duration: number, currentTime = 0) {
        const el = find(testid)
        if (!el || typeof el.props.onLoadedmetadata !== 'function') throw Error('Missing media: ' + testid)
        Object.assign(el, { duration, currentTime })
        el.props.onLoadedmetadata({ currentTarget: el })
        await settle(2)
      }
      async function fill(testid: string, value: string | number) {
        const target = find(testid)
        const update = target?.props['onUpdate:modelValue']
        if (typeof update !== 'function' || target?.props.disabled) throw Error('Missing writable input: ' + testid)
        update(value)
        await settle(2)
      }
      async function input(testid:string,value:string) {
        const el=find(testid)
        if (!el || el.props.disabled || typeof el.props.onInput!=='function') throw Error('No enabled field: '+testid)
        el.props.onInput({target:{value}})
        await settle(3)
      }
      async function change(testid:string,value:string) {
        const el=find(testid)
        if (!el || el.props.disabled || typeof el.props.onChange!=='function') throw Error('No enabled selector: '+testid)
        el.props.onChange({target:{value}})
        await settle(3)
      }
      async function submit(testid:string) {
        const form=find(testid)
        if (typeof form?.props.onSubmit!=='function') throw Error('No form: '+testid)
        form.props.onSubmit({preventDefault(){}})
        await settle()
      }
      async function navigate(to: string) { await router.push(to); await settle() }
      // v-model updates the live value property, not the HTML attribute.
      const inputValue = (testid:string) => (find(testid) as (Node & {value:string}) | undefined)?.value
      return { html: () => serialize(root), inputValue, settle, click, toggle, imageLoaded, mediaMetadata, fill, input, change, submit, navigate, unmount: () => app.unmount(), router }
    },
    /** The client-mode instance of a source module, e.g. to throw the same MCPRequestError class the page checks. */
    module(path: string) { return load(resolve(frontend, 'src', path), false) },
    css() { return readFileSync(resolve(frontend, 'src/tokens.css'), 'utf8') + '\n' + readFileSync(resolve(frontend, 'src/base.css'), 'utf8').replace(/@import[^;]+;/g, '') + '\n' + [...styles.values()].join('\n') },
  }
}
