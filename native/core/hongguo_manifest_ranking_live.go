package core

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "strconv"
 "strings"

 "golang.org/x/net/html"
)

type manifestRankingScriptKey struct{}

func manifestRankingScript(ctx context.Context, script string) context.Context {
 if len(script)==0 || len(script)>512<<10{return ctx}
 sum:=sha256.Sum256([]byte(script))
 if hex.EncodeToString(sum[:])!=manifestHongguoDigest{return ctx}
 return context.WithValue(ctx,manifestRankingScriptKey{},script)
}

// Preserve integers exceeding the ECMAScript safe range, without modifying
// strings or inventing an identity. The result is still ordinary JSON.
func manifestRankingJSON(raw string) string {
 if len(raw)>4<<20{return ""}
 decoder:=json.NewDecoder(strings.NewReader(raw))
 decoder.UseNumber()
 var value any
 if !json.Valid([]byte(raw)) || decoder.Decode(&value)!=nil{return raw}
 var convert func(any) any
 convert=func(v any)any{
  switch x:=v.(type){
  case json.Number:
   if !strings.ContainsAny(string(x),".eE"){
    if n,e:=strconv.ParseInt(string(x),10,64);e!=nil||n>9007199254740991||n< -9007199254740991{return string(x)}
   }
  case []any:for i,v:=range x{x[i]=convert(v)}
  case map[string]any:for k,v:=range x{x[k]=convert(v)}
  }
  return v
 }
 out,e:=json.Marshal(convert(value));if e!=nil{return raw};return string(out)
}

func manifestRankingHTML(raw string)(map[string]any,error){
 if len(raw)>4<<20{return nil,errors.New("HTML too large")}
 root,e:=html.Parse(strings.NewReader(raw));if e!=nil{return nil,e}
 count:=0
 var visit func(*html.Node,int)(map[string]any,error)
 visit=func(n *html.Node,depth int)(map[string]any,error){
  count++
  if count>50000||depth>128{return nil,errors.New("HTML tree limit")}
  // Match guoapp's jsHTMLNode JSON shape: absent fields stay absent.
  // In particular, the module's public ranking parser recognizes text
  // only when tag is undefined. Comments and doctypes are not children.
  row:=map[string]any{}
  if n.Type==html.TextNode{
   if n.Data!=""{row["text"]=n.Data}
   return row,nil
  }
  if n.Type==html.ElementNode{
   row["tag"]=n.Data
   if len(n.Attr)>0{
    attrs:=map[string]string{};for _,a:=range n.Attr{attrs[a.Key]=a.Val}
    row["attrs"]=attrs
   }
  }
  children:=[]any{}
  for c:=n.FirstChild;c!=nil;c=c.NextSibling{
   if c.Type!=html.TextNode&&c.Type!=html.ElementNode{continue}
   child,e:=visit(c,depth+1);if e!=nil{return nil,e};children=append(children,child)
  }
  if len(children)>0{row["children"]=children}
  return row,nil
 }
 return visit(root,0)
}

// Run the pinned API 1 ranking parser against the exact public page already
// retrieved by native code. No JS-originated network traffic, cookies, keys,
// signing, device registration or playback functions are allowed.
func manifestRankingFromPublicBody(parent context.Context,script string,board rankingBoard,page int,body string)(manifestV1RankPage,error){
 address:=manifestRankingAddress(board,page)
 read:=&manifestV1PublicRead{address:address,fetch:func(context.Context)(string,error){return body,nil}}
 return manifestRankingWithReader(parent,script,board,page,read)
}

func manifestRankingAddress(board rankingBoard,page int)string{
 address:=hongguoBaseURL+"/rank/"+board.path
 if page>1{address+="?page="+strconv.Itoa(page)}
 return address
}

// The JS fetchText call now drives the selected public metadata request.
// Native validation and fallback share the same body without another GET.
func manifestRankingWithReader(parent context.Context,script string,board rankingBoard,page int,read *manifestV1PublicRead)(result manifestV1RankPage,err error){
 if board.Source!=sourceHongguo||page<1||page>500||read==nil||read.address!=manifestRankingAddress(board,page)||len(script)==0||len(script)>512<<10{return result,errors.New("invalid ranking input")}
 runtime,e:=newManifestV1NetworkRuntime(parent)
 if e!=nil{return result,e}
 defer func(){if e:=runtime.close();e!=nil{result,err=manifestV1RankPage{},e}}()
 broker:=read.broker()
 if e:=broker.install(runtime);e!=nil{return result,e}
 if e:=runtime.load(script);e!=nil{return result,errors.New("ranking module initialization failed")}
 encoded,e:=json.Marshal([]any{board.ID,page});if e!=nil{return result,e}
 raw,e:=runtime.callProviderExport("rankingPage",encoded)
 if e!=nil||broker.calls!=1||!read.attempted||read.err!=nil{return result,errors.New("ranking module parse failed")}
 if len(raw)>512<<10{return result,errors.New("ranking output limit")}
 return decodeManifestV1RankPage(raw)
}

// Match native verified rows before exposing JS results. Native chapter
// metadata, covers and access flags stay authoritative; no extra request.
func manifestRankingReconcile(native rankingPage,js manifestV1RankPage)(rankingPage,error){
 if len(native.Items)!=len(js.Items)||native.HasMore!=js.HasMore||native.TotalPages!=0&&native.TotalPages!=js.TotalPages{return native,errors.New("ranking pagination mismatch")}
 rows:=make([]rankingItem,0,len(js.Items))
 for i,row:=range js.Items{
  expected:=native.Items[i]
  if row.Rank!=expected.Rank||row.Drama.ID!=expected.Drama.ID||row.Drama.Title!=expected.Drama.Title{return native,errors.New("ranking identity mismatch")}
  rows=append(rows,rankingItem{Rank:row.Rank,Drama:expected.Drama,Metric:expected.Metric})
 }
 native.Items=rows
 return native,nil
}
