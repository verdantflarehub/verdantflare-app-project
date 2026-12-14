import { computed, ref } from 'vue'
import type { AppSDK } from './types.ts'
import { creationDestinations, chooseDestination, personalDestination } from './project-create.ts'

export function useCreationDestination(appSDK:AppSDK,active:()=>boolean,busy:()=>boolean) {
  const destinations=ref<ReturnType<typeof creationDestinations>>([])
  const destination=ref(''), checking=ref(false), groupWarning=ref('')
  const groupID=computed(()=>destination.value===personalDestination?'':destination.value)
  const permitted=computed(()=>!checking.value && destinations.value.some(c=>c.id===destination.value))
  let lookup:AbortController|undefined
  let withdrawn=false
  async function refreshDestinations(){
    if (!active()) return
    lookup?.abort()
    const check=lookup=new AbortController()
    checking.value=true
    groupWarning.value=''
    try {
      const res=await appSDK.app.request({method:'POST',path:'/api/v1/project/list',body:{include_creation_groups:true,limit:1}},{signal:check.signal})
      if (check.signal.aborted || !active()) return
      if (res.status!==200) throw Error()
      const options=creationDestinations(res.data)
      const selected=chooseDestination(options,destination.value)
      withdrawn=!!destination.value && !selected || !destination.value && withdrawn
      destinations.value=options
      destination.value=withdrawn?'':selected
      if (!options.length) groupWarning.value='当前没有可建项的组织。'
      else if (withdrawn) groupWarning.value='原归属的建项权限已变化，请重新选择。'
    } catch {
      if (!check.signal.aborted && active()) {
        destinations.value=[]
        groupWarning.value='暂时无法核对建项权限，请重新读取。'
      }
    } finally {
      if (lookup===check) checking.value=false
    }
  }
  function selectDestination(value:string){
    if (checking.value || busy() || !destinations.value.some(c=>c.id===value))return
    destination.value=value
    withdrawn=false
    groupWarning.value=''
  }
  function resetDestination(clear=true) {
    lookup?.abort()
    lookup=undefined
    checking.value=false
    groupWarning.value=''
    destinations.value=[]
    if (clear) {
      destination.value=''
      withdrawn=false
    }
  }
  return {destinations,destination,checking,groupWarning,groupID,permitted,refreshDestinations,selectDestination,resetDestination}
}
