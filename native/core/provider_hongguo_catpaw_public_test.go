package core

import (
 "context"
 "testing"
)

func TestHongguoCatPawPublicPageKeepsExactID(t *testing.T){
 rows:=[]Drama{{ID:"hongguo:7711774188112972825",SourceID:"7711774188112972825",Title:"測試",Cover:"https://example.test/cover.jpg"}}
 got,err:=hongguoCatPawPublicPage(context.Background(),map[string]any{"isSuccess":true},rows)
 if err!=nil||len(got)!=1||got[0].ID!=rows[0].ID||got[0].Cover!=rows[0].Cover{t.Fatalf("native catalogue changed: %v",err)}
 if _,err:=hongguoCatPawPublicPage(context.Background(),map[string]any{"isSuccess":false},rows);err==nil{t.Fatal("failed page accepted")}
}

func TestHongguoCatPawApprovedPlay(t *testing.T){
 req:=hongguoPlaybackRequest{seriesID:"7710822671759461438",videoID:"7710822671759461439"}
 approved,err:=hongguoPublicWebMediaFromPage(publicWebPlayerFixture,req.seriesID,req.videoID)
 if err!=nil{t.Fatal(err)}
 if err:=hongguoCatPawApprovedPlay(context.Background(),req,approved,hongguoCatPawPublicV1);err!=nil{t.Fatal(err)}
 for _,script:=range []string{
 `module.exports={play:()=>({parse:0,url:"https://example.test/other.mp4",episodeId:"7710822671759461439",seriesId:"7710822671759461438"})}`,
 `module.exports={play:()=>({parse:1})}`,
 }{
 if err:=hongguoCatPawApprovedPlay(context.Background(),req,approved,script);err==nil{t.Fatal("unapproved result accepted")}
 }
 if err:=hongguoCatPawApprovedPlay(context.Background(),req,providerMedia{},hongguoCatPawPublicV1);err==nil{t.Fatal("no approved media accepted")}
}
