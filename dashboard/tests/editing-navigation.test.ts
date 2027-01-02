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

async function mount(start = initial) {
  const router = createRouter({ history: createProjectHistory(), routes: [{path:'/:pathMatch(.*)*', component:{}}] })
  await router.replace(start)
  const current = () => router.currentRoute.value.fullPath
  let host = {path:start, revision:1}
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

const production = root.slice(0,-'production/'.length)
const film = '/projects?category=creative_video&project='+production.split('/')[2]+'&tab='
for (const [kind,script,boards,desk] of [
  ['drama',production+'script/body',root+'boards',production+'desk'],
  ['creative',film+'brief',film+'storyboards',film+'desk'],
]) {
  test(kind+' storyboard is visible only once a refresh would reopen it',async t=>{
    const {router,current,requests,confirm,stop,reload}=await mount(script)
    t.after(stop)
    await router.push(boards)
    assert.equal(current(),script)
    assert.equal(requests[0].path,boards)
    requests[0].finish()
    await settled()
    assert.equal(current(),reload())
    await confirm(boards)
    assert.equal(current(),boards)
    assert.equal(current(),reload())
    assert.equal(requests.length,1)
  })
  test(kind+' rejected storyboard navigation stays on script and a later stage wins',async t=>{
    const {router,current,requests,confirm,stop}=await mount(script)
    t.after(stop)
    await router.push(boards)
    requests[0].reject()
    await settled()
    assert.equal(current(),script)
    await router.push(boards)
    await router.push(desk)
    requests[1].finish()
    await settled()
    await confirm(boards)
    assert.equal(current(),script)
    assert.equal(requests[2].path,desk)
    requests[2].finish()
    await confirm(desk)
    assert.equal(current(),desk)
  })
}

for (const [kind,overview,desk] of [
  ['drama',production+'panorama',production+'desk'],
  ['creative',film+'overview',film+'desk'],
  ['legacy',film.replace('creative_video','video')+'overview',film.replace('creative_video','video')+'desk'],
]) {
  test(kind+' shooting opens only when reload will return to shooting',async t=>{
    const {router,current,requests,confirm,stop,reload}=await mount(overview)
    t.after(stop)
    await router.push(desk)
    assert.equal(requests[0].path,desk)
    assert.equal(current(),overview)
    requests[0].reject()
    await settled()
    assert.equal(current(),overview)
    await router.push(desk)
    requests[1].finish()
    await settled()
    assert.equal(current(),reload())
    await confirm(desk)
    assert.equal(current(),desk)
    assert.equal(current(),reload())
    assert.equal(requests.length,2)
  })
}
test('a shot change within the creative desk remains immediate',async t=>{
  const desk=film+'desk&target=shot/SH002'
  const {router,current,requests,stop}=await mount(desk)
  t.after(stop)
  const target=desk.replace('SH002','SH003')
  await router.replace(target)
  assert.equal(current(),target)
  assert.equal(requests.length,1)
  requests[0].finish()
})

for(const [kind,base,key] of [
  ['creative',film,'shot'],
  ['legacy',film.replace('creative_video','video'),'board'],
]) {
  test(kind+' opens a specific shot when the host escapes the slash in its query',async t=>{
    const from=base+'storyboards&shot=SH002'
    const desk=base+'desk&target='+key+'/SH002'
    const {router,current,requests,confirm,stop}=await mount(from)
    t.after(stop)
    await router.push(desk)
    assert.equal(current(),from)
    requests[0].finish()
    await settled()
    await confirm(canonicalRoute('project',desk))
    assert.equal(current(),desk)
    assert.equal(requests.length,1)
  })
}
test('a delayed encoded desk address cannot override the following shot',async t=>{
  const first=film+'desk&target=shot/SH002'
  const next=film+'desk&target=shot/SH003'
  const from=film+'storyboards'
  const {router,current,requests,confirm,stop}=await mount(from)
  t.after(stop)
  await router.push(first)
  await router.push(next)
  requests[0].finish()
  await settled()
  await confirm(canonicalRoute('project',first))
  assert.equal(current(),from)
  requests[1].finish()
  await confirm(canonicalRoute('project',next))
  assert.equal(current(),next)
  assert.equal(requests.length,2)
})

for (const [label, start, target] of [
  ['first drama edit', production+'desk', root+'editing'],
  ['first creative edit', film+'desk', film+'edit&edit=clip1'],
  ['another creative cut', film+'edit&edit=clip1', film+'edit&edit=clip2'],
]) {
  test(label+' is visible only after Studio can reopen the same edit', async t => {
    const {router,current,requests,confirm,stop,reload}=await mount(start)
    t.after(stop)
    await router.push(target)
    assert.equal(current(),start)
    requests[0].reject()
    await settled()
    assert.equal(current(),start)
    await router.push(target)
    requests[1].finish()
    await settled()
    assert.equal(current(),start)
    await confirm(target)
    assert.equal(current(),target)
    assert.equal(current(),reload())
    assert.equal(requests.length,2)
  })
}

for(const [label,from,to] of [
  ['open delivery','edit&edit=one','delivery'],
  ['change format','delivery','delivery&variant=v1'],
  ['choose export','delivery&variant=v1','delivery&variant=v1&package=p1'],
]) {
  test(label+' cannot show a different download from the reload target',async t=>{
    const {router,current,requests,confirm,stop,reload}=await mount(film+from)
    t.after(stop)
    await router.push(film+to)
    assert.equal(current(),film+from)
    requests[0].reject()
    await settled()
    assert.equal(current(),film+from)
    await router.push(film+to)
    requests[1].finish()
    await settled()
    assert.equal(current(),reload())
    await confirm(film+to)
    assert.equal(current(),film+to)
    assert.equal(current(),reload())
    assert.equal(requests.length,2)
  })
}

const delivery = production + 'delivery'
const master = delivery + '/episode/E2/master'
const output = delivery + '/final'
for (const [label, start, target] of [
  ['episode from editing', initial, master],
  ['episode list', master, delivery],
  ['output', delivery, output],
  ['package', output, output + '/package'],
  ['version', output + '?version=v1', output + '?version=v2'],
]) {
  test('drama delivery waits for the reload address when opening ' + label, async t => {
    const {router,current,requests,confirm,stop,reload} = await mount(start)
    t.after(stop)
    await router.push(target)
    assert.equal(requests[0].path,target)
    requests[0].finish()
    await settled()
    assert.equal(current(),reload())
    await confirm(target)
    assert.equal(current(),target)
    assert.equal(current(),reload())
    assert.equal(requests.length,1)
  })
}
test('rejected and superseded delivery requests never open another episode', async t => {
  const {router,current,requests,confirm,stop} = await mount(delivery)
  t.after(stop)
  const first = delivery + '/episode/E1/master'
  await router.push(first)
  requests[0].reject()
  await settled()
  assert.equal(current(),delivery)
  await router.push(first)
  await router.push(master)
  requests[1].finish()
  await settled()
  await confirm(first)
  assert.equal(current(),delivery)
  await confirm(master)
  requests[2].finish()
  assert.equal(current(),master)
})
