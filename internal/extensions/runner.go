package extensions

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/sdk/plugin"
)

var processSlots = make(chan struct{}, 3)
var errProtocol = core.Fail(502, "扩展服务协议或返回内容不符合约定")
var errProcess = core.Fail(502, "扩展进程不可用，请检查版本、模块摘要和内网配置")

type pipe struct {
	lines *bufio.Scanner
	enc   *json.Encoder
	close func()
}

func newPipe(in io.Reader, out io.Writer, close func()) *pipe {
	lines := bufio.NewScanner(io.LimitReader(in, 2<<20))
	lines.Buffer(make([]byte, 16<<10), 512<<10)
	return &pipe{lines, json.NewEncoder(&boundedWriter{dst: out, left: 2 << 20}), close}
}
func connect(ctx context.Context, c config.Extension) (*pipe, error) {
	// A native ACP service may reside in a separate administrator-controlled
	// sandbox. Only dedicated, pre-mounted sockets are reachable from this path.
	if c.Socket != "" {
		if !extensionName.MatchString(c.Socket) || c.Protocol != "acp" {
			return nil, core.Denied
		}
		conn, e := new(net.Dialer).DialContext(ctx, "unix", "/run/zhiheng/acp/"+c.Socket+".sock")
		if e != nil {
			return nil, errProcess
		}
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
		p := newPipe(conn, conn, func() { stop(); _ = conn.Close() })
		if !p.lines.Scan() || p.lines.Text() != "zhiheng.acp.v1 "+c.Digest {
			p.close()
			return nil, errProcess
		}
		return p, nil
	}
	bin, e := os.Executable()
	if e != nil {
		return nil, errProcess
	}
	child, stop := context.WithCancel(ctx)
	cmd := exec.CommandContext(child, bin, "extension-stdio", c.Module, c.Digest)
	cmd.Dir = "/"
	cmd.WaitDelay = time.Second
	cmd.Env = []string{"GOMAXPROCS=1", "GOMEMLIMIT=128MiB"}
	cmd.Stderr = io.Discard
	stdin, e := cmd.StdinPipe()
	if e != nil {
		stop()
		return nil, errProcess
	}
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		_ = stdin.Close()
		stop()
		return nil, errProcess
	}
	if e = cmd.Start(); e != nil {
		stop()
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, errProcess
	}
	return newPipe(stdout, stdin, func() { _ = stdin.Close(); stop(); _ = cmd.Wait() }), nil
}

func Run(ctx context.Context, c config.Extension, in plugin.Request, probe bool, delta func(string) error) (plugin.Result, error) {
	var result plugin.Result
	select {
	case processSlots <- struct{}{}:
		defer func() { <-processSlots }()
	default:
		return result, core.Fail(429, "扩展任务繁忙，请稍后再试")
	}
	seconds := c.Timeout
	if seconds < 1 || seconds > 45 {
		seconds = 30
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	link, err := connect(ctx, c)
	if err == nil {
		defer link.close()
		result, err = invoke(ctx, link, c, in, probe, delta)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return plugin.Result{}, core.Fail(504, "扩展处理超时，已停止本次任务")
	}
	if ctx.Err() != nil {
		return plugin.Result{}, ctx.Err()
	}
	if err != nil {
		return plugin.Result{}, err
	}
	if !probe && (strings.TrimSpace(result.Text) == "" || utf8.RuneCountInString(result.Text) > 16000 || !textOnly(result.Text)) {
		return plugin.Result{}, errProtocol
	}
	return result, nil
}
func invoke(ctx context.Context, p *pipe, c config.Extension, in plugin.Request, probe bool, delta func(string) error) (plugin.Result, error) {
	var out plugin.Result
	w := newWorkspace(Options{Files: in.Files, Writable: in.Writable}, c)
	if c.Protocol == "acp" {
		return runACP(ctx, p, w, in, probe, delta)
	}
	if c.Protocol != "plugin" {
		return out, core.Denied
	}
	var info plugin.Info
	if e := p.call(ctx, 1, "initialize", obj{"protocol": plugin.Protocol}, &info, nil); e != nil {
		return out, e
	}
	if info.Protocol != plugin.Protocol || info.Version != c.Version || info.Name != c.Module {
		return out, core.Fail(409, "插件声明与登记的模块名或版本不一致")
	}
	if probe {
		return out, nil
	}
	if e := p.call(ctx, 2, "plugin/run", in, &out, nil); e != nil {
		return out, e
	}
	for _, f := range out.Files {
		if _, dup := w.edits[f.Path]; dup || !w.save(f.Path, f.Content) {
			return plugin.Result{}, errProtocol
		}
	}
	out.Files = w.output()
	return out, nil
}

type obj = map[string]any
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

func (p *pipe) call(ctx context.Context, id int, method string, params any, target any, event func(rpcMessage) error) error {
	if e := p.enc.Encode(obj{"jsonrpc": "2.0", "method": method, "params": params, "id": id}); e != nil {
		return errProcess
	}
	for i := 0; i < 4096 && p.lines.Scan(); i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		raw := p.lines.Bytes()
		var msg rpcMessage
		if !utf8.Valid(raw) || json.Unmarshal(raw, &msg) != nil || msg.JSONRPC != "2.0" {
			return errProtocol
		}
		if msg.Method != "" {
			if event == nil || len(msg.Result)+len(msg.Error) > 0 {
				return errProtocol
			}
			if e := event(msg); e != nil {
				return e
			}
			continue
		}
		if string(msg.ID) != core.JSON(id) || len(msg.Error) != 0 || len(msg.Result) == 0 || string(msg.Result) == "null" || json.Unmarshal(msg.Result, target) != nil {
			return errProtocol
		}
		return nil
	}
	return errProcess
}
