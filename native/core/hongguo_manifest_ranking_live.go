package core

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "net/url"
 "strconv"
 "strings"
 "time"

 "github.com/dop251/goja"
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
  tag,text:="",""
  if n.Type==html.ElementNode{tag=n.Data}
  if n.Type==html.TextNode{text=n.Data;tag="#text"}
  if n.Type==html.DocumentNode{tag="#document"}
  attrs:=map[string]string{};for _,a:=range n.Attr{attrs[a.Key]=a.Val}
  children:=[]any{}
  for c:=n.FirstChild;c!=nil;c=c.NextSibling{row,e:=visit(c,depth+1);if e!=nil{return nil,e};children=append(children,row)}
  return map[string]any{"tag":tag,"text":text,"attrs":attrs,"children":children},nil
 }
 return visit(root,0)
}

// Run the pinned API 1 ranking parser against the exact public page already
// retrieved by native code. No JS-originated network traffic, cookies, keys,
// signing, device registration or playback functions are allowed.
func manifestRankingFromPublicBody(parent context.Context,script string,board rankingBoard,page int,body string)(result manifestV1RankPage,err error){
 if board.Source!=sourceHongguo||page<1||page>500||len(body)==0||len(body)>4<<20||len(script)==0||len(script)>512<<10{return result,errors.New("invalid ranking input")}
 address:=hongguoBaseURL+"/rank/"+board.path
 if page>1{address+="?page="+strconv.Itoa(page)}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 vm:=goja.New();vm.SetMaxCallStackSize(256)
 done:=make(chan struct{});stop:=context.AfterFunc(ctx,func(){defer close(done);vm.Interrupt(ctx.Err())})
 defer func(){if !stop(){<-done};if ctx.Err()!=nil{result,err=manifestV1RankPage{},ctx.Err()}}()
 host:=vm.NewObject()
 calls:=0
 members:=map[string]any{
  "source":sourceHongguo,
  "dramaId":func(id string)string{if hongguoExactID(id)==""{panic(vm.NewTypeError("invalid drama ID"))};return providerDramaID(sourceHongguo,id)},
  "hexDecode":func(raw string)goja.Value{
   if len(raw)>64<<10{panic(vm.NewTypeError("byte limit"))}
   b,e:=hex.DecodeString(raw);if e!=nil{panic(vm.NewTypeError("invalid hex"))}
   v,e:=vm.New(vm.Get("Uint8Array"),vm.ToValue(vm.NewArrayBuffer(b)));if e!=nil{panic(vm.NewTypeError("byte conversion failed"))};return v
  },
  "preserveIntegers":manifestRankingJSON,
  "parseUrl":func(raw string)map[string]any{
   u,e:=url.Parse(raw);if e!=nil{panic(vm.NewTypeError("invalid URL"))}
   return map[string]any{"scheme":u.Scheme,"host":u.Host,"hostname":u.Hostname(),"port":u.Port(),"path":u.Path,"query":u.RawQuery,"fragment":u.Fragment,"userInfo":u.User!=nil,"href":u.String()}
  },
  "parseHtml":func(raw string)map[string]any{v,e:=manifestRankingHTML(raw);if e!=nil{panic(vm.NewGoError(e))};return v},
  "fetchText":func(call goja.FunctionCall)goja.Value{
   calls++
   if calls!=1{panic(vm.NewTypeError("snapshot already consumed"))}
   o,ok:=call.Argument(0).(*goja.Object);if !ok{panic(vm.NewTypeError("request object required"))}
   for _,key:=range o.Keys(){if key!="url"&&key!="referer"&&key!="noCache"{panic(vm.NewTypeError("unsupported request field"))}}
   a:=o.Get("url");if a==nil||a.String()!=address{panic(vm.NewTypeError("ranking URL mismatch"))}
   return vm.ToValue(map[string]any{"body":body,"url":address,"status":200})
  },
 }
 for k,v:=range members{if e:=host.Set(k,v);e!=nil{return result,e}}
 if e:=vm.Set("host",host);e!=nil{return result,e}
 if _,e:=vm.RunString("var module={exports:{}};var exports=module.exports;");e!=nil{return result,e}
 if _,e:=vm.RunString(script);e!=nil{return result,errors.New("ranking module initialization failed")}
 if e:=vm.Set("__board",board.ID);e!=nil{return result,e}
 if e:=vm.Set("__page",page);e!=nil{return result,e}
 value,e:=vm.RunString(`(function(){const r=module.exports.rankingPage(__board,__page);if(!r||typeof r.then==="function")throw Error("synchronous result required");return JSON.stringify(r);})()`)
 if e!=nil||calls!=1{return result,errors.New("ranking module parse failed")}
 raw:=[]byte(value.String());if len(raw)>512<<10{return result,errors.New("ranking output limit")}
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
