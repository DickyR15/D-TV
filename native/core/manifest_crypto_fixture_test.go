package core

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"testing"

	"github.com/dop251/goja"
)

// This standalone fixture demonstrates standard primitives on synthetic data.
// It is compiled only for tests; it is not installed in a provider VM and
// never receives a module, network transport, session or platform credential.
func installManifestCryptoFixtureHost(vm *goja.Runtime, host *goja.Object) error {
	const limit = 128 << 10
	bytesOf := func(value goja.Value) []byte {
		b, ok := value.Export().([]byte)
		if !ok || len(b) > limit {
			panic(vm.NewTypeError("bounded Uint8Array required"))
		}
		return b
	}
	array := func(b []byte) goja.Value {
		v, err := vm.New(vm.Get("Uint8Array"), vm.ToValue(vm.NewArrayBuffer(b)))
		if err != nil {
			panic(vm.NewTypeError("byte conversion failed"))
		}
		return v
	}
	cbc := func(decrypt bool) func(goja.Value, goja.Value, goja.Value) goja.Value {
		return func(k, i, data goja.Value) goja.Value {
			key, iv, input := bytesOf(k), bytesOf(i), bytesOf(data)
			block, err := aes.NewCipher(key)
			if err != nil || len(iv) != aes.BlockSize || len(input) == 0 || len(input)%aes.BlockSize != 0 {
				panic(vm.NewTypeError("invalid AES-CBC fixture input"))
			}
			out := make([]byte, len(input))
			if decrypt {
				cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, input)
			} else {
				cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, input)
			}
			return array(out)
		}
	}
	for name, fn := range map[string]any{
		"md5": func(v goja.Value) goja.Value {
			sum := md5.Sum(bytesOf(v))
			return array(sum[:])
		},
		"sha256": func(v goja.Value) goja.Value {
			sum := sha256.Sum256(bytesOf(v))
			return array(sum[:])
		},
		"sha512": func(v goja.Value) goja.Value {
			sum := sha512.Sum512(bytesOf(v))
			return array(sum[:])
		},
		"randomBytes": func(n int64) goja.Value {
			if n < 1 || n > 4096 {
				panic(vm.NewTypeError("random byte count out of range"))
			}
			out := make([]byte, int(n))
			if _, err := rand.Read(out); err != nil {
				panic(vm.NewTypeError("random source unavailable"))
			}
			return array(out)
		},
		"aesCbcEncrypt": cbc(false),
		"aesCbcDecrypt": cbc(true),
	} {
		if err := host.Set(name, fn); err != nil {
			return err
		}
	}
	return nil
}

func TestManifestCryptoFixtureKnownVectors(t *testing.T) {
	vm := goja.New()
	host := vm.NewObject()
	if err := vm.Set("host", host); err != nil {
		t.Fatal(err)
	}
	if err := installManifestCryptoFixtureHost(vm, host); err != nil {
		t.Fatal(err)
	}
	// NIST SP 800-38A CBC-AES128 single-block vector (no padding).
	const script = `(function(){
		const hex = b => Array.from(b, v => v.toString(16).padStart(2,"0")).join("");
		const bytes = s => new Uint8Array(s.match(/../g).map(v=>parseInt(v,16)));
		const abc = new Uint8Array([97,98,99]);
		const key = bytes("2b7e151628aed2a6abf7158809cf4f3c");
		const iv = bytes("000102030405060708090a0b0c0d0e0f");
		const plain = bytes("6bc1bee22e409f96e93d7e117393172a");
		const encrypted = host.aesCbcEncrypt(key,iv,plain);
		return hex(host.md5(abc))==="900150983cd24fb0d6963f7d28e17f72" &&
			hex(host.sha256(abc))==="ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" &&
			hex(host.sha512(abc))==="ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f" &&
			hex(encrypted)==="7649abac8119b246cee98e9b12e9197d" &&
			hex(host.aesCbcDecrypt(key,iv,encrypted))===hex(plain) &&
			host.randomBytes(32) instanceof Uint8Array &&
			host.randomBytes(32).length===32;
	})()`
	value, err := vm.RunString(script)
	if err != nil || !value.ToBoolean() {
		t.Fatalf("standard crypto fixture mismatch: %v", err)
	}
	for _, bad := range []string{
		`host.sha256("not an array")`,
		`host.sha512(new Uint8Array(131073))`,
		`host.randomBytes(0)`,
		`host.randomBytes(4097)`,
		`host.aesCbcEncrypt(new Uint8Array(15),new Uint8Array(16),new Uint8Array(16))`,
		`host.aesCbcDecrypt(new Uint8Array(16),new Uint8Array(16),new Uint8Array(17))`,
	} {
		if _, err := vm.RunString(bad); err == nil {
			t.Fatal("invalid standard crypto fixture input accepted")
		}
	}
}

func TestManifestCryptoFixtureNotGrantedToProvider(t *testing.T) {
	r, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	value, err := r.vm.RunString(`["md5","sha256","sha512","randomBytes","aesCbcEncrypt","aesCbcDecrypt","fetch","finishMedia"].every(name=>typeof host[name]==="undefined")`)
	if err != nil || !value.ToBoolean() {
		t.Fatal("standalone fixture capability leaked into provider runtime")
	}
}
