package core

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func publicVideoFixture(t *testing.T, body string) *html.Node {
	t.Helper()
	doc,err:=html.Parse(strings.NewReader(body))
	if err!=nil {t.Fatal(err)}
	return doc
}

func TestPublicVideoSourceRegistration(t *testing.T) {
	for _, source:=range []string{sourceFourKVM,sourceKKYS} {
		if !nativePrimarySource(source)||!nativeSourceAvailable(source)||!isHuangguoProviderSource(source){
			t.Fatalf("source not available: %s",source)
		}
		if !validNativeCategory(source,"1")||validNativeCategory(source,"../1"){
			t.Fatalf("category validation: %s",source)
		}
		if !nativeDramaAvailable(nativeDrama{ID:source+":123",Source:source}) {
			t.Fatalf("source identity not recognized: %s",source)
		}
	}
	if validNativeCategory(sourceFourKVM,"6")||!validNativeCategory(sourceKKYS,"6"){
		t.Fatal("short drama category must be specific to KKYS")
	}
}

func TestPublicVideoCatalogueFixtures(t *testing.T) {
	fourK:=publicVideoFixture(t,`<a href="/play/ch-M1"><img alt="測試電影" data-src="https://4kvm.staticimgjs.org/a.jpg"></a>
	<a href="/play/ch-M1"><h3>重複</h3></a><a href="/play/ch-episode" data-episode="1"><img alt="非目錄"></a>
	<a href="https://evil.test/play/ch-E"><img alt="外站"></a><a href="/filter?classify=1&amp;page=2">下一頁</a>`)
	items:=parsePublicVideoCards(sourceFourKVM,fourkvmBaseURL,"1",fourK)
	if len(items)!=1||items[0].ID!="fourkvm:ch-M1"||items[0].Title!="測試電影"||items[0].Cover==""{
		t.Fatalf("4K cards: %+v",items)
	}
	if !publicVideoHasMore(sourceFourKVM,fourkvmBaseURL,1,fourK){t.Fatal("missing next page")}
	kk:=publicVideoFixture(t,`<a class="v-item" href="/detail/123.html"><div class="v-item-title" style="display:none">假標題</div>
	<div class="v-item-title">測試影集</div><img data-original="https://www.kkys20.com/vod1/a.jpg"></a>
	<a class="search-result-item" href="/detail/234.html"><img alt="搜尋結果" data-original="/vod1/b.jpg"></a>
	<a class="v-item" href="/detail/123.html">重複</a>`)
	items=parsePublicVideoCards(sourceKKYS,kkysBaseURL,"2",kk)
	if len(items)!=2||items[0].Title!="測試影集"||items[1].ID!="kkys:234"{
		t.Fatalf("KKYS cards: %+v",items)
	}
}

func TestPublicVideoDetailFixtures(t *testing.T) {
	kk:=publicVideoFixture(t,`<h1>測試影集</h1>
	<a class="episode-item" href="/play/123-1-1.html">第1集</a>
	<a class="episode-item" href="/play/123-1-2.html">第2集</a>
	<a class="episode-item" href="/play/123-2-1.html">第1集</a>
	<a class="episode-item" href="/play/999-1-1.html">另一部作品</a>
	<a class="locked" href="/play/123-3-3.html">鎖定</a>`)
	drama,chapters,err:=parsePublicVideoDetail(sourceKKYS,"123",kkysBaseURL+"/detail/123.html",kk)
	if err!=nil||drama.ID!="kkys:123"||len(chapters)!=2||len(chapters[0].PlaybackVariants)!=1{
		t.Fatalf("KKYS detail: %+v %+v %v",drama,chapters,err)
	}
	if chapters[0].ID!="kkys:123:/play/123-1-1.html" {t.Fatal(chapters[0].ID)}
	four:=publicVideoFixture(t,`<h1>測試影片</h1><a dataid="11" data-episode="1" href="/play/ch-E1">1</a>
	<a href="/play/ch-E2" dataid="22" data-episode="2">2</a><a href="/play/ch-Other">其他影片</a>`)
	_,chapters,err=parsePublicVideoDetail(sourceFourKVM,"ch-M1",fourkvmBaseURL+"/play/ch-M1",four)
	if err!=nil||len(chapters)!=2||chapters[1].ID!="fourkvm:ch-M1:/play/ch-E2"{t.Fatalf("4K detail: %+v %v",chapters,err)}
}

func TestPublicVideoMediaOnlyPublicDirectURLs(t *testing.T) {
	base:=kkysBaseURL+"/play/123-1-1.html"
	ok:=publicVideoFixture(t,`<script>const playSource = { type:'application/x-mpegURL', src:"https://vres.jzxjlj.com/test.m3u8?exp=123" };</script>`)
	if got:=publicVideoMediaURL(sourceKKYS,base,ok);got!="https://vres.jzxjlj.com/test.m3u8?exp=123"{t.Fatal(got)}
	for _, body:=range []string{
		`<script>const token="https://vres.jzxjlj.com/hidden.m3u8";</script>`,
		`<script>const playSource = { src:"https://127.0.0.1/media.m3u8" };</script>`,
		`<script>const playSource = { src:"https://evil.test/test.m3u8" };</script>`,
		`<div class="app-only">僅供APP端觀看</div><video src="https://vres.jzxjlj.com/test.m3u8"></video>`,
		`<video class="locked" src="https://vres.jzxjlj.com/test.m3u8"></video>`,
	}{
		if got:=publicVideoMediaURL(sourceKKYS,base,publicVideoFixture(t,body));got!=""{t.Fatalf("unsafe/nonpublic media accepted: %s",got)}
	}
	if got:=publicVideoMediaURL(sourceFourKVM,fourkvmBaseURL,publicVideoFixture(t,`<video><source src="https://www.4kvm.net/sample.mp4"></video>`));got=="" {t.Fatal("direct video not found")}
	if got:=publicVideoURL(sourceKKYS,base,"https://www.kkys20.com.evil.test/play/123-1-1.html",false);got!=""{t.Fatal("unapproved host")}
}
