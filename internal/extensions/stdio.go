package extensions

import (
	"context"
	"errors"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
	"io"
	"os"
	"regexp"
	"time"
)

// Stdio runs in the dedicated command mode before any service credentials
// are loaded. No host paths, environment, process spawning or sockets are
// granted to the guest. Only the two bounded JSON-RPC pipes are connected.
var extensionName = regexp.MustCompile("^[a-z][a-z0-9_]{1,40}$")

func Stdio(name, digest string) error {
	if !extensionName.MatchString(name) || len(digest) != 64 {
		return ErrModule
	}
	file, e := os.Open("/opt/zhiheng/tools/" + name + ".wasm")
	if e != nil {
		return ErrModule
	}
	defer file.Close()
	data, e := io.ReadAll(io.LimitReader(file, (16<<20)+1))
	if e != nil || len(data) > 16<<20 || Digest(data) != digest {
		return ErrModule
	}
	return RunStdio(data, os.Stdin, os.Stdout)
}

type boundedWriter struct {
	dst  io.Writer
	left int
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if len(p) > w.left {
		return 0, io.ErrShortWrite
	}
	n, e := w.dst.Write(p)
	w.left -= n
	return n, e
}
func RunStdio(data []byte, in io.Reader, out io.Writer) error {
	ctx, stop := context.WithTimeout(context.Background(), 48*time.Second)
	defer stop()
	r := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithCloseOnContextDone(true).WithMemoryLimitPages(1024))
	defer r.Close(context.Background())
	if _, e := wasi_snapshot_preview1.Instantiate(ctx, r); e != nil {
		return e
	}
	guest := wazero.NewModuleConfig().WithArgs("intranet-tool").WithStdin(io.LimitReader(in, 2<<20)).WithStdout(&boundedWriter{dst: out, left: 2 << 20}).WithStderr(io.Discard)
	_, e := r.InstantiateWithConfig(ctx, data, guest)
	var exit *sys.ExitError
	if errors.As(e, &exit) && exit.ExitCode() == 0 {
		return nil
	}
	return e
}
