import test from 'node:test'
import assert from 'node:assert/strict'
import { sceneDistance } from '../src/platform/script-position.ts'

test('the scene at the reading line wins over a trailing scene or one below it', () => {
  assert.equal(sceneDistance(-400, 300, 900), 0)
  assert.ok(sceneDistance(-100, 30, 900) > sceneDistance(180, 800, 900))
  assert.equal(sceneDistance(60, 130, 400), 0)
})

test('collapsed and offscreen chapters do not acquire the active marker', () => {
  for (const [top, bottom] of [[0,0], [100,100], [-800,0], [600,900]]) {
    assert.equal(sceneDistance(top, bottom, 600), Infinity)
  }
})
