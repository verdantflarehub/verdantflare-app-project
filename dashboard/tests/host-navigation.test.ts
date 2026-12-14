import test from 'node:test'
import assert from 'node:assert/strict'
import {hostNavigation} from '../src/platform/host-navigation.ts'

function setup() {
  const paths:string[]=[]
  let finish!:()=>void, fail!:()=>void
  const nav=hostNavigation(path=>new Promise<void>((resolve,reject)=>{
    paths.push(path); finish=resolve; fail=reject
  }),()=>paths.push('restore'))
  return {nav,paths,finish:()=>finish(),fail:()=>fail()}
}
test('a fast editing → score click survives the delayed editing receipt',async()=>{
  const {nav,paths,finish}=setup()
  const task=nav.request('/editing')
  await nav.request('/music')
  assert.equal(nav.accept('/editing'),false)
  finish(); await Promise.resolve()
  assert.deepEqual(paths,['/editing','/music'])
  assert.equal(nav.accept('/music'),true)
  finish();await task
})
test('browser Back cancels a queued child route',async()=>{
  const {nav,paths,finish}=setup()
  const task=nav.request('/editing')
  await nav.request('/music')
  assert.equal(nav.accept('/script'),true)
  finish(); await task
  assert.deepEqual(paths,['/editing'])
})
test('only a current rejection restores the host path, disposal cancels pending requests',async()=>{
  const {nav,paths,fail}=setup()
  const task=nav.request('/editing')
  await nav.request('/music')
  fail(); await Promise.resolve();fail();await task
  assert.deepEqual(paths,['/editing','/music','restore'])
  const last=nav.request('/script')
  await nav.request('/cast')
  nav.stop();fail();await last
  assert.deepEqual(paths,['/editing','/music','restore','/script'])
})
