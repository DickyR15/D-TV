package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatPawLocalStateHostRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	state := &localPluginState{path:path}
	const script = `module.exports.home=async()=>{
		const initial=dtvPluginState.page||0;
		const saved=dtvWritePluginState(JSON.stringify({page:initial+1,theme:"dark"}));
		return {initial,saved,now:dtvReadPluginState().page};
	}`
	for i, want := range []string{
		`{"initial":0,"saved":true,"now":1}`,
		`{"initial":1,"saved":true,"now":2}`,
	} {
		got, err := callReviewedCatPawWithLocalState(context.Background(),script,"home",nil,nil,state)
		if err != nil || got != want {
			t.Fatalf("state round trip %d: %s %v",i,got,err)
		}
		state = &localPluginState{path:path}
	}
}

func TestCatPawLocalStateHostKeepsOfflineBoundary(t *testing.T) {
	state := &localPluginState{path:filepath.Join(t.TempDir(),"preferences.json")}
	const probe = `module.exports.home=()=>({read:typeof dtvReadPluginState,write:typeof dtvWritePluginState,initial:typeof dtvPluginState,fetch:typeof fetch,require:typeof require})`
	got,err:=callReviewedCatPaw(context.Background(),probe,"home",nil,nil)
	if err!=nil||got!=`{"read":"undefined","write":"undefined","initial":"undefined","fetch":"undefined","require":"undefined"}`{
		t.Fatal("default runtime gained capabilities",got,err)
	}
	got,err=callReviewedCatPawWithLocalState(context.Background(),probe,"home",nil,nil,state)
	if err!=nil||got!=`{"read":"function","write":"function","initial":"object","fetch":"undefined","require":"undefined"}`{
		t.Fatal("offline state host capability mismatch",got,err)
	}
	for _,method:=range []string{"play","player","__reviewExports"}{
		if _,err:=callReviewedCatPawWithLocalState(context.Background(),probe,method,nil,nil,state);err==nil{
			t.Fatal("state capability used outside offline metadata")
		}
	}
	if _,err:=callReviewedCatPawWithCapabilities(context.Background(),probe,"home",nil,nil,&manifestHTTPHost{},state);err==nil{
		t.Fatal("state and network capabilities combined")
	}
}

func TestCatPawLocalStateHostRejectsInvalidWrites(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"preferences.json")
	state:=&localPluginState{path:path}
	if err:=state.save([]byte(`{"page":7}`));err!=nil{t.Fatal(err)}
	const script=`module.exports.home=()=>{
		let rejected=0;
		for(const raw of ["[]","null","{}",JSON.stringify({v:"x".repeat(16384)})]){
			try{
				if(raw==="{}")dtvWritePluginState(raw,"unexpected");
				else dtvWritePluginState(raw);
			}catch(e){rejected++}
		}
		return {rejected,page:dtvReadPluginState().page};
	}`
	got,err:=callReviewedCatPawWithLocalState(context.Background(),script,"home",nil,nil,state)
	if err!=nil||got!=`{"rejected":4,"page":7}`{t.Fatal("invalid state was accepted",got,err)}
	const budget=`module.exports.home=()=>{
		let denied=false;
		for(let i=0;i<5;i++){try{dtvWritePluginState(JSON.stringify({page:i}))}catch(e){denied=true}}
		return {denied,page:dtvReadPluginState().page};
	}`
	got,err=callReviewedCatPawWithLocalState(context.Background(),budget,"home",nil,nil,state)
	if err!=nil||got!=`{"denied":true,"page":3}`{t.Fatal("state write limit failed",got,err)}
	if err:=os.WriteFile(path,[]byte("private-invalid-state"),0600);err!=nil{t.Fatal(err)}
	got,err=callReviewedCatPawWithLocalState(context.Background(),script,"home",nil,nil,state)
	if err==nil||got!=""||strings.Contains(err.Error(),"private-invalid-state"){t.Fatal("corrupt state not rejected safely",err)}
}
