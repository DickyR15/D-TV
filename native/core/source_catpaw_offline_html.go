package core

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// Pure, bounded HTML data projection. No DOM execution, URL fetching,
// cookies, filesystem, browser or media bridge.
type catPawHTMLNode struct {
	Tag string `json:"tag,omitempty"`
	Text string `json:"text,omitempty"`
	Attrs map[string]string `json:"attrs,omitempty"`
	Children []*catPawHTMLNode `json:"children,omitempty"`
}

func installCatPawOfflineHTML(ctx context.Context, vm *goja.Runtime) error {
	calls := 0
	total := 0
	if err := vm.Set("__dtvParseOfflineHTML",func(raw string) string {
		calls++
		total += len(raw)
		if calls > 8 || len(raw) > 128<<10 || total > 256<<10 || ctx.Err()!=nil {
			panic(vm.NewTypeError("HTML 解析超出限制"))
		}
		root, err := html.Parse(strings.NewReader(raw))
		if err != nil { panic(vm.NewTypeError("HTML 解析失敗")) }
		nodes := 0
		var project func(*html.Node,int) *catPawHTMLNode
		project = func(n *html.Node, depth int) *catPawHTMLNode {
			nodes++
			if nodes > 4096 || depth > 64 || ctx.Err()!=nil { panic(vm.NewTypeError("HTML 結構超出限制")) }
			if n.Type==html.TextNode { return &catPawHTMLNode{Text:n.Data} }
			if n.Type!=html.DocumentNode && n.Type!=html.ElementNode { return nil }
			if n.Data=="script" || n.Data=="style" || n.Data=="template" { return nil }
			out:= &catPawHTMLNode{Tag:n.Data}
			if n.Type==html.DocumentNode {out.Tag="root"}
			if len(n.Attr)>64 {panic(vm.NewTypeError("HTML 屬性超出限制"))}
			if len(n.Attr)>0 {
				out.Attrs=make(map[string]string,len(n.Attr))
				for _,a:=range n.Attr {out.Attrs[a.Key]=a.Val}
			}
			for c:=n.FirstChild;c!=nil;c=c.NextSibling {
				if item:=project(c,depth+1);item!=nil {out.Children=append(out.Children,item)}
			}
			return out
		}
		body,err:=json.Marshal(project(root,0))
		if err!=nil || len(body)>512<<10 {panic(vm.NewTypeError("HTML 解析結果超出限制"))}
		return string(body)
	});err!=nil{return err}
	_,err:=vm.RunString(`(function(){
 const parse=__dtvParseOfflineHTML;
 delete globalThis.__dtvParseOfflineHTML;
 const children=n=>n.children||[];
 const attrs=n=>n.attrs||{};
 function text(n){return n.tag?children(n).map(text).join(""):(n.text||"")}
 const clean=s=>s.replace(/\s+/g," ").trim();
 function matches(n,s){
  if(!n.tag||n.tag==="root")return false;
  const m=/^([a-zA-Z][\w-]*|\*)?(?:([.#])([\w-]+))?$/.exec(s);
  if(!m||!s)return false;
  if(m[1]&&m[1]!=="*"&&n.tag!==m[1].toLowerCase())return false;
  if(m[2]==="#")return attrs(n).id===m[3];
  if(m[2]===".")return (attrs(n).class||"").split(/\s+/).includes(m[3]);
  return true;
 }
 function find(roots,selector){
  if(typeof selector!=="string"||selector.length>256||!selector.trim())return [];
  const parts=selector.trim().split(/\s+/);
  if(parts.length>8)throw Error("selector too long");
  let list=roots;
  for(const part of parts){
   const found=new Set();
   function walk(n){for(const c of children(n)){if(matches(c,part))found.add(c);walk(c)}}
   for(const n of list)walk(n);
   list=Array.from(found);
  }
  return list;
 }
 function wrap(nodes){
  const result={
   length:nodes.length,
   text:()=>clean(nodes.map(text).join(" ")),
   attr:name=>nodes.length&&typeof name==="string"?(Object.prototype.hasOwnProperty.call(attrs(nodes[0]),name.toLowerCase())?attrs(nodes[0])[name.toLowerCase()]:""):"",
   find:selector=>wrap(find(nodes,selector)),
   eq:i=>wrap(Number.isInteger(i)&&i>=0&&i<nodes.length?[nodes[i]]:[]),
   first:()=>wrap(nodes.slice(0,1))
  };
  if(nodes.length===1){result.tag=nodes[0].tag;result.attrs=Object.assign(Object.create(null),attrs(nodes[0]));}
  for(let i=0;i<nodes.length;i++){
   const n=nodes[i];
   Object.defineProperty(result,i,{enumerable:true,get:()=>wrap([n])});
  }
  return result;
 }
 globalThis.html=Object.freeze({parse:raw=>wrap([JSON.parse(parse(String(raw||"")))])});
})();`)
	return err
}
