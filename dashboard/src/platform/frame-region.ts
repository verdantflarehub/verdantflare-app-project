export type FrameRegion = {width:number;height:number;x:number;y:number;w:number;h:number}
export type FramePoint = {x:number;y:number}

// Coordinates are relative to the actual rendered image, never the panel
// surrounding it. The right and bottom edges are exclusive.
export function frameRegion(width:number,height:number,a:FramePoint,b:FramePoint):FrameRegion|undefined {
  if(!Number.isSafeInteger(width)||!Number.isSafeInteger(height)||width<=0||height<=0||width*height>64*1024*1024)return
  const pixel=(v:number,size:number)=>Math.round(Math.max(0,Math.min(1,v))*size)
  const x=pixel(Math.min(a.x,b.x),width),y=pixel(Math.min(a.y,b.y),height)
  const w=pixel(Math.max(a.x,b.x),width)-x,h=pixel(Math.max(a.y,b.y),height)-y
  if(!w||!h||(w===width && h===height))return
  return {width,height,x,y,w,h}
}

export function readFrameRegion(value?:string):FrameRegion|undefined {
  if(!value)return
  try{
    const {width,height,x,y,w,h}=JSON.parse(value)
    if(![x,y,w,h].every(Number.isSafeInteger)||x<0||y<0||w<=0||h<=0||x+w>width||y+h>height)return
    return frameRegion(width,height,{x:x/width,y:y/height},{x:(x+w)/width,y:(y+h)/height})
  }catch{return}
}
