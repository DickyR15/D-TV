package core

import (
 "context"
 "testing"
)

func TestCatPawRuntimeProbe(t *testing.T) {
 got,err:=catPawRuntimeProbe(context.Background())
 if err!=nil {t.Fatal(err)}
 methods,ok:=got["methods"].([]string)
 if !ok||len(methods)!=12||got["network"]!=false||got["externalExecution"]!=false||got["mediaPlayback"]!=false {t.Fatalf("unexpected probe: %v",got)}
}
