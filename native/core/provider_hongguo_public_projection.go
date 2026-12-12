package core

import (
 "context"
 "encoding/json"
 "errors"
)

// A fresh network fetch is performed by native code; expose only the
// already verified public playback fields, never the original page,
// cookies, protected media, device or signing data.
func (d *Downloader) hongguoPublicPageProjection(ctx context.Context,seriesID,videoID string)(map[string]any,error){
 approved,err:=d.verifyHongguoPublicWebEpisode(ctx,seriesID,videoID)
 if err!=nil{return nil,err}
 return hongguoPublicProjection(seriesID,videoID,approved)
}
func hongguoPublicProjection(seriesID,videoID string,approved providerMedia)(map[string]any,error){
 if hongguoExactID(seriesID)==""||hongguoExactID(videoID)==""||approved.URL==""||len(approved.Variants)==0{return nil,errors.New("公開影片資料無效")}
 info:=map[string]any{"main_url":approved.URL,"duration":approved.Duration.Seconds()}
 var backups []string
 for _,v:=range approved.Variants{if v.URL!=approved.URL{backups=append(backups,v.URL)}}
 info["backup_urls"]=backups
 page:=map[string]any{"series_id":seriesID,"vid":videoID,"video_player_info":info}
 raw,err:=json.Marshal(map[string]any{"loaderData":map[string]any{"player_page":page}})
 if err!=nil||len(raw)>30<<10{return nil,errors.New("公開影片資料超過上限")}
 return map[string]any{"url":"https://hongguoduanju.com/player/"+seriesID+"/"+videoID,"body":"<script>window._ROUTER_DATA="+string(raw)+";</script>"},nil
}
