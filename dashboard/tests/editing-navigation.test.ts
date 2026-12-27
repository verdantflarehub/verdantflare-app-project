import assert from 'node:assert/strict'
import test from 'node:test'
import { createRouter } from 'vue-router'
import { bindProjectNavigation } from '../src/platform/host-navigation.ts'
import { createProjectHistory } from '../src/platform/project-history.ts'
import { canonicalRoute } from '../src/platform/route-links.ts'

const root = '/ai_short_drama/01900000-0000-7000-8000-000000000001/production/'
const initial = root + 'editing/E2/S1/SH003'
const next = root + 'editing/E2/S1/SH004'
const other = root + 'editing/E1'
const back = root + 'quality/E2/S1/SH003'
const settled = () => new Promise<void>(resolve => setImmediate(resolve))

async function mount() {
  const router = createRouter({ history: createProjectHistory(), routes: [{path:'/:pathMatch(.*)*', component:{}}] })
  await router.replace(initial)
  const current = () => router.currentRoute.value.fullPath
  let host = {path:initial, revision:1}
  const requests: {path:string; finish:()=>void; reject:()=>void}[] = []
  let receive: ((r: typeof host) => void) | undefined
  const stop = bindProjectNavigation(router, {
    get: () => host,
    subscribe(fn) { receive = fn; return () => { receive = undefined } },
    request(input) {
      assert.equal(input.target, 'app')
      return new Promise<void>((finish,reject) => requests.push({path:input.path,finish,reject}))
    },
  })
  async function confirm(path:string) {
    host = {path, revision:host.revision + 1}
    receive?.(host)
    await settled()
  }
  return {router,current,requests,confirm,stop,reload:()=>canonicalRoute('project',host.path)}
}

test('editing never shows a shot different from the reload target while Studio checks navigation',async t=>{
  const {router,current,requests,confirm,stop,reload}=await mount()
  t.after(stop)
  await router.replace(next)
  assert.equal(requests[0].path,next)
  assert.equal(current(),initial)
  requests[0].finish()
  await settled()
  assert.equal(current(),reload())
  await confirm(next)
  assert.equal(current(),next)
  assert.equal(current(),reload())
  assert.equal(requests.length,1)
})
test('changing episodes waits for Studio, rejection keeps the previous shot',async t=>{
  const {router,current,requests,confirm,stop}=await mount()
  t.after(stop)
  await router.replace(other)
  assert.equal(current(),initial)
  requests[0].reject()
  await settled()
  assert.equal(current(),initial)
  await router.replace(other)
  await confirm(other)
  requests[1].finish()
  assert.equal(current(),other)
  assert.equal(requests.length,2)
})
test('when shots change rapidly a delayed first echo never replaces the last selection',async t=>{
  const {router,current,requests,confirm,stop}=await mount()
  t.after(stop)
  await router.replace(next)
  await router.replace(other)
  assert.equal(requests.length,1)
  requests[0].finish()
  await settled()
  await confirm(next)
  assert.equal(current(),initial)
  assert.equal(requests[1].path,other)
  await confirm(other)
  requests[1].finish()
  assert.equal(current(),other)
})
test('browser Back cancels pending changes and disposal removes both directions',async()=>{
  const {router,current,requests,confirm,stop}=await mount()
  await router.replace(next)
  await router.replace(other)
  await confirm(back)
  requests[0].finish()
  await settled()
  assert.equal(current(),back)
  assert.equal(requests.length,1)
  await confirm(initial)
  stop()
  await confirm(other)
  assert.equal(current(),initial)
  await router.replace(next)
  assert.equal(current(),next)
  assert.equal(requests.length,1)
})
test('leaving editing for quality keeps local return history and sends only one request',async t=>{
  const {router,current,requests,confirm,stop}=await mount()
  t.after(stop)
  await router.push(back)
  assert.equal(current(),back)
  assert.equal(router.options.history.state.back,initial)
  await confirm(back)
  requests[0].finish()
  assert.equal(requests.length,1)
})
