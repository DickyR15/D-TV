package core

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCatPawOfflineHTMLHost(t *testing.T) {
	const script = `module.exports={home:async()=>{
		const root=html.parse('<main><article class="card"><h2>甲 &amp; <b>乙</b></h2><script>not visible</script><img alt="封面"></article><article class="card"><h2>丙</h2></article></main>');
		const rows=root.find("main article.card");
		return {count:rows.length,first:rows.first().find("h2").text(),second:rows[1].find("h2").text(),alt:rows.eq(0).find("img").attr("alt"),empty:rows.eq(9).text(),script:root.find("script").length,network:typeof fetch};
	}}`
	raw,err:=callReviewedCatPaw(context.Background(),script,"home",nil,nil)
	if err!=nil{t.Fatal(err)}
	var result struct{Count int;First,Second,Alt,Empty,Network string;Script int}
	if json.Unmarshal([]byte(raw),&result)!=nil||result.Count!=2||result.First!="甲 & 乙"||result.Second!="丙"||result.Alt!="封面"||result.Empty!=""||result.Script!=0||result.Network!="undefined"{t.Fatalf("HTML compatibility mismatch: %s",raw)}
	for _,bad:=range []string{
		`module.exports.home=()=>({value:html.parse("x".repeat(131073)).text()})`,
		`module.exports.home=()=>{for(let i=0;i<9;i++)html.parse("<p>test</p>");return {}}`,
	}{
		if _,err:=callReviewedCatPaw(context.Background(),bad,"home",nil,nil);err==nil{t.Fatal("HTML limit not enforced")}
	}
	if _,err:=callReviewedCatPaw(context.Background(),`module.exports.play=()=>({value:html.parse("<p>test</p>").text()})`,"play",nil,nil);err==nil{t.Fatal("HTML capability unexpectedly granted to playback")}
}
