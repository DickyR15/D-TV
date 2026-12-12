package catpawjson

import (
	"testing"

	"github.com/dop251/goja"
)

func TestOfflineLongIntegerJSON(t *testing.T) {
	vm := goja.New()
	if err := Install(vm); err != nil {
		t.Fatal(err)
	}
	for _, expr := range []string{
		`JSON.parse('{"id":7711774188112972825}').id === "7711774188112972825"`,
		`JSON.parse('[-123456789012345]')[0] === "-123456789012345"`,
		`JSON.parse('["7711774188112972825"]')[0] === "7711774188112972825"`,
		`JSON.parse('{"small":1234,"decimal":12.345678901234567,"exponent":123456789012345e-10}').small === 1234`,
		`JSON.parse('12.345678901234567') === 12.345678901234567`,
		`JSON.parse('123456789012345e-10') === 123456789012345e-10`,
		`JSON.parse('{"id":7711774188112972825}',(k,v)=>k==="id"?v+"!":v).id === "7711774188112972825!"`,
		`JSON.parse('{"nested":[123456789012345]}').nested[0] === "123456789012345"`,
	} {
		v, err := vm.RunString(expr)
		if err != nil || !v.ToBoolean() {
			t.Fatalf("long integer contract failed: %s (%v)", expr, err)
		}
	}
	for _, expr := range []string{
		`JSON.parse('{"id":0123456789012345}')`,
		`JSON.parse('{"id":123456789012345,}')`,
	} {
		if _, err := vm.RunString(expr); err == nil {
			t.Fatal("invalid original JSON accepted")
		}
	}
}

// Phase-6 regression: detail replies for 1000-episode series exceed the
// old 256 KiB JSON input cap and must still parse with long-integer
// preservation; the hard cap reports a stable code.
func TestLargeDetailJSONInput(t *testing.T) {
	vm := goja.New()
	if err := Install(vm); err != nil {
		t.Fatal(err)
	}
	v, err := vm.RunString(`(function(){
		const rows=[];
		for(let i=0;i<2000;i++)rows.push('{"id":7712098228769918014,"title":"episode-'+i+'","pad":"'+'x'.repeat(200)+'"}');
		const parsed=JSON.parse('{"list":['+rows.join(",")+']}');
		return parsed.list.length===2000 && parsed.list[0].id==="7712098228769918014";
	})()`)
	if err != nil || !v.ToBoolean() {
		t.Fatalf("large detail JSON failed: %v", err)
	}
	_, err = vm.RunString(`JSON.parse('{"id":7712098228769918014,"pad":"'+'x'.repeat(9000000)+'"}')`)
	if err == nil {
		t.Fatal("oversized JSON input accepted")
	}
}
