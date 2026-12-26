import test from 'node:test'
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { createCreativeSaver, creativeDraft } from '../src/platform/creative-save.ts'
import { editHash } from '../src/platform/project-edit.ts'
import type { AppSDK } from '../src/platform/types.ts'
import type { ProjectOpen } from '../src/platform/project-content.ts'

const id = (n: number) => '01900000-0000-7000-8000-' + String(n).padStart(12, '0')
const ref = { store_id: id(5), artifact_id: id(6), version_id: id(7) }
const hash = (value: string) => createHash('sha256').update(value).digest('hex')
const brief = { client: '', audience: '', message: '', action: '' }
const doc = creativeDraft('promo', 'Launch <A&B>', brief, null)
function fixture() {
  const opened: ProjectOpen = {
    project_id: id(1), revision_id: id(2),
    manifest: { project_id: id(1), name: 'Test', category: 'creative_video',
      files: [{ file_id: id(3), path: 'review.md', role: 'review', content_ref: ref }],
      domain_documents: [{ document_type: 'notes', file_id: id(3) }] },
  }
  const records = new Map<string, string>(), calls: any[] = []
  const storage = {
    getItem: (key: string) => records.get(key) ?? null,
    setItem: (key: string, value: string) => { records.set(key, value) },
    removeItem: (key: string) => { records.delete(key) },
  } as Storage
  const control = { lose: false, missing: false, deny: false, wrongRef: false, wrongHash: false, changed: false }
  let saved: any, text = ''
  const sdk = {
    context: { get: () => ({ userId: 'user', organizationId: 'org', stationId: 'station', appId: 'project', installationId: 'install', contextRevision: '1' }) },
    app: { request: async ({ path, body }: any) => {
      calls.push({ path, body })
      if (path === '/api/v1/project/commit_status') {
        assert.deepEqual(body, { project_id: id(1), commit_id: calls[0].body.commit_id })
        if (control.deny) return { status: 403, data: {} }
        if (control.missing) return { status: 404, data: { code: 'NOT_FOUND' } }
        return { status: 200, data: { state: 'committed', request_sha256: control.wrongHash ? 'bad' : await editHash(calls[0].body), result: saved } }
      }
      assert.equal(path, '/api/v1/project/edit')
      const changes = body.changes, file = changes.upsert_files[0]
      assert.equal(body.expected_revision_id, opened.revision_id)
      const manifest = structuredClone(opened.manifest)
      text = file.text
      if (manifest.domain_documents.length === 1) {
        assert.equal(file.role, 'domain')
        assert.equal(file.path, 'project-content.json')
        assert.ok(file.file_id && file.file_id !== id(4))
        assert.deepEqual(changes.set_domain_documents, [...opened.manifest.domain_documents, { document_type: 'project-content', file_id: file.file_id }])
        manifest.files.push({ file_id: id(4), path: file.path, role: file.role, content_ref: ref })
        manifest.domain_documents.push({ document_type: 'project-content', file_id: id(4) })
      } else {
        assert.equal(changes.set_domain_documents, undefined)
        assert.equal(file.file_id, id(4))
        assert.equal(file.path, 'creative/project-content.json')
        assert.equal(file.role, 'review')
      }
      saved = { project_id: id(1), revision_id: id(10), manifest }
      if (control.lose) { control.lose = false; throw Error('lost first response') }
      return { status: 200, data: saved }
    } },
    capabilities: { call: async (name: string, args: any) => {
      assert.equal(name, 'artifact.read')
      assert.deepEqual(args, { mode: 'metadata', content_ref: ref, access: { project_id: id(1), project_revision_id: id(10) } })
      if (control.changed) records.set([...records.keys()][0], 'another session')
      return { version: { ...ref, version_id: control.wrongRef ? id(8) : ref.version_id, sha256: hash(text) } }
    } },
  } as unknown as AppSDK
  const saver = () => createCreativeSaver(sdk, id(1), storage)
  return { opened, records, calls, control, saver }
}

test('creative edit binds a first document atomically and recovers the exact receipt after a lost response', async () => {
  const { opened, records, calls, control, saver } = fixture()
  control.lose = true
  await assert.rejects(saver().begin(opened, undefined, 'promo', 'Launch <A&B>', brief, null), /lost first response/)
  const [key, raw] = [...records.entries()][0]
  const changed = JSON.parse(raw); changed.request.changes.upsert_files[0].text = '{}'
  records.set(key, JSON.stringify(changed))
  await assert.rejects(saver().resume(), /保存记录或服务返回内容不正确/)
  assert.equal(calls.length, 1)
  records.set(key, raw)
  control.wrongHash = true
  await assert.rejects(saver().resume(), /保存记录/)
  control.wrongHash = false
  const result = await saver().resume()
  assert.equal(result.revision_id, id(10))
  assert.equal(result.manifest.domain_documents[1].file_id, id(4))
  assert.equal(calls.filter(c => c.path.endsWith('/edit')).length, 1)
  assert.equal(saver().pending(), null)
})

test('existing creative documents retain their identity, retries require a definitive missing receipt', async () => {
  const { opened, records, calls, control, saver } = fixture()
  opened.manifest.files.push({ file_id: id(4), path: 'creative/project-content.json', role: 'review', content_ref: ref })
  opened.manifest.domain_documents.push({ document_type: 'project-content', file_id: id(4) })
  control.lose = true
  await assert.rejects(saver().beginDocument(opened, doc), /lost/)
  control.deny = true
  await assert.rejects(saver().resume(), /未确认/)
  assert.equal(calls.length, 2)
  control.deny = false
  control.missing = true
  await saver().resume()
  assert.deepEqual(calls[0], calls[3])
  assert.equal(records.size, 0)
})

test('creative metadata must match the exact version and clearing must preserve a different pending edit', async () => {
  const { opened, records, control, saver } = fixture()
  control.wrongRef = true
  await assert.rejects(saver().beginDocument(opened, doc), /保存记录/)
  assert.ok(saver().pending())
  control.wrongRef = false
  control.changed = true
  await assert.rejects(saver().resume(), /已变化/)
  assert.deepEqual([...records.values()], ['another session'])
})

test('legacy failed write is recovered on the original revision only, after confirming no receipt', async () => {
  const { opened, records, calls, control, saver } = fixture()
  const text = JSON.stringify(doc)
  const request = { project_id: id(1), expected_revision_id: id(2), commit_id: id(11),
    changes: { upsert_files: [{ path: 'creative/project-content.json', role: 'review', text, mime: 'application/json' }] } }
  const scope = JSON.stringify(['user','org','station','project','install','1'])
  records.set('creative.save.v1:' + scope + ':' + id(1), JSON.stringify({
    version: 1, phase: 'write', request, document_sha256: hash(text), request_sha256: hash(JSON.stringify(request)),
  }))
  control.missing = true
  await assert.rejects(saver().resume({ ...opened, head_revision_id: id(9) }), /原修订/)
  assert.equal(calls.length, 1)
  await saver().resume(opened)
  assert.equal(calls[2].body.changes.upsert_files[0].text, text)
  assert.notEqual(calls[2].body.commit_id, id(11))
  assert.equal(records.size, 0)
})
