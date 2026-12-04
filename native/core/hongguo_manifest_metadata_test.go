package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type manifestV1FixtureTransport func(*http.Request) (*http.Response,error)
func (f manifestV1FixtureTransport) RoundTrip(r *http.Request)(*http.Response,error){return f(r)}

const manifestV1FixtureScript = `
function row(id){return {id:host.dramaId(id),source:host.source,sourceId:id,title:"Fixture"};}
module.exports={
 search(page,q){const r=host.fetch({url:"https://metadata.example.test/search",method:"GET"});return {items:[row(JSON.parse(r.body).id)],hasMore:false};},
 catalogPage(page,category){return {items:[row("1234567890123456789")],hasMore:false};},
 detail(id){return {drama:row(id),chapters:[{id:host.chapterId(id,"1234567890123456790"),videoUrl:"https://unverified.example.test/video",vip:false}]};},
 rankingPage(board,page){return {items:[{rank:1,drama:row("1234567890123456789")}],totalPages:1,hasMore:false};},
 resolveMedia(){throw Error("no authorized media");}
};
`

func TestManifestV1MetadataContract(t *testing.T) {
	const address="https://metadata.example.test/search"
	const id="1234567890123456789"
	h:=manifestV1MetadataHost{approved:map[string]bool{address:true},client:&http.Client{Transport:manifestV1FixtureTransport(func(r *http.Request)(*http.Response,error){
		if r.Method!="GET"||r.URL.String()!=address||r.Header.Get("Authorization")!=""||r.Header.Get("Cookie")!=""{t.Fatal("unexpected request")}
		return &http.Response{StatusCode:200,Header:http.Header{"Content-Type":[]string{"application/json"}},Body:io.NopCloser(strings.NewReader(`{"id":"1234567890123456789"}`))},nil
	})}}
	for _, method:=range []string{"search","catalogPage"}{
		raw,err:=h.invoke(context.Background(),manifestV1FixtureScript,method,1,"test")
		if err!=nil{t.Fatal(err)}
		page,err:=decodeManifestV1DramaPage(raw)
		if err!=nil||len(page.Items)!=1||page.Items[0].SourceID!=id||page.Items[0].EpisodesVerified{t.Fatalf("invalid page: %+v %v",page,err)}
	}
	raw,err:=h.invoke(context.Background(),manifestV1FixtureScript,"detail",id)
	if err!=nil{t.Fatal(err)}
	native:=[]Chapter{{ID:providerChapterID(sourceHongguo,id,"1234567890123456790"),Source:sourceHongguo,VIP:true}}
	detail,err:=decodeManifestV1Detail(raw,id,native)
	if err!=nil||len(detail.Chapters)!=1||!detail.Chapters[0].VIP||detail.Chapters[0].VideoURL!=""{t.Fatalf("native chapter boundary lost: %+v %v",detail,err)}
	raw,err=h.invoke(context.Background(),manifestV1FixtureScript,"rankingPage","hongguo-hot",1)
	if err!=nil{t.Fatal(err)}
	rank,err:=decodeManifestV1RankPage(raw)
	if err!=nil||len(rank.Items)!=1||rank.Items[0].Rank!=1{t.Fatalf("invalid ranking: %+v %v",rank,err)}
	if _,err=h.invoke(context.Background(),manifestV1FixtureScript,"resolveMedia",map[string]any{});err==nil{t.Fatal("playback unexpectedly enabled")}
}

func TestManifestV1MetadataRejectsUnapprovedTransportAndResults(t *testing.T){
	h:=manifestV1MetadataHost{}
	for _,source:=range []string{
		`module.exports.search=()=>host.fetch({url:"https://unapproved.example.test"})`,
		`module.exports.search=()=>host.fetch({url:"https://unapproved.example.test",method:"POST"})`,
		`module.exports.search=()=>host.fetch({url:"https://unapproved.example.test",headers:{Authorization:"test"}})`,
		`module.exports.search=()=>new Promise(()=>{})`,
		`module.exports.search=async()=>{throw Error("fixture rejected")}`,
		`module.exports.search=async()=>await host.fetch({url:"https://unapproved.example.test"})`,
		`module.exports.search=async()=>await host.fetch({url:"https://unapproved.example.test",headers:{Authorization:"test"}})`,
	}{
		if _,err:=h.invoke(context.Background(),source,"search",1,"test");err==nil{t.Fatal("unsupported call accepted")}
	}
	for _,raw:=range []string{`{"items":[{"id":"forged","source":"hongguo","sourceId":"1234567890123456789","title":"test"}]}`,`{}`}{
		if _,err:=decodeManifestV1DramaPage(json.RawMessage(raw));err==nil{t.Fatal("invalid output accepted")}
	}
}

func TestManifestV1MetadataSettledAsyncSearch(t *testing.T) {
	const address = "https://metadata.example.test/search"
	const id = "1234567890123456789"
	calls := 0
	h := manifestV1MetadataHost{
		approved: map[string]bool{address: true},
		client: &http.Client{Transport: manifestV1FixtureTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.String() != address || r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				t.Fatal("unapproved transport")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"1234567890123456789"}`))}, nil
		})},
	}
	const script = `module.exports.search=async function(page,q){
		const result=await Promise.resolve(host.fetch({url:"https://metadata.example.test/search"}));
		const id=JSON.parse(result.body).id;
		return {items:[{id:host.dramaId(id),source:host.source,sourceId:id,title:"Fixture"}],hasMore:false};
	}`
	raw, err := h.invoke(context.Background(), script, "search", 1, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	result, err := decodeManifestV1DramaPage(raw)
	if err != nil || len(result.Items) != 1 || result.Items[0].SourceID != id || result.Items[0].EpisodesVerified || calls != 1 {
		t.Fatalf("async metadata contract failed: %v %d", err, calls)
	}
	const forged = `module.exports.search=async()=>({items:[{id:"forged",source:"hongguo",sourceId:"1234567890123456789",title:"Fixture"}]})`
	raw, err = h.invoke(context.Background(), forged, "search", 1, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = decodeManifestV1DramaPage(raw); err == nil || calls != 1 {
		t.Fatal("async result bypassed metadata identity validation")
	}
}
