// 內建紅果公開資料相容模組。網路與 HTML 解析由 Go 負責。
// 只使用本次原生端提供的已確認資料，不發送網路請求。
const meta={id:"hongguo",name:"紅果",version:"1.0.0",type:"video"};
async function init(ext){return true;}
async function category(tid,pg,filter,extend){
 const data=JSON.parse(dtvDataJSON);
 if(!Array.isArray(data.catalog))throw Error("公開分類資料無效");
 const seen=new Set();
 return {page:pg,list:data.catalog.filter(row=>{
  if(seen.has(row.vod_id))return false;
  seen.add(row.vod_id);return true;
 })};
}
async function play(flag,id,flags){
 const data=JSON.parse(dtvDataJSON);
 if(data.videoId!==id||typeof data.url!=="string"||!data.url)throw Error("尚無已驗證的公開影片");
 return {parse:0,url:data.url,episodeId:id,seriesId:data.seriesId};
}
var spider={meta,init,category,play};
module.exports=spider;
