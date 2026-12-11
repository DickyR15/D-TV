package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"duanjuapp/native/jsworker"
)

// Verify the shared lifecycle contract for inert display-data operations.
// No real provider source, network capability, media or account data is used.
func TestCatPawOfflineRuntimeLifecycleParity(t *testing.T) {
	type invocation func(context.Context, string) (string, error)
	runtimes := []struct {
		name string
		call invocation
	}{
		{"reviewed-core", func(ctx context.Context, script string) (string, error) {
			return callReviewedCatPaw(ctx, script, "home", nil, nil)
		}},
		{"isolated-worker", func(ctx context.Context, script string) (string, error) {
			raw, err := json.Marshal(jsworker.Request{Script: script, Method: "home"})
			if err != nil {
				return "", err
			}
			return jsworker.Evaluate(ctx, raw, false)
		}},
	}
	const healthy = `module.exports.home=()=>({ready:true})`
	for _, runtime := range runtimes {
		t.Run(runtime.name, func(t *testing.T) {
			t.Run("pre-canceled", func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				got, err := runtime.call(ctx, healthy)
				if got != "" || !errors.Is(err, context.Canceled) {
					t.Fatalf("canceled invocation returned %q, %v", got, err)
				}
			})
			for _, tc := range []struct {
				name, script string
			}{
				{"script-initialization", `while(true){}`},
				{"async-init", `module.exports={init:async()=>{await Promise.resolve();while(true){}},home:()=>({})}`},
				{"async-method", `module.exports.home=async()=>{await Promise.resolve();while(true){}}`},
			} {
				t.Run(tc.name, func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
					defer cancel()
					got, err := runtime.call(ctx, tc.script)
					if got != "" || !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("deadline invocation returned %q, %v", got, err)
					}
					got, err = runtime.call(context.Background(), healthy)
					if err != nil || got != `{"ready":true}` {
						t.Fatalf("fresh runtime failed after interrupt: %q, %v", got, err)
					}
				})
			}
			t.Run("state-isolation", func(t *testing.T) {
				const write = `module.exports.home=()=>{window.dtvParityTransient=123;return {ready:true}}`
				const read = `module.exports.home=()=>({isolated:typeof globalThis.dtvParityTransient==="undefined",sameGlobal:window===globalThis})`
				if got, err := runtime.call(context.Background(), write); err != nil || got != `{"ready":true}` {
					t.Fatalf("state setup failed: %q, %v", got, err)
				}
				got, err := runtime.call(context.Background(), read)
				if err != nil || got != `{"isolated":true,"sameGlobal":true}` {
					t.Fatalf("global state leaked between invocations: %q, %v", got, err)
				}
			})
			t.Run("rejected-then-healthy", func(t *testing.T) {
				got, err := runtime.call(context.Background(), `module.exports.home=async()=>{throw Error("inert rejection")}`)
				if err == nil || got != "" {
					t.Fatalf("rejected result accepted: %q, %v", got, err)
				}
				got, err = runtime.call(context.Background(), healthy)
				if err != nil || got != `{"ready":true}` {
					t.Fatalf("fresh runtime failed after rejection: %q, %v", got, err)
				}
			})
		})
	}
}
