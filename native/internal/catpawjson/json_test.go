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
