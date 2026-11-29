package core

import (
 "context"
 _ "embed"
 "encoding/json"
 "errors"
)

//go:embed source_modules/hongguo_catpaw_catalog_v1.js
var hongguoCatPawCatalogV1 string

// Keep the native Drama objects, exact IDs, covers and all original metadata.
// The adapter may remove duplicate IDs only; it cannot invent or drop works.
func hongguoCatPawCatalog(ctx context.Context, rows []Drama, script string)([]Drama,error){
 type item struct{
  ID string `json:"vod_id"`
  Name string `json:"vod_name"`
 }
 input:=make([]item,0,len(rows))
 expected:=make([]Drama,0,len(rows))
 seen:=map[string]bool{}
 for _,row:=range rows {
  if row.ID=="" {return nil,errors.New("紅果劇集識別無效")}
  input=append(input,item{ID:row.ID,Name:row.Title})
  if !seen[row.ID] {seen[row.ID]=true;expected=append(expected,row)}
 }
 raw,err:=callReviewedCatPaw(ctx,script,"category",[]any{"",1,false,map[string]any{}},input)
 if err!=nil{return nil,err}
 var result struct {List []item `json:"list"`}
 if json.Unmarshal([]byte(raw),&result)!=nil||len(result.List)!=len(expected) {
  return nil,errors.New("紅果模組清單不相符")
 }
 for i,row:=range result.List {
  if row.ID!=expected[i].ID||row.Name!=expected[i].Title{return nil,errors.New("紅果模組修改原始劇集資料")}
 }
 return expected,ctx.Err()
}
