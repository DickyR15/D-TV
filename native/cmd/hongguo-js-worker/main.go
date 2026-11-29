// DTV-JSWorker: a one-request, data-only JavaScript subprocess.
// No network, filesystem, process, credential or native signing APIs are bound.
package main

import (
	"context"
	"duanjuapp/native/jsworker"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"time"

	"github.com/dop251/goja"
)

const inputLimit=1<<20
const scriptLimit=512<<10
const resultLimit=256<<10

type request struct {
	Script string `json:"script"`
	SeriesID string `json:"seriesId"`
	VideoID string `json:"videoId"`
	Data string `json:"data"`
}

func evaluate(input []byte) (string,error) {
	var req request
	dec:=json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	if len(input)==0 || len(input)>inputLimit || dec.Decode(&req)!=nil || dec.Decode(new(any))!=io.EOF ||
		len(req.Script)==0 || len(req.Script)>scriptLimit || len(req.Data)>resultLimit ||
		!json.Valid([]byte(req.Data)) || len(req.SeriesID)>64 || len(req.VideoID)>64 {
		return "",errors.New("invalid worker request")
	}
	vm:=goja.New()
	vm.SetMaxCallStackSize(256)
	timer:=time.AfterFunc(2*time.Second,func(){vm.Interrupt("execution timeout")})
	defer timer.Stop()
	if _,err:=vm.RunString(req.Script);err!=nil{return "",err}
	fn,ok:=goja.AssertFunction(vm.Get("resolveMedia"))
	if !ok{return "",errors.New("missing resolveMedia")}
	value,err:=fn(goja.Undefined(),vm.ToValue(req.SeriesID),vm.ToValue(req.VideoID),vm.ToValue(req.Data))
	if err!=nil{return "",err}
	if obj,ok:=value.(*goja.Object);ok && obj.ExportType()==reflect.TypeOf((*goja.Promise)(nil)) {
		p,ok:=obj.Export().(*goja.Promise)
		if !ok || p.State()!=goja.PromiseStateFulfilled{return "",errors.New("unresolved promise")}
		value=p.Result()
	}
	str,ok:=value.(goja.String)
	if !ok || str.Length()>resultLimit{return "",errors.New("invalid worker result")}
	result:=str.String()
	if len(result)>resultLimit || !json.Valid([]byte(result)){return "",errors.New("invalid worker JSON")}
	return result,nil
}

func main(){
	input,err:=io.ReadAll(io.LimitReader(os.Stdin,inputLimit+1))
	if err!=nil{os.Exit(1)}
	var envelope struct { Method string `json:"method"` }
	if json.Unmarshal(input,&envelope)!=nil {os.Exit(1)}
	var out string
	if envelope.Method!="" {out,err=jsworker.Evaluate(context.Background(),input,true)} else {out,err=evaluate(input)}
	if err!=nil{os.Exit(1)}
	if _,err:=io.WriteString(os.Stdout,out);err!=nil{os.Exit(1)}
}
