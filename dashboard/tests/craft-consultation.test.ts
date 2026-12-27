import test from 'node:test'
import assert from 'node:assert/strict'
import { reactive } from 'vue'
import { renderer } from './vue-render.ts'

const component = 'components/creative/CreativeCraftConsultation.vue'
const reader = () => reactive({
  projectID: 'project', project: { revision_id: 'revision', can_write: true, manifest: { name: '接戏' } },
})
const task = {
  task_id: 'check', generation: 'round4', input_revision_id: 'revision', brief: '检查接戏',
  phase: 'working', target_kind: 'shot', target_key: 'SH004',
}
const prior = { event_id: 'old', generation: 'round3', note: '第三镜保留风灯', created_at: '2026-12-26T12:00:00Z' }
const current = { event_id: 'new', generation: 'round4', note: '第四镜接绳', created_at: '2026-12-27T12:00:00Z' }

test('a previous assignment never appears as advice for the new shot, even on a legacy host', async t => {
  const ui = renderer({ read: async (name, args) => {
    if (name === 'project.crew_task_list') return { items: [{ ...task, opinion: prior }] }
    assert.equal(name, 'project.crew_task_opinions')
    assert.equal(args.task_id, task.task_id)
    return args.cursor ? { items: [current] } : { items: [prior], next_cursor: 'next' }
  } })
  const view = await ui.mount(component, { reader: reader(), shotKey: 'SH004' })
  t.after(() => view.unmount())
  assert.doesNotMatch(view.html(), /第三镜保留风灯|已有专家意见/)
  assert.match(view.html(), /等待专家意见/)
  await view.click('history-check')
  assert.match(view.html(), /委托历史[\s\S]*第四镜接绳[\s\S]*其他轮次[\s\S]*第三镜保留风灯/)
  assert.doesNotMatch(view.html().split('委托历史')[0], /第三镜保留风灯/)
})

test('new shot can open task history before its first reply and loses cached advice on denial', async t => {
  let denied = false
  const ui = renderer({ read: async name => {
    if (name === 'project.crew_task_list') return { items: [task] }
    if (denied) throw Object.assign(Error('无权读取'), { status: 403 })
    return { items: [prior] }
  } })
  const view = await ui.mount(component, { reader: reader(), shotKey: 'SH004' })
  t.after(() => view.unmount())
  await view.click('history-check')
  assert.match(view.html(), /其他轮次[\s\S]*第三镜保留风灯/)
  denied = true
  await view.click('history-check')
  assert.doesNotMatch(view.html(), /第三镜保留风灯|检查接戏/)
  assert.match(view.html(), /无权读取/)
})

test('loss of write access clears current notes and ignores pending opinion pages', async t => {
  const source = reader(), pending = Promise.withResolvers()
  const ui = renderer({ read: async name => name === 'project.crew_task_list'
    ? { items: [{ ...task, opinion: current }] }
    : pending.promise })
  const view = await ui.mount(component, { reader: source, shotKey: 'SH004' })
  t.after(() => view.unmount())
  assert.match(view.html(), /第四镜接绳/)
  await view.click('history-check')
  source.project.can_write = false
  await view.settle()
  pending.resolve({ items: [prior] })
  await view.settle()
  assert.match(view.html(), /当前项目为只读/)
  assert.doesNotMatch(view.html(), /第四镜接绳|第三镜保留风灯|检查接戏/)
})
