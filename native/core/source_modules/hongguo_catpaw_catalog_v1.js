// D-TV reviewed CatPaw-style public catalogue adapter.
// Native code supplies already validated catalogue entries; no network access.
const meta = {id:"hongguo",name:"紅果",version:"1.0.0",type:"video"};
async function init(ext) {return true;}
async function home(filter) {
 return {class:[{type_id:"real-drama",type_name:"真人劇"},
 {type_id:"comic-drama",type_name:"漫劇"},{type_id:"ai-drama",type_name:"AI 劇"}],filters:{}};
}
async function category(tid,pg,filter,extend) {
 const data = JSON.parse(dtvDataJSON);
 const seen = new Set();
 return {page:pg,list:data.filter(row=>{
   if(seen.has(row.vod_id))return false;
   seen.add(row.vod_id);return true;
 })};
}
var spider={meta,init,home,category};
module.exports=spider;
