import assert from 'node:assert/strict'
import test from 'node:test'
import {dramaField, matchesPendingEdit, orderedDramaEdit, type DramaBody} from '../src/platform/drama-edit.ts'
import {previewChange} from '../src/platform/drama-rewrite.ts'
import type {AppSDK} from '../src/platform/types.ts'

const commit='01900000-0000-7000-8000-000000000001'
const key='lead'
const state='look_'+commit.replaceAll('-','')
const look={kind:'new_look',key} as const
const note={kind:'look_note',key,state} as const
const mark={kind:'state_mark',key,state,mark:'look_note'} as const
const text='短发'
test('look save recovery follows Go field order and rejects unrelated marks or ages',()=>{
  assert.equal(JSON.stringify(orderedDramaEdit({...mark,text})),JSON.stringify({kind:mark.kind,state,mark:mark.mark,key,text}))
  assert.equal(matchesPendingEdit(note,mark),true)
  assert.equal(matchesPendingEdit(mark,{...mark,state:'young'}),false)
  assert.equal(matchesPendingEdit(mark,{...mark,mark:'other'}),false)
  assert.equal(matchesPendingEdit(note,{...mark,key:'other'}),false)
  for (const bad of ['', ' 熊 ', '两行\n名称', '字'.repeat(121),'a\0b'])
    assert.throws(()=>orderedDramaEdit({...look,text:bad}))
  assert.throws(()=>orderedDramaEdit({...mark,mark:'',text}))
  assert.throws(()=>orderedDramaEdit({...look,state,text} as any))
})

test('readback requires the exact new state and the original mark, even with identical names',()=>{
  const current={key:state,name:'22岁',definition_refs:[],marks:[] as any[]}
  const body={globals:[{key,kind:'character',states:[current,{...current,key:'young',marks:[]}]}]} as unknown as DramaBody
  assert.equal(dramaField(body,look,commit),'22岁')
  assert.throws(()=>dramaField(body,look,commit.replace(/1$/,'2')))
  current.marks.push({key:'look_note',kind:'造型设定',part:'整体',side:'不区分',description:text})
  assert.throws(()=>dramaField(body,look,commit))
  assert.equal(dramaField(body,note),text)
  assert.equal(dramaField(body,mark),text)
  assert.throws(()=>dramaField(body,{...mark,state:'young'}))
  current.marks.push({...current.marks[0]})
  assert.throws(()=>dramaField(body,mark))
})

test('new look names and state changes cannot invoke free-form rewriting',async()=>{
  let calls=0
  const sdk={app:{request:async()=>{calls++}}} as unknown as AppSDK
  const preview=(target:typeof look|typeof note,instruction:string)=>previewChange(sdk,undefined,'draft','project','revision',
    {target,label:'形象',original:''},instruction,new AbortController().signal,true)
  assert.equal(await preview(look,'22岁'),'22岁')
  assert.equal(await preview(look,'改为：11岁'),'11岁')
  assert.equal(await preview(note,'改为：短发'),text)
  await assert.rejects(preview(note,'显得更年轻'),/直接编辑/)
  assert.equal(calls,0)
})
