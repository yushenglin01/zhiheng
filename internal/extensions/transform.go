// Package extensions executes operator-approved, pure text transformations.
// Modules cannot import WASI, access files or start processes.
package extensions

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

var ErrModule = errors.New("invalid text transformation")
var slots = make(chan struct{}, 3)

func Digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Transform uses memory[0:len(input)] as input. transform(ptr,len) returns
// the length of UTF-8 output at offset 0. A fresh VM is used for every call.
func Transform(ctx context.Context, code []byte, digest, input string, checkOnly bool) (string, error) {
	if len(code) == 0 || len(code) > 96<<10 || Digest(code) != digest || len(input) > 16<<10 || !utf8.ValidString(input) {
		return "", ErrModule
	}
	ctx, stop := context.WithTimeout(ctx, 350*time.Millisecond)
	defer stop()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	r := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigInterpreter().WithMemoryLimitPages(128).WithCloseOnContextDone(true))
	defer r.Close(context.Background())
	c, e := r.CompileModule(ctx, code)
	if e != nil || len(c.ImportedFunctions()) != 0 || len(c.ImportedMemories()) != 0 {
		return "", ErrModule
	}
	f := c.ExportedFunctions()["transform"]
	if f == nil || !bytes.Equal(f.ParamTypes(), []byte{api.ValueTypeI32, api.ValueTypeI32}) || !bytes.Equal(f.ResultTypes(), []byte{api.ValueTypeI32}) || c.ExportedMemories()["memory"] == nil {
		return "", ErrModule
	}
	if checkOnly {
		return "", nil
	}
	m, e := r.InstantiateModule(ctx, c, wazero.NewModuleConfig().WithStartFunctions())
	if e != nil {
		return "", ErrModule
	}
	mem := m.ExportedMemory("memory")
	if !mem.Write(0, []byte(input)) {
		return "", ErrModule
	}
	out, err := m.ExportedFunction("transform").Call(ctx, 0, uint64(len(input)))
	if err != nil || len(out) != 1 || out[0] == 0 || out[0] > 16<<10 {
		return "", ErrModule
	}
	content, ok := mem.Read(0, uint32(out[0]))
	if !ok || !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
		return "", ErrModule
	}
	return string(content), nil
}
