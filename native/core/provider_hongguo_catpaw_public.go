package core

import (
 "context"
 _ "embed"
 "encoding/json"
 "errors"
)

//go:embed source_modules/hongguo_catpaw_public_v1.js
var hongguoCatPawPublicV1 string

// Native fetch and parseRouterData already obtained this official category
// page. Expose only a bounded projection of its public catalogue identifiers.
// No HTML evaluation, remote fetch initiated by JS, or access credentials.
func hongguoCatPawPublicPage(ctx context.Context,page map[string]any,rows []Drama)([]Drama,error){
 if len(page)==0||page["isSuccess"]==false{return nil,errors.New("紅果公開分類資料無效")}
 type row struct{ID string `json:"vod_id"`; Name string `json:"vod_name"`}
 // Keep the source's exact native string IDs, including values above
 // JavaScript's safe integer limit. Never transfer arbitrary router fields.
 list:=make([]row,0,len(rows))
 seen:=map[string]bool{}
 expected:=make([]Drama,0,len(rows))
 for _,item:=range rows{
  if item.ID==""||item.SourceID==""||hongguoExactID(item.SourceID)==""{return nil,errors.New("紅果公開劇集識別無效")}
  list=append(list,row{ID:item.ID,Name:item.Title})
  if !seen[item.ID]{seen[item.ID]=true;expected=append(expected,item)}
 }
 raw,err:=callReviewedCatPaw(ctx,hongguoCatPawPublicV1,"category",[]any{"",1,false,map[string]any{}},map[string]any{"catalog":list})
 if err!=nil{return nil,err}
 var response struct{List []row `json:"list"`}
 if json.Unmarshal([]byte(raw),&response)!=nil||len(response.List)!=len(expected){return nil,errors.New("紅果公開分類模組清單不符")}
 for i,item:=range response.List{
  if item.ID!=expected[i].ID||item.Name!=expected[i].Title{return nil,errors.New("紅果公開分類模組資料不符")}
 }
 return expected,ctx.Err()
}

// CatPaw-style play is a data-format adapter, not an authorization decision.
// Only the exact already approved native URL is accepted; the caller retains
// native metadata. Never forward a script-supplied header, URL or key.
func hongguoCatPawApprovedPlay(ctx context.Context,req hongguoPlaybackRequest,approved providerMedia,script string)error{
 if hongguoExactID(req.seriesID)==""||hongguoExactID(req.videoID)==""||approved.URL==""||len(approved.Variants)==0{return errors.New("尚無已驗證的公開影片")}
 raw,err:=callReviewedCatPaw(ctx,script,"play",[]any{"公開影片",req.videoID,[]string{}},map[string]any{"seriesId":req.seriesID,"videoId":req.videoID,"url":approved.URL})
 if err!=nil{return err}
 var response struct{
  Parse *int `json:"parse"`
  URL string `json:"url"`
  EpisodeID string `json:"episodeId"`
  SeriesID string `json:"seriesId"`
 }
 if json.Unmarshal([]byte(raw),&response)!=nil||response.Parse==nil||*response.Parse!=0||
 response.URL!=approved.URL||response.EpisodeID!=req.videoID||response.SeriesID!=req.seriesID{
  return errors.New("紅果 CatPaw 播放結果與已驗證的影片不符")
 }
 return ctx.Err()
}
