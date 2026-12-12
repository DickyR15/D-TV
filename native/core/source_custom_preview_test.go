package core

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCustomSourcePreviewOffline(t *testing.T) {
	result, err := previewCustomSource(context.Background(), `module.exports={home:async()=>({format:"dtv-direct-v1",id:"fixture",version:"1",items:[{title:"Sample",url:"https://example.test/sample.mp4"}]})}`)
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := result["json"].(string)
	if !ok || !json.Valid([]byte(raw)) {
		t.Fatalf("invalid output: %v", result)
	}
	for _, script := range []string{
		`module.exports={home:()=>fetch("https://example.test")}`,
		`module.exports={home:()=>require("fs")}`,
		`module.exports={home:()=>new Promise(()=>{})}`,
	} {
		if _, err := previewCustomSource(context.Background(), script); err == nil {
			t.Fatal("unexpected host capability or pending promise")
		}
	}
}
