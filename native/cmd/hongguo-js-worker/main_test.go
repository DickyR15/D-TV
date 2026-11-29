package main

import (
	"encoding/json"
	"testing"
)

func TestWorkerDataOnlyContract(t *testing.T) {
	input,_:=json.Marshal(request{Script:`async function resolveMedia(s,v,raw){return JSON.stringify({s,v,data:JSON.parse(raw)})}`,SeriesID:"7710822671759461438",VideoID:"7710822671759461439",Data:`{"ok":true}`})
	out,err:=evaluate(input)
	if err!=nil || !json.Valid([]byte(out)){t.Fatalf("worker result invalid: %v",err)}
	for _,script:=range []string{
		`function resolveMedia(){return fetch("https://example.test")}`,
		`function resolveMedia(){return require("fs")}`,
		`function resolveMedia(){return new Promise(()=>{})}`,
		`function resolveMedia(){return "invalid"}`,
	}{
		input,_:=json.Marshal(request{Script:script,Data:"{}"})
		if _,err:=evaluate(input);err==nil{t.Fatal("unsupported worker request accepted")}
	}
}
