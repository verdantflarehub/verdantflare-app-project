import test from 'node:test'
import assert from 'node:assert/strict'
import { parseProjectContent, type ProjectOpen } from '../src/platform/project-content.ts'
import { businessChanges } from '../src/platform/project-revision-diff.ts'
import {
  approvedCharacterReferenceIds,
  characterCandidateReferences,
  dramaCharacterReturnRoute,
  dramaCharacterSourceRoute,
  fixedCharacterSource,
  projectSources,
} from '../src/platform/project-source.ts'
import {
  characterImportHash,
  characterReviewHash,
  createBootstrapTracker,
  createCharacterBootstrapController,
  createCharacterImporter,
  createCharacterReviewController,
  createCharacterReviewer,
  createDramaCharacterEditController,
  dramaCharacterImageFiles,
  patchDramaCharacterSource,
  readOwnedAssignDramaIntent,
  verifyDramaCharacterEditPayload,
  type BridgeProjectSnapshot,
} from '../src/platform/character-bridge.ts'
import { createProjectCreator, createRequestHash } from '../src/platform/project-create.ts'
import { contentChanges, createProjectEditor, editHash } from '../src/platform/project-edit.ts'
import type { RecoveryStorage } from '../src/platform/asset-import.ts'
import type { AppSDK, Context, RequestInput, Response } from '../src/platform/types.ts'

const id = (n: number) => `01900000-0000-7000-8000-${String(n).padStart(12, '0')}`
const sha = (ch: string) => ch.repeat(64)

function characterProjectFixture(opts?: { approved?: boolean; replacedRef?: boolean }): { project: ProjectOpen; raw: string } {
  const refV1 = { store_id: id(10), artifact_id: id(11), version_id: id(12) }
  const refV2 = { store_id: id(10), artifact_id: id(11), version_id: id(13) }
  const basisRef = { store_id: id(10), artifact_id: id(14), version_id: id(15) }
  const portraitId = id(20), sheetId = id(21), basisId = id(22)
  const project: ProjectOpen = {
    project_id: id(100),
    revision_id: id(101),
    head_revision_id: id(101),
    can_write: true,
    manifest: {
      project_id: id(100),
      name: '女刺客',
      category: 'character',
      files: [
        { file_id: portraitId, path: 'portrait.png', role: 'reference', content_ref: opts?.replacedRef ? refV2 : refV1 },
        { file_id: sheetId, path: 'sheet.png', role: 'reference', content_ref: { store_id: id(10), artifact_id: id(16), version_id: id(17) } },
        { file_id: basisId, path: 'reviews/character/basis.md', role: 'record', content_ref: basisRef },
      ],
      domain_documents: [],
    },
  }
  const raw = JSON.stringify({
    schema_version: 1,
    kind: 'project-content',
    category: 'character',
    character: {
      name: '女刺客',
      portrait_file_id: portraitId,
      sheet_file_id: sheetId,
      ...(opts?.approved ? {
        reference_reviews: [{
          key: 'rev_1',
          approved_by: id(2),
          approved_at: '2026-12-03T01:00:00Z',
          basis_file_id: basisId,
          files: [{ file_id: portraitId, content_ref: refV1, sha256: sha('a') }],
        }],
      } : {}),
      import_sources: [{
        key: 'imp_1',
        source_project_id: id(200),
        source_revision_id: id(201),
        source_character_key: 'p1',
        imported_at: '2026-12-03T00:30:00Z',
        imported_by: id(2),
        files: [{
          source_file_id: id(202),
          source_sha256: sha('a'),
          target_file_id: portraitId,
          target_content_ref: opts?.replacedRef ? refV2 : refV1,
        }],
      }],
    },
  })
  return { project, raw }
}

function dramaProjectFixture(characterSource?: { project_id: string; revision_id: string; reference_file_ids: string[] }): { project: ProjectOpen; raw: string } {
  const localFace = id(301)
  const project: ProjectOpen = {
    project_id: id(200),
    revision_id: id(201),
    head_revision_id: id(201),
    can_write: true,
    manifest: {
      project_id: id(200),
      name: '雨夜渡符',
      category: 'ai_short_drama',
      files: [{ file_id: localFace, path: 'p1/face.png', role: 'reference', content_ref: { store_id: id(10), artifact_id: id(310), version_id: id(311) } }],
      domain_documents: [],
    },
  }
  const raw = JSON.stringify({
    schema_version: 1,
    kind: 'project-content',
    category: 'ai_short_drama',
    ai_short_drama: {
      globals: [
        {
          key: 'assassin',
          kind: 'character',
          name: '女刺客',
          ...(characterSource ? { character_source: characterSource } : {}),
        },
        {
          key: 'p1',
          kind: 'character',
          name: '存量人物P1',
          file_ids: [localFace],
        },
        {
          key: 'bgm_main',
          kind: 'music',
          name: '主配乐',
          music_source: { project_id: id(400), revision_id: id(401), song_key: 'song_1' },
        },
      ],
      episodes: [],
    },
  })
  return { project, raw }
}

test('parseProjectContent projects character_source, reference_reviews, and import_sources while preserving legacy drama', () => {
  const src = { project_id: id(100), revision_id: id(101), reference_file_ids: [id(20)] }
  const { project: dramaProj, raw: dramaRaw } = dramaProjectFixture(src)
  const drama = parseProjectContent(dramaRaw, dramaProj)
  const assassin = drama.ai_short_drama!.globals.find(g => g.key === 'assassin')!
  assert.deepEqual(assassin.character_source, src)
  assert.equal(drama.ai_short_drama!.globals.find(g => g.key === 'p1')!.character_source, null)

  // Reject character_source on non-character global or duplicate/empty reference_file_ids
  const badProp = JSON.parse(dramaRaw)
  badProp.ai_short_drama.globals[0].kind = 'prop'
  assert.throws(() => parseProjectContent(JSON.stringify(badProp), dramaProj))
  const badDup = JSON.parse(dramaRaw)
  badDup.ai_short_drama.globals[0].character_source.reference_file_ids = [id(20), id(20)]
  assert.throws(() => parseProjectContent(JSON.stringify(badDup), dramaProj))

  // Character project parses reference_reviews and import_sources
  const { project: charProj, raw: charRaw } = characterProjectFixture({ approved: true })
  const charContent = parseProjectContent(charRaw, charProj)
  assert.equal(charContent.character!.reference_reviews!.length, 1)
  assert.equal(charContent.character!.import_sources!.length, 1)

  // Project sources include both character and music without regressing music
  const sources = projectSources(drama)
  assert.equal(sources.some(s => s.key === 'project:character:assassin' && s.category === 'character'), true)
  assert.equal(sources.some(s => s.key === 'project:music:bgm_main' && s.category === 'music'), true)
})

test('fixedCharacterSource accepts any image reference in fixed revision without reference_reviews and rejects non-images', () => {
  // Legacy reference_reviews parsing remains intact while no longer gating selection (A04).
  const approvedFixture = characterProjectFixture({ approved: true })
  const approvedContent = parseProjectContent(approvedFixture.raw, approvedFixture.project)
  assert.deepEqual([...approvedCharacterReferenceIds(approvedFixture.project, approvedContent)], [id(20)])
  const cands = characterCandidateReferences(approvedFixture.project, approvedContent)
  assert.deepEqual(cands.map(c => c.file_id), [id(20), id(21)])
  assert.deepEqual(fixedCharacterSource(approvedFixture.project, approvedContent, [id(20), id(21)]), {
    project_id: id(100), revision_id: id(101), reference_file_ids: [id(20), id(21)],
  })

  // Unreviewed character revision (no reference_reviews at all) can bind all image references.
  const unreviewedFixture = characterProjectFixture({ approved: false })
  const unreviewedContent = parseProjectContent(unreviewedFixture.raw, unreviewedFixture.project)
  assert.equal(approvedCharacterReferenceIds(unreviewedFixture.project, unreviewedContent).size, 0)
  assert.deepEqual(fixedCharacterSource(unreviewedFixture.project, unreviewedContent, [id(20), id(21)]), {
    project_id: id(100), revision_id: id(101), reference_file_ids: [id(20), id(21)],
  })

  // Replacing image bytes without re-reviewing still allows binding the fixed revision image.
  const replacedFixture = characterProjectFixture({ approved: true, replacedRef: true })
  const replacedContent = parseProjectContent(replacedFixture.raw, replacedFixture.project)
  assert.equal(approvedCharacterReferenceIds(replacedFixture.project, replacedContent).size, 0)
  assert.deepEqual(fixedCharacterSource(replacedFixture.project, replacedContent, [id(20)]), {
    project_id: id(100), revision_id: id(101), reference_file_ids: [id(20)],
  })

  // Non-image files (e.g. markdown record) and missing file IDs are still rejected.
  assert.throws(() => fixedCharacterSource(unreviewedFixture.project, unreviewedContent, [id(22)]), /不是图片/)
  assert.throws(() => fixedCharacterSource(unreviewedFixture.project, unreviewedContent, [id(99)]), /不在该固定修订/)
})

test('businessChanges isolates character_source diff per character key and patchDramaCharacterSource preserves other globals', () => {
  const before = dramaProjectFixture()
  const srcA = { project_id: id(100), revision_id: id(101), reference_file_ids: [id(20)] }
  const patched = patchDramaCharacterSource(before.raw, 'assassin', srcA)
  const beforeContent = parseProjectContent(before.raw, before.project)
  const afterContent = parseProjectContent(patched, before.project)
  const diffs = businessChanges(beforeContent, afterContent)
  assert.equal(diffs.length, 1)
  assert.equal(diffs[0].key, 'global/assassin/character-source')
  assert.deepEqual(diffs[0].after?.value, srcA)
  assert.deepEqual(afterContent.ai_short_drama!.globals.find(g => g.key === 'p1'), beforeContent.ai_short_drama!.globals.find(g => g.key === 'p1'))
  assert.deepEqual(afterContent.ai_short_drama!.globals.find(g => g.key === 'bgm_main'), beforeContent.ai_short_drama!.globals.find(g => g.key === 'bgm_main'))
})

test('return route preserves drama project, fixed revision, character key, and filters while rejecting unsafe URLs', () => {
  const originPath = `/ai_short_drama/${id(200)}/materials/character/assassin?revision=${id(201)}&q=%E5%88%BA%E5%AE%A2&status=ready`
  const route = dramaCharacterSourceRoute({ project_id: id(100), revision_id: id(101), reference_file_ids: [id(20)] }, originPath)
  assert.equal(route.query.project, id(100))
  assert.equal(route.query.revision, id(101))
  assert.equal(route.query.fromDrama, originPath)
  const headPath = originPath.replace('revision=' + id(201) + '&', '')
  const pinned = dramaCharacterSourceRoute({ project_id: id(100), revision_id: id(101), reference_file_ids: [id(20)] }, headPath, id(201))
  const returned = new URL(pinned.query.fromDrama!, 'https://studio.invalid')
  assert.equal(returned.pathname, new URL(originPath, returned).pathname)
  assert.equal(returned.searchParams.get('revision'), id(201))
  assert.equal(returned.searchParams.get('q'), '刺客')
  assert.equal(returned.searchParams.get('status'), 'ready')
  assert.equal(dramaCharacterReturnRoute(route.query.fromDrama), originPath)
  assert.equal(dramaCharacterReturnRoute('https://evil.example/ai_short_drama/x'), undefined)
  assert.equal(dramaCharacterReturnRoute('/ai_short_drama/not-a-uuid/materials/character/a'), undefined)
  assert.equal(dramaCharacterReturnRoute(`/ai_short_drama/${id(200)}/materials/character/a#frag`), undefined)
})

test('character_import and character_review clients recover with stable commit_id and verify request hashes', async () => {
  const store = new Map<string, string>()
  const storage = {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => { store.set(k, v) },
    removeItem: (k: string) => { store.delete(k) },
  }
  const ctx: Context = {
    userId: id(1), organizationId: id(2), stationId: id(3), appId: 'project', installationId: id(4), contextRevision: 'r1',
  }
  const seenCalls: { path: string; body: any }[] = []
  let failOnce = true
  const sdk: AppSDK = {
    context: { get: () => ctx, subscribe: () => () => {} },
    lifecycle: { subscribe: () => () => {} },
    capabilities: { call: async () => ({}) },
    navigation: { request: async () => {} },
    app: {
      request: async (input: RequestInput): Promise<Response> => {
        seenCalls.push({ path: input.path, body: input.body })
        if (input.path === '/api/v1/project/character_import') {
          if (failOnce) {
            failOnce = false
            return { status: 503, data: { code: 'DEPENDENCY_UNAVAILABLE' } }
          }
          return { status: 200, data: { project_id: id(100), revision_id: id(105), manifest: { project_id: id(100) } } }
        }
        if (input.path === '/api/v1/project/character_review') {
          return { status: 200, data: { project_id: id(100), revision_id: id(106), manifest: { project_id: id(100) } } }
        }
        if (input.path === '/api/v1/project/commit_status') {
          const req = seenCalls.find(c => c.path === '/api/v1/project/character_import')!.body
          return {
            status: 200,
            data: {
              state: 'committed',
              request_sha256: await characterImportHash(req),
              result: { project_id: id(100), revision_id: id(105), manifest: { project_id: id(100) } },
            },
          }
        }
        return { status: 404, data: { code: 'NOT_FOUND' } }
      },
    },
  }

  const importer = createCharacterImporter(sdk, storage, id(100))
  await importer.begin({
    expected_revision_id: id(101),
    source_project_id: id(200),
    source_revision_id: id(201),
    source_character_key: 'p1',
    source_file_ids: [id(301)],
    character_name: '存量人物P1',
  })
  const firstCommitId = importer.pending()!.request.commit_id
  await assert.rejects(() => importer.submit(), /暂未确认/)
  // Retry reuses exact same commit_id
  const recovered = await importer.submit()
  assert.equal(recovered.state, 'committed')
  assert.equal(recovered.revision, id(105))
  assert.equal(seenCalls[0].body.commit_id, firstCommitId)
  assert.equal(seenCalls[1].body.commit_id, firstCommitId)
  const statusCheck = await importer.status()
  assert.equal(statusCheck.state, 'committed')
  await importer.clearTerminal()
  assert.equal(importer.pending(), undefined)
  importer.dispose()

  const reviewer = createCharacterReviewer(sdk, storage, id(100))
  await reviewer.begin({ expected_revision_id: id(105), file_ids: [id(20)], basis_text: '人类审定通过' })
  assert.match(await characterReviewHash(reviewer.pending()!.request), /^[0-9a-f]{64}$/)
  const revRes = await reviewer.submit()
  assert.equal(revRes.state, 'committed')
  assert.equal(revRes.revision, id(106))
  await reviewer.clearTerminal()
  reviewer.dispose()

  const { project: dramaProj, raw: dramaRaw } = dramaProjectFixture()
  const drama = parseProjectContent(dramaRaw, dramaProj)
  const p1 = drama.ai_short_drama!.globals.find(g => g.key === 'p1')!
  assert.equal(dramaCharacterImageFiles(dramaProj, p1).length, 1)

  const tracker = createBootstrapTracker(sdk, storage, id(200), 'p1')
  tracker.save({ dramaProjectId: id(200), dramaRevisionId: id(201), characterKey: 'p1', characterName: 'P1', sourceFileIds: [id(301)], createdProjectId: id(100) })
  assert.equal(tracker.read()?.createdProjectId, id(100))
  tracker.clear()
  assert.equal(tracker.read(), undefined)
})

function makeRecoveryHarness(opts?: {
  dramaProjectId?: string
  dramaRevisionId?: string
  createdProjectId?: string
  createdRevisionId?: string
  importedRevisionId?: string
  reviewedRevisionId?: string
  boundDramaRevisionId?: string
  targetPortraitId?: string
  basisFileId?: string
}) {
  const dramaProjectId = opts?.dramaProjectId || id(200)
  const dramaRevisionId = opts?.dramaRevisionId || id(201)
  const createdProjectId = opts?.createdProjectId || id(100)
  const createdRevisionId = opts?.createdRevisionId || id(101)
  const importedRevisionId = opts?.importedRevisionId || id(102)
  const reviewedRevisionId = opts?.reviewedRevisionId || id(103)
  const boundDramaRevisionId = opts?.boundDramaRevisionId || id(202)
  const dramaDocFileId = id(290)
  const localFaceId = id(301)
  const targetPortraitId = opts?.targetPortraitId || id(410)
  const basisFileId = opts?.basisFileId || id(411)
  const portraitRef = { store_id: id(10), artifact_id: id(420), version_id: id(421) }
  const basisRef = { store_id: id(10), artifact_id: id(422), version_id: id(423) }

  const store = new Map<string, string>()
  let failRemoveMatch: ((key: string) => boolean) | undefined
  let failSetMatch: ((key: string) => boolean) | undefined
  const storage: RecoveryStorage = {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => {
      if (failSetMatch?.(k)) throw new Error(`injected setItem failure: ${k}`)
      store.set(k, v)
    },
    removeItem: (k: string) => {
      if (failRemoveMatch?.(k)) throw new Error(`injected removeItem failure: ${k}`)
      store.delete(k)
    },
  }

  const ctx: Context = {
    userId: id(1), organizationId: id(2), stationId: id(3), appId: 'project', installationId: id(4), contextRevision: 'r1',
  }

  const baseDramaRaw = JSON.stringify({
    schema_version: 1,
    kind: 'project-content',
    category: 'ai_short_drama',
    ai_short_drama: {
      globals: [
        { key: 'assassin', kind: 'character', name: '女刺客' },
        { key: 'p1', kind: 'character', name: '存量人物P1', file_ids: [localFaceId] },
        { key: 'bgm_main', kind: 'music', name: '主配乐', music_source: { project_id: id(400), revision_id: id(401), song_key: 'song_1' } },
      ],
      episodes: [],
    },
  })

  const dramaDocs = new Map<string, { project: ProjectOpen; raw: string }>()
  function registerDramaRev(revId: string, raw: string, headRevId = revId, canWrite = true) {
    const project: ProjectOpen = {
      project_id: dramaProjectId,
      revision_id: revId,
      head_revision_id: headRevId,
      can_write: canWrite,
      manifest: {
        project_id: dramaProjectId,
        name: '雨夜渡符',
        category: 'ai_short_drama',
        files: [
          { file_id: localFaceId, path: 'p1/face.png', role: 'reference', content_ref: { store_id: id(10), artifact_id: id(310), version_id: id(311) } },
          { file_id: dramaDocFileId, path: 'project-content.json', role: 'domain', content_ref: { store_id: id(10), artifact_id: id(312), version_id: revId } },
        ],
        domain_documents: [{ document_type: 'project-content', file_id: dramaDocFileId }],
      },
    }
    dramaDocs.set(revId, { project, raw })
  }
  registerDramaRev(dramaRevisionId, baseDramaRaw)

  let currentDramaHead = dramaRevisionId
  const charRevs = new Map<string, { project: ProjectOpen; raw: string }>()
  const commits = new Map<string, { state: string; request_sha256: string; result?: any }>()
  const calls: { path: string; body: any }[] = []
  let nextEditFailStatus: { status: number; code: string } | undefined
  let nextReviewFailStatus: { status: number; code: string } | undefined
  let editSeq = 0

  function makeCharRev(revId: string, opts2: { imported?: boolean; reviewed?: boolean; sourceKey?: string; name?: string }) {
    const files: ProjectOpen['manifest']['files'] = [
      { file_id: id(405), path: 'README.md', role: 'review', content_ref: { store_id: id(10), artifact_id: id(406), version_id: id(407) } },
    ]
    if (opts2.imported) {
      files.push({ file_id: targetPortraitId, path: 'imports/face.png', role: 'reference', content_ref: portraitRef })
    }
    if (opts2.reviewed) {
      files.push({ file_id: basisFileId, path: 'reviews/character/basis.md', role: 'record', content_ref: basisRef })
    }
    const project: ProjectOpen = {
      project_id: createdProjectId,
      revision_id: revId,
      head_revision_id: revId,
      can_write: true,
      manifest: {
        project_id: createdProjectId,
        name: opts2.name || '存量人物P1',
        category: 'character',
        files,
        domain_documents: [],
      },
    }
    const raw = JSON.stringify({
      schema_version: 1,
      kind: 'project-content',
      category: 'character',
      character: {
        name: opts2.name || '存量人物P1',
        ...(opts2.imported ? {
          portrait_file_id: targetPortraitId,
          import_sources: [{
            key: 'imp_1',
            source_project_id: dramaProjectId,
            source_revision_id: dramaRevisionId,
            source_character_key: opts2.sourceKey || 'p1',
            imported_at: '2026-12-03T01:00:00Z',
            imported_by: id(1),
            files: [{ source_file_id: localFaceId, source_sha256: sha('a'), target_file_id: targetPortraitId, target_content_ref: portraitRef }],
          }],
        } : {}),
        ...(opts2.reviewed ? {
          reference_reviews: [{
            key: 'rev_1',
            approved_by: id(1),
            approved_at: '2026-12-03T01:05:00Z',
            basis_file_id: basisFileId,
            files: [{ file_id: targetPortraitId, content_ref: portraitRef, sha256: sha('a') }],
          }],
        } : {}),
      },
    })
    charRevs.set(revId, { project, raw })
  }

  const sdk: AppSDK = {
    context: { get: () => ctx, subscribe: () => () => {} },
    lifecycle: { subscribe: () => () => {} },
    capabilities: { call: async () => ({}) },
    navigation: { request: async () => {} },
    app: {
      request: async (input: RequestInput): Promise<Response> => {
        const body = JSON.parse(JSON.stringify(input.body))
        calls.push({ path: input.path, body })
        if (input.path === '/api/v1/project/create') {
          const reqHash = await createRequestHash(body)
          const existing = commits.get(body.commit_id)
          if (existing) return { status: 200, data: existing.result }
          const entryFileId = id(405)
          const result = {
            project_id: createdProjectId,
            revision_id: createdRevisionId,
            manifest_ref: { store_id: id(10), artifact_id: id(401), version_id: id(402) },
            manifest: {
              schema_version: 1,
              kind: 'project',
              project_id: createdProjectId,
              name: body.name,
              category: body.category,
              status: 'draft',
              entry_document_id: entryFileId,
              files: [{ file_id: entryFileId, path: body.entry_path, role: 'review', content_ref: { store_id: id(10), artifact_id: id(406), version_id: id(407) } }],
            },
          }
          makeCharRev(createdRevisionId, { name: body.name })
          commits.set(body.commit_id, { state: 'committed', request_sha256: reqHash, result })
          return { status: 200, data: result }
        }
        if (input.path === '/api/v1/project/character_import') {
          const reqHash = await characterImportHash(body)
          const existing = commits.get(body.commit_id)
          if (existing) return { status: 200, data: existing.result }
          makeCharRev(importedRevisionId, { imported: true, sourceKey: body.source_character_key, name: body.character_name })
          const result = { project_id: createdProjectId, revision_id: importedRevisionId, manifest: { project_id: createdProjectId } }
          commits.set(body.commit_id, { state: 'committed', request_sha256: reqHash, result })
          return { status: 200, data: result }
        }
        if (input.path === '/api/v1/project/character_review') {
          if (nextReviewFailStatus) {
            const failSpec = nextReviewFailStatus
            nextReviewFailStatus = undefined
            if (failSpec.code === 'REVISION_CONFLICT') {
              commits.set(body.commit_id, { state: 'conflict', request_sha256: await characterReviewHash(body) })
            }
            return { status: failSpec.status, data: { code: failSpec.code } }
          }
          const reqHash = await characterReviewHash(body)
          const existing = commits.get(body.commit_id)
          if (existing) return { status: 200, data: existing.result }
          makeCharRev(reviewedRevisionId, { imported: true, reviewed: true })
          const result = { project_id: body.project_id, revision_id: reviewedRevisionId, manifest: { project_id: body.project_id } }
          commits.set(body.commit_id, { state: 'committed', request_sha256: reqHash, result })
          return { status: 200, data: result }
        }
        if (input.path === '/api/v1/project/edit') {
          const reqHash = await editHash(body)
          if (nextEditFailStatus) {
            const failSpec = nextEditFailStatus
            nextEditFailStatus = undefined
            if (failSpec.code === 'REVISION_CONFLICT') {
              commits.set(body.commit_id, { state: 'conflict', request_sha256: reqHash })
            }
            return { status: failSpec.status, data: { code: failSpec.code } }
          }
          const existing = commits.get(body.commit_id)
          if (existing && existing.state === 'committed') return { status: 200, data: existing.result }
          if (body.expected_revision_id !== currentDramaHead) {
            commits.set(body.commit_id, { state: 'conflict', request_sha256: reqHash })
            return { status: 409, data: { code: 'REVISION_CONFLICT' } }
          }
          editSeq += 1
          const nextRev = editSeq === 1 ? boundDramaRevisionId : id(202 + editSeq)
          const nextText = body.changes.upsert_files[0].text as string
          currentDramaHead = nextRev
          registerDramaRev(nextRev, nextText, nextRev)
          const result = { project_id: body.project_id, revision_id: nextRev, manifest: { project_id: body.project_id } }
          commits.set(body.commit_id, { state: 'committed', request_sha256: reqHash, result })
          return { status: 200, data: result }
        }
        if (input.path === '/api/v1/project/commit_status') {
          const rec = commits.get(body.commit_id)
          if (!rec) return { status: 404, data: { code: 'NOT_FOUND' } }
          return { status: 200, data: rec }
        }
        return { status: 404, data: { code: 'NOT_FOUND' } }
      },
    },
  }

  async function loadProject(projectId: string, revisionId?: string): Promise<BridgeProjectSnapshot> {
    if (projectId === dramaProjectId) {
      const targetRev = revisionId || currentDramaHead
      const entry = dramaDocs.get(targetRev)
      if (!entry) throw new Error(`missing drama rev ${targetRev}`)
      const proj = { ...entry.project, head_revision_id: currentDramaHead }
      return {
        project: proj,
        content: parseProjectContent(entry.raw, proj),
        document: async () => ({ text: entry.raw }),
      }
    }
    if (projectId === createdProjectId) {
      const targetRev = revisionId || reviewedRevisionId
      const entry = charRevs.get(targetRev)
      if (!entry) throw new Error(`missing char rev ${targetRev}`)
      return {
        project: entry.project,
        content: parseProjectContent(entry.raw, entry.project),
        document: async () => ({ text: entry.raw }),
      }
    }
    throw new Error(`unknown project ${projectId}`)
  }

  return {
    dramaProjectId,
    dramaRevisionId,
    createdProjectId,
    createdRevisionId,
    importedRevisionId,
    reviewedRevisionId,
    boundDramaRevisionId,
    localFaceId,
    targetPortraitId,
    dramaDocFileId,
    baseDramaRaw,
    store,
    storage,
    ctx,
    sdk,
    calls,
    loadProject,
    makeCharRev,
    registerDramaRev,
    setCurrentDramaHead(rev: string, raw: string) {
      currentDramaHead = rev
      registerDramaRev(rev, raw, rev)
    },
    setFailRemove(fn?: (key: string) => boolean) { failRemoveMatch = fn },
    setFailSet(fn?: (key: string) => boolean) { failSetMatch = fn },
    setNextEditFail(spec?: { status: number; code: string }) { nextEditFailStatus = spec },
    setNextReviewFail(spec?: { status: number; code: string }) { nextReviewFailStatus = spec },
    countCalls: (path: string) => calls.filter(c => c.path === path).length,
  }
}

test('the drama character source keeps the original organization across an interrupted create',async()=>{
  const h=makeRecoveryHarness()
  const snap=await h.loadProject(h.dramaProjectId,h.dramaRevisionId)
  const input={dramaProject:snap.project,dramaName:'样例',readDramaDoc:snap.document,
    characterName:'主角',sourceFileIds:[h.localFaceId],approveAndBind:false,groupId:id(220)}
  const open=()=>createCharacterBootstrapController(h.sdk,h.storage,{dramaProjectId:h.dramaProjectId,characterKey:'p1',loadProject:h.loadProject})
  let c=open()
  h.setFailRemove(k=>k.startsWith('project.create.v1:'))
  await assert.rejects(c.run(input))
  assert.equal(c.readState()?.groupId,id(220))
  assert.equal(h.calls.find(call=>call.path==='/api/v1/project/create')?.body.group_id,id(220))
  c.dispose()
  h.setFailRemove(undefined)
  c=open()
  assert.equal((await c.run({...input,groupId:id(221)})).kind,'imported')
  assert.equal(h.countCalls('/api/v1/project/create'),1)
  assert.equal(h.countCalls('/api/v1/project/character_import'),1)
  assert.equal(h.countCalls('/api/v1/project/character_review'),0)
  c.dispose()
})

test('bootstrap persists workflow receipt BEFORE clearTerminal and recovers cleanup across all 4 steps with zero duplicate writes', async () => {
  const h = makeRecoveryHarness()
  const dramaSnap = await h.loadProject(h.dramaProjectId, h.dramaRevisionId)
  const runInput = {
    dramaProject: dramaSnap.project,
    dramaName: '雨夜渡符',
    readDramaDoc: dramaSnap.document,
    characterName: '存量人物P1',
    sourceFileIds: [h.localFaceId],
    approveAndBind: true,
    approvalBasis: '确认初版身份参考合格。',
  }

  // Interrupt 1: crash right when creator.clearTerminal() attempts removeItem on project.create.v1
  h.setFailRemove(k => k.startsWith('project.create.v1:'))
  let ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run(runInput))
  // Receipt MUST already be persisted even though creator.clearTerminal() failed!
  const afterCreateCrash = ctrl.readState()!
  assert.equal(afterCreateCrash.createdProjectId, h.createdProjectId)
  assert.equal(afterCreateCrash.createdRevisionId, h.createdRevisionId)
  assert.equal(ctrl.canDiscardSaved(), false)
  assert.ok([...h.store.keys()].some(k => k.startsWith('project.create.v1:') && !k.includes(':terminal:')))
  ctrl.dispose()

  // Interrupt 2: recover creator cleanup (via commit_status, NOT create), then crash on importer.clearTerminal()
  h.setFailRemove(k => k.startsWith('project.character_import.v1:'))
  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run(runInput))
  assert.equal(h.countCalls('/api/v1/project/create'), 1)
  assert.equal([...h.store.keys()].some(k => k.startsWith('project.create.v1:') && !k.includes(':terminal:')), false)
  const afterImportCrash = ctrl.readState()!
  assert.equal(afterImportCrash.importedRevisionId, h.importedRevisionId)
  assert.ok([...h.store.keys()].some(k => k.startsWith('project.character_import.v1:') && !k.includes(`:${afterImportCrash.importCommitId}`)))
  ctrl.dispose()

  // Interrupt 3: recover importer cleanup, then crash on reviewer.clearTerminal()
  h.setFailRemove(k => k.startsWith('project.character_review.v1:'))
  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run(runInput))
  assert.equal(h.countCalls('/api/v1/project/create'), 1)
  assert.equal(h.countCalls('/api/v1/project/character_import'), 1)
  const afterReviewCrash = ctrl.readState()!
  assert.equal(afterReviewCrash.reviewedRevisionId, h.reviewedRevisionId)
  assert.ok([...h.store.keys()].some(k => k.startsWith('project.character_review.v1:') && !k.includes(`:${afterReviewCrash.reviewCommitId}`)))
  ctrl.dispose()

  // Interrupt 4: recover reviewer cleanup, then crash on editor.clearTerminal() AFTER boundDramaRevisionId is persisted!
  h.setFailRemove(k => k.startsWith('project.edit.v1:'))
  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run(runInput))
  assert.equal(h.countCalls('/api/v1/project/character_review'), 1)
  assert.equal(h.countCalls('/api/v1/project/edit'), 1)
  const afterBindCrash = ctrl.readState()!
  assert.equal(afterBindCrash.boundDramaRevisionId, h.boundDramaRevisionId)
  assert.ok([...h.store.keys()].some(k => k.startsWith('project.edit.v1:') && !k.includes(`:${afterBindCrash.bindCommitId}`)))
  ctrl.dispose()

  // Final resume: cleans up editor.pending via commit_status + clearTerminal() with ZERO duplicate writeback!
  h.setFailRemove(undefined)
  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  const outcome = await ctrl.run(runInput)
  assert.deepEqual(outcome, {
    kind: 'bound',
    projectId: h.createdProjectId,
    revisionId: h.reviewedRevisionId,
    dramaRevisionId: h.boundDramaRevisionId,
  })
  assert.equal(ctrl.readState(), undefined)
  assert.equal(h.countCalls('/api/v1/project/create'), 1)
  assert.equal(h.countCalls('/api/v1/project/character_import'), 1)
  assert.equal(h.countCalls('/api/v1/project/character_review'), 1)
  assert.equal(h.countCalls('/api/v1/project/edit'), 1)
  assert.equal([...h.store.keys()].some(k => k.startsWith('project.edit.v1:') && !k.includes(`:${afterBindCrash.bindCommitId}`)), false)
  ctrl.dispose()
})

test('bootstrap refuses to hijack or clear foreign user-scoped creator.pending() and preserves it byte-for-byte', async () => {
  const h = makeRecoveryHarness()
  // Foreign user-level create pending (e.g. from CreateProjectPage for a music project)
  const foreignCreator = createProjectCreator(h.sdk, h.storage)
  await foreignCreator.begin({ name: '其他音乐项目', category: 'music', entry_path: 'README.md', entry_text: '# Other' })
  foreignCreator.dispose()

  const createKey = [...h.store.keys()].find(k => k.startsWith('project.create.v1:'))!
  const beforeRaw = h.store.get(createKey)!
  const dramaSnap = await h.loadProject(h.dramaProjectId, h.dramaRevisionId)

  const ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  assert.match((await ctrl.inspectExternalConflict()) || '', /其他项目创建/)
  await assert.rejects(() => ctrl.run({
    dramaProject: dramaSnap.project,
    dramaName: '雨夜渡符',
    readDramaDoc: dramaSnap.document,
    characterName: '存量人物P1',
    sourceFileIds: [h.localFaceId],
    approveAndBind: false,
  }), /其他项目创建/)
  assert.equal(h.store.get(createKey), beforeRaw)
  assert.equal(h.calls.length, 0)
  assert.equal(ctrl.readState(), undefined)
  ctrl.dispose()
})

test('bootstrap refuses to hijack foreign importer.pending(), reviewer.pending(), and drama editor.pending() and preserves all of them', async () => {
  const h = makeRecoveryHarness()
  const dramaSnap = await h.loadProject(h.dramaProjectId, h.dramaRevisionId)
  const runInput = {
    dramaProject: dramaSnap.project,
    dramaName: '雨夜渡符',
    readDramaDoc: dramaSnap.document,
    characterName: '存量人物P1',
    sourceFileIds: [h.localFaceId],
    approveAndBind: true,
    approvalBasis: '确认初版身份参考合格。',
  }

  // Stop after Step 1 receipt by injecting foreign importer.pending() right after create succeeds
  h.setFailRemove(k => k.startsWith('project.create.v1:'))
  let ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run(runInput))
  ctrl.dispose()
  h.setFailRemove(undefined)

  // Seed a foreign importer.pending() on the created character project (wrong source_character_key & commit_id)
  const foreignImporter = createCharacterImporter(h.sdk, h.storage, h.createdProjectId)
  await foreignImporter.begin({
    expected_revision_id: h.createdRevisionId,
    source_project_id: h.dramaProjectId,
    source_revision_id: h.dramaRevisionId,
    source_character_key: 'assassin',
    source_file_ids: [h.localFaceId],
    character_name: '女刺客',
  })
  foreignImporter.dispose()
  const importKey = [...h.store.keys()].find(k => k.startsWith('project.character_import.v1:'))!
  const foreignImportRaw = h.store.get(importKey)!

  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run(runInput), /其他待确认导入/)
  assert.equal(h.store.get(importKey), foreignImportRaw)
  assert.equal(h.countCalls('/api/v1/project/character_import'), 0)
  ctrl.dispose()

  // Remove foreign import pending, advance through Step 2, then seed a foreign reviewer.pending()
  h.store.delete(importKey)
  h.setFailRemove(k => k.startsWith('project.character_import.v1:'))
  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run(runInput))
  ctrl.dispose()
  h.setFailRemove(undefined)

  const foreignReviewer = createCharacterReviewer(h.sdk, h.storage, h.createdProjectId)
  await foreignReviewer.begin({ expected_revision_id: h.importedRevisionId, file_ids: [h.targetPortraitId], basis_text: '另一个审定记录' })
  foreignReviewer.dispose()
  const reviewKey = [...h.store.keys()].find(k => k.startsWith('project.character_review.v1:'))!
  const foreignReviewRaw = h.store.get(reviewKey)!

  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run(runInput), /其他待确认审定/)
  assert.equal(h.store.get(reviewKey), foreignReviewRaw)
  assert.equal(h.countCalls('/api/v1/project/character_review'), 0)
  ctrl.dispose()

  // Remove foreign review pending, advance through Step 3a, then seed a foreign drama editor.pending() (editing another character 'assassin')
  h.store.delete(reviewKey)
  h.setFailRemove(k => k.startsWith('project.character_review.v1:'))
  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run(runInput))
  ctrl.dispose()
  h.setFailRemove(undefined)

  const otherCharText = patchDramaCharacterSource(h.baseDramaRaw, 'assassin', {
    project_id: id(888), revision_id: id(889), reference_file_ids: [id(890)],
  })
  const foreignEditor = createProjectEditor(h.sdk, h.storage, h.dramaProjectId)
  await foreignEditor.begin(h.dramaRevisionId, contentChanges(dramaSnap.project, otherCharText))
  foreignEditor.dispose()
  const editKey = [...h.store.keys()].find(k => k.startsWith('project.edit.v1:'))!
  const foreignEditRaw = h.store.get(editKey)!

  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  assert.match((await ctrl.inspectExternalConflict()) || '', /其他待确认编辑/)
  await assert.rejects(() => ctrl.run(runInput), /其他待确认编辑/)
  assert.equal(h.store.get(editKey), foreignEditRaw)
  assert.equal(h.countCalls('/api/v1/project/edit'), 0)
  ctrl.dispose()

  // Once the foreign edit is resolved externally, Step 3b finishes without repeating Steps 1-3a!
  h.store.delete(editKey)
  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  const outcome = await ctrl.run(runInput)
  assert.equal(outcome.kind, 'bound')
  assert.equal(h.countCalls('/api/v1/project/create'), 1)
  assert.equal(h.countCalls('/api/v1/project/character_import'), 1)
  assert.equal(h.countCalls('/api/v1/project/character_review'), 1)
  assert.equal(h.countCalls('/api/v1/project/edit'), 1)
  ctrl.dispose()
})

test('bootstrap retryBindAfterConflict clears only owned conflicted edit and re-binds on latest drama revision', async () => {
  const h = makeRecoveryHarness()
  const dramaSnap = await h.loadProject(h.dramaProjectId, h.dramaRevisionId)
  h.setNextEditFail({ status: 409, code: 'REVISION_CONFLICT' })

  let ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  await assert.rejects(() => ctrl.run({
    dramaProject: dramaSnap.project,
    dramaName: '雨夜渡符',
    readDramaDoc: dramaSnap.document,
    characterName: '存量人物P1',
    sourceFileIds: [h.localFaceId],
    approveAndBind: true,
    approvalBasis: '确认审定通过。',
  }), /项目已更新/)
  const firstBindCommit = ctrl.readState()!.bindCommitId!
  ctrl.dispose()

  // Simulate another user updating drama head to a newer revision
  const latestDramaRev = id(250)
  h.setCurrentDramaHead(latestDramaRev, h.baseDramaRaw)

  ctrl = createCharacterBootstrapController(h.sdk, h.storage, { dramaProjectId: h.dramaProjectId, characterKey: 'p1', loadProject: h.loadProject })
  const outcome = await ctrl.retryBindAfterConflict()
  assert.equal(outcome.kind, 'bound')
  const editCalls = h.calls.filter(c => c.path === '/api/v1/project/edit')
  assert.equal(editCalls.length, 2)
  assert.equal(editCalls[0].body.commit_id, firstBindCommit)
  assert.notEqual(editCalls[1].body.commit_id, firstBindCommit)
  assert.equal(editCalls[1].body.expected_revision_id, latestDramaRev)
  ctrl.dispose()
})

test('picker and assign controllers isolate foreign edits, preserve them intact, keep fixed commit_id across tabs, and prevent duplicate writeback', async () => {
  const h = makeRecoveryHarness()
  const dramaSnap = await h.loadProject(h.dramaProjectId, h.dramaRevisionId)
  const sourceA = { project_id: id(500), revision_id: id(501), reference_file_ids: [id(502)] }
  const sourceB = { project_id: id(600), revision_id: id(601), reference_file_ids: [id(602)] }

  // 1. Foreign drama rename pending blocks BOTH picker and assign and is preserved byte-for-byte
  const foreignRename = createProjectEditor(h.sdk, h.storage, h.dramaProjectId)
  await foreignRename.begin(h.dramaRevisionId, { set_metadata: { name: '新短剧名' } })
  foreignRename.dispose()
  const editKey = [...h.store.keys()].find(k => k.startsWith('project.edit.v1:'))!
  const foreignRenameRaw = h.store.get(editKey)!

  const picker = createDramaCharacterEditController(h.sdk, h.storage, {
    scope: 'picker', dramaProjectId: h.dramaProjectId, characterKey: 'assassin', loadProject: h.loadProject,
  })
  assert.equal((await picker.inspect()).status, 'foreign')
  await assert.rejects(() => picker.save({ dramaSnapshot: dramaSnap, characterKey: 'assassin', source: sourceA }), /其他未确认/)
  await assert.rejects(() => picker.clearOwnedConflict(), /其他未确认/)
  assert.equal(h.store.get(editKey), foreignRenameRaw)
  assert.equal(h.calls.length, 0)
  picker.dispose()

  const assign = createDramaCharacterEditController(h.sdk, h.storage, {
    scope: 'assign', dramaProjectId: h.dramaProjectId, sourceProjectId: sourceA.project_id, sourceRevisionId: sourceA.revision_id, loadProject: h.loadProject,
  })
  assert.equal((await assign.inspect()).status, 'foreign')
  await assert.rejects(() => assign.save({ dramaSnapshot: dramaSnap, characterKey: 'assassin', source: sourceA }), /其他未确认/)
  await assert.rejects(() => assign.clearOwnedConflict(), /其他未确认/)
  assert.equal(h.store.get(editKey), foreignRenameRaw)
  assert.equal(h.calls.length, 0)
  assign.dispose()

  // 2. Clear rename; start an assign from sourceA -> verify picker(assassin), picker(p1), and assign(sourceB) all see 'foreign' and preserve sourceA's pending!
  h.store.delete(editKey)
  h.setNextEditFail({ status: 503, code: 'DEPENDENCY_UNAVAILABLE' })

  const assignTab1 = createDramaCharacterEditController(h.sdk, h.storage, {
    scope: 'assign', dramaProjectId: h.dramaProjectId, sourceProjectId: sourceA.project_id, sourceRevisionId: sourceA.revision_id, loadProject: h.loadProject,
  })
  await assert.rejects(() => assignTab1.save({ dramaSnapshot: dramaSnap, characterKey: 'assassin', source: sourceA }), /未确认/)
  const firstCommitId = h.calls.find(c => c.path === '/api/v1/project/edit')!.body.commit_id
  const ownedEditRaw = h.store.get(editKey)!

  // Cross-scope & cross-source isolation checks
  const otherPicker = createDramaCharacterEditController(h.sdk, h.storage, {
    scope: 'picker', dramaProjectId: h.dramaProjectId, characterKey: 'assassin', loadProject: h.loadProject,
  })
  assert.equal((await otherPicker.inspect()).status, 'foreign')
  otherPicker.dispose()

  const otherAssign = createDramaCharacterEditController(h.sdk, h.storage, {
    scope: 'assign', dramaProjectId: h.dramaProjectId, sourceProjectId: sourceB.project_id, sourceRevisionId: sourceB.revision_id, loadProject: h.loadProject,
  })
  assert.equal((await otherAssign.inspect()).status, 'foreign')
  otherAssign.dispose()
  assert.equal(h.store.get(editKey), ownedEditRaw)

  // readOwnedAssignDramaIntent finds the pending assign for sourceA -> dramaProjectId
  assert.equal(readOwnedAssignDramaIntent(h.sdk, h.storage, sourceA.project_id, sourceA.revision_id, h.dramaProjectId)?.characterKey, 'assassin')
  assert.equal(readOwnedAssignDramaIntent(h.sdk, h.storage, sourceB.project_id, sourceB.revision_id, h.dramaProjectId), undefined)

  // 3. Second tab opens assign for sourceA -> sees 'owned', retries with EXACT same commit_id, then crashes on editor.clearTerminal() AFTER receipt persisted!
  h.setFailRemove(k => k.startsWith('project.edit.v1:'))
  const assignTab2 = createDramaCharacterEditController(h.sdk, h.storage, {
    scope: 'assign', dramaProjectId: h.dramaProjectId, sourceProjectId: sourceA.project_id, sourceRevisionId: sourceA.revision_id, loadProject: h.loadProject,
  })
  const insp2 = await assignTab2.inspect()
  assert.equal(insp2.status, 'owned')
  assert.equal(insp2.intent?.characterKey, 'assassin')
  assert.equal(insp2.intent?.commitId, firstCommitId)
  await assert.rejects(() => assignTab2.recover())
  const editCallsAfterCommit = h.calls.filter(c => c.path === '/api/v1/project/edit')
  assert.equal(editCallsAfterCommit.length, 2)
  assert.equal(editCallsAfterCommit[1].body.commit_id, firstCommitId)

  // 4. Third tab recovers cleanup with ZERO duplicate /edit calls!
  h.setFailRemove(undefined)
  const assignTab3 = createDramaCharacterEditController(h.sdk, h.storage, {
    scope: 'assign', dramaProjectId: h.dramaProjectId, sourceProjectId: sourceA.project_id, sourceRevisionId: sourceA.revision_id, loadProject: h.loadProject,
  })
  const insp3 = await assignTab3.inspect()
  assert.equal(insp3.status, 'owned')
  assert.equal(insp3.state, 'committed')
  const finalRes = await assignTab3.recover()
  assert.equal(finalRes.state, 'committed')
  assert.equal(finalRes.revision, h.boundDramaRevisionId)
  assert.equal(finalRes.characterKey, 'assassin')
  assert.equal(h.countCalls('/api/v1/project/edit'), 2) // NO 3rd edit call!
  assert.equal(h.store.get(editKey), undefined)
  assert.equal(readOwnedAssignDramaIntent(h.sdk, h.storage, sourceA.project_id, sourceA.revision_id, h.dramaProjectId), undefined)

  assignTab1.dispose()
  assignTab2.dispose()
  assignTab3.dispose()
})

test('live cross-tab foreign edit detected before picker writes intent or touches foreign record', async () => {
  const h = makeRecoveryHarness()
  const dramaSnap = await h.loadProject(h.dramaProjectId, h.dramaRevisionId)
  const sourceA = { project_id: id(500), revision_id: id(501), reference_file_ids: [id(502)] }

  // Tab A opens picker when no pending exists
  const pickerTabA = createDramaCharacterEditController(h.sdk, h.storage, {
    scope: 'picker', dramaProjectId: h.dramaProjectId, characterKey: 'assassin', loadProject: h.loadProject,
  })
  assert.equal((await pickerTabA.inspect()).status, 'none')

  // While Tab A is open, Tab B starts a foreign rename edit on the same drama
  const tabBEditor = createProjectEditor(h.sdk, h.storage, h.dramaProjectId)
  await tabBEditor.begin(h.dramaRevisionId, { set_metadata: { name: '并行重命名' } })
  tabBEditor.dispose()
  const editKey = [...h.store.keys()].find(k => k.startsWith('project.edit.v1:'))!
  const tabBRaw = h.store.get(editKey)!

  // Tab A attempts to save -> must detect foreign edit live and preserve Tab B's pending without creating a picker intent!
  await assert.rejects(() => pickerTabA.save({ dramaSnapshot: dramaSnap, characterKey: 'assassin', source: sourceA }), /其他未确认/)
  assert.equal(h.store.get(editKey), tabBRaw)
  assert.equal([...h.store.keys()].some(k => k.startsWith('project.drama-character-edit-intent.v1:')), false)
  assert.equal(h.calls.length, 0)
  pickerTabA.dispose()
})

test('CharacterReviewController isolates foreign reviewer.pending, reuses fixed commit_id across tabs, and recovers cleanup without duplicate review', async () => {
  const h = makeRecoveryHarness()
  h.makeCharRev(h.importedRevisionId, { imported: true })
  const charSnap = await h.loadProject(h.createdProjectId, h.importedRevisionId)

  // Foreign reviewer.pending (e.g. left by DramaCharacterBootstrapDialog)
  const foreignReviewer = createCharacterReviewer(h.sdk, h.storage, h.createdProjectId)
  await foreignReviewer.begin({ expected_revision_id: h.importedRevisionId, file_ids: [h.targetPortraitId], basis_text: '建项流程内置审定' })
  foreignReviewer.dispose()
  const reviewKey = [...h.store.keys()].find(k => k.startsWith('project.character_review.v1:'))!
  const foreignReviewRaw = h.store.get(reviewKey)!

  const reviewCtrl1 = createCharacterReviewController(h.sdk, h.storage, {
    projectId: h.createdProjectId, expectedRevisionId: h.importedRevisionId, loadProject: h.loadProject,
  })
  assert.equal((await reviewCtrl1.inspect()).status, 'foreign')
  await assert.rejects(() => reviewCtrl1.submit({ project: charSnap.project, fileIds: [h.targetPortraitId], basisText: '独立补录审定' }), /其他未确认/)
  await assert.rejects(() => reviewCtrl1.clearOwnedFailed(), /其他未确认/)
  assert.equal(h.store.get(reviewKey), foreignReviewRaw)
  assert.equal(h.calls.length, 0)
  reviewCtrl1.dispose()

  // Clear foreign pending; test owned review with 503 retry + crash before clearTerminal()
  h.store.delete(reviewKey)
  h.setNextReviewFail({ status: 503, code: 'DEPENDENCY_UNAVAILABLE' })
  const reviewTab1 = createCharacterReviewController(h.sdk, h.storage, {
    projectId: h.createdProjectId, expectedRevisionId: h.importedRevisionId, loadProject: h.loadProject,
  })
  await assert.rejects(() => reviewTab1.submit({ project: charSnap.project, fileIds: [h.targetPortraitId], basisText: '人工核验五官合格' }), /暂未确认/)
  const firstCommitId = h.calls.find(c => c.path === '/api/v1/project/character_review')!.body.commit_id
  reviewTab1.dispose()

  // Tab 2 recovers with exact same commit_id, verifies readback, persists receipt, then crashes on clearTerminal()
  h.setFailRemove(k => k.startsWith('project.character_review.v1:'))
  const reviewTab2 = createCharacterReviewController(h.sdk, h.storage, {
    projectId: h.createdProjectId, expectedRevisionId: h.importedRevisionId, loadProject: h.loadProject,
  })
  assert.equal((await reviewTab2.inspect()).status, 'owned')
  await assert.rejects(() => reviewTab2.recover())
  const reviewCalls = h.calls.filter(c => c.path === '/api/v1/project/character_review')
  assert.equal(reviewCalls.length, 2)
  assert.equal(reviewCalls[1].body.commit_id, firstCommitId)
  reviewTab2.dispose()

  // Tab 3 finishes cleanup via commit_status with ZERO extra character_review calls!
  h.setFailRemove(undefined)
  const reviewTab3 = createCharacterReviewController(h.sdk, h.storage, {
    projectId: h.createdProjectId, expectedRevisionId: h.importedRevisionId, loadProject: h.loadProject,
  })
  const insp3 = await reviewTab3.inspect()
  assert.equal(insp3.status, 'owned')
  assert.equal(insp3.state, 'committed')
  const finalReview = await reviewTab3.recover()
  assert.equal(finalReview.state, 'committed')
  assert.equal(finalReview.revision, h.reviewedRevisionId)
  assert.equal(h.countCalls('/api/v1/project/character_review'), 2)
  assert.equal(h.store.get(reviewKey), undefined)
  reviewTab3.dispose()
})

test('verifyDramaCharacterEditPayload rejects metadata edits, other-character edits, tampered body, and extra global mutations', async () => {
  const h = makeRecoveryHarness()
  const dramaSnap = await h.loadProject(h.dramaProjectId, h.dramaRevisionId)
  const sourceA = { project_id: id(500), revision_id: id(501), reference_file_ids: [id(502)] }
  const goodText = patchDramaCharacterSource(h.baseDramaRaw, 'assassin', sourceA)
  const goodReq = {
    project_id: h.dramaProjectId,
    expected_revision_id: h.dramaRevisionId,
    commit_id: id(700),
    changes: contentChanges(dramaSnap.project, goodText),
  }
  const goodRecord = { request: goodReq, requestHash: await editHash(goodReq) }

  // Valid match passes
  const verified = await verifyDramaCharacterEditPayload(goodRecord, {
    dramaProjectId: h.dramaProjectId,
    characterKey: 'assassin',
    expectedSource: sourceA,
    expectedRevisionId: h.dramaRevisionId,
    expectedCommitId: id(700),
    expectedHash: goodRecord.requestHash,
    baseRawDoc: h.baseDramaRaw,
  })
  assert.deepEqual(verified, sourceA)

  // Wrong character key fails
  await assert.rejects(() => verifyDramaCharacterEditPayload(goodRecord, {
    dramaProjectId: h.dramaProjectId,
    characterKey: 'p1',
  }))

  // Extra global mutation fails when baseRawDoc is checked
  const mutatedDoc = JSON.parse(goodText)
  mutatedDoc.ai_short_drama.globals[1].name = '被偷偷改名'
  const mutatedReq = { ...goodReq, changes: contentChanges(dramaSnap.project, JSON.stringify(mutatedDoc)) }
  const mutatedRecord = { request: mutatedReq, requestHash: await editHash(mutatedReq) }
  await assert.rejects(() => verifyDramaCharacterEditPayload(mutatedRecord, {
    dramaProjectId: h.dramaProjectId,
    characterKey: 'assassin',
    expectedSource: sourceA,
    baseRawDoc: h.baseDramaRaw,
  }), /其他人物或无关字段/)

  // Tampered hash fails
  await assert.rejects(() => verifyDramaCharacterEditPayload({ ...goodRecord, requestHash: sha('f') }, {
    dramaProjectId: h.dramaProjectId,
    characterKey: 'assassin',
  }), /摘要校验失败/)
})
