package core

import (
	"context"

	"duanjuapp/native/internal/catpawhtml"
	"github.com/dop251/goja"
)

func installCatPawOfflineHTML(ctx context.Context, vm *goja.Runtime) error {
	return catpawhtml.Install(ctx, vm)
}
