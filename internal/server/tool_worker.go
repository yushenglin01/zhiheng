package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

// The platform never receives a Docker socket or a general-purpose HTTP
// transport. Only a paired worker can claim these short-lived requests.
// Jobs are delivered at most once, even on a lost response or a restart.
type toolWorker struct {
	key    []byte
	jobs   chan *actionJob
	active sync.Map
	mu     sync.Mutex
	seen   map[string]int64
}

type actionJob struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Args   any    `json:"args"`
	Until  int64  `json:"until"`
	result chan workerReply
}
type workerReply struct {
	ID    string          `json:"id"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

func newToolWorker(w config.ToolWorker) *toolWorker {
	key, e := hex.DecodeString(w.Key)
	if e != nil || len(key) != 32 {
		return nil
	}
	return &toolWorker{key: key, jobs: make(chan *actionJob), seen: make(map[string]int64)}
}

func (w *toolWorker) sign(op, nonce string, body []byte) string {
	mac := hmac.New(sha256.New, w.key)
	mac.Write([]byte(op + "\n" + nonce + "\n"))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func (w *toolWorker) authenticate(op, nonce, mac string, body []byte) bool {
	stamp, random, ok := strings.Cut(nonce, ".")
	now := time.Now().Unix()
	t, e := strconv.ParseInt(stamp, 10, 64)
	if !ok || e != nil || t < now-30 || t > now+30 || len(random) != 32 || !hmac.Equal([]byte(mac), []byte(w.sign(op, nonce, body))) {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, v := range w.seen {
		if v < now-30 {
			delete(w.seen, k)
		}
	}
	if _, used := w.seen[nonce]; used || len(w.seen) > 4096 {
		return false
	}
	w.seen[nonce] = t
	return true
}

func (w *toolWorker) handle(c *gin.Context) {
	op := c.Param("op")
	nonce := c.GetHeader("X-Worker-Nonce")
	body, e := io.ReadAll(c.Request.Body)
	if e != nil || !w.authenticate(op, nonce, c.GetHeader("X-Worker-Mac"), body) {
		c.Status(403)
		return
	}
	reply := func(data any) {
		b, _ := json.Marshal(data)
		c.Header("X-Worker-Mac", w.sign("reply/"+op, nonce, b))
		c.Data(200, "application/json", b)
	}
	switch op {
	case "claim":
		select {
		case <-c.Request.Context().Done():
			return
		case <-time.After(12 * time.Second):
			reply(nil)
		case job := <-w.jobs:
			if _, ok := w.active.Load(job.ID); ok {
				reply(job)
			} else {
				reply(nil)
			}
		}
	case "active", "result":
		var p workerReply
		if json.Unmarshal(body, &p) != nil || p.ID == "" {
			c.Status(400)
			return
		}
		item, ok := w.active.Load(p.ID)
		if op == "result" && ok {
			item, ok = w.active.LoadAndDelete(p.ID)
			if ok {
				item.(*actionJob).result <- p
			}
		}
		reply(ok)
	default:
		c.Status(404)
	}
}

func (w *toolWorker) call(ctx context.Context, kind string, args any, seconds int, dest any) error {
	if w == nil {
		return core.Fail(503, "管理员尚未配置工具执行器")
	}
	if seconds <= 0 || seconds > 45 {
		seconds = 35
	}
	ctx, stop := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer stop()
	deadline, _ := ctx.Deadline()
	job := &actionJob{ID: config.Random(20), Kind: kind, Args: args, Until: deadline.UnixMilli(), result: make(chan workerReply, 1)}
	w.active.Store(job.ID, job)
	defer w.active.Delete(job.ID)
	select {
	case w.jobs <- job:
	case <-ctx.Done():
		return core.Fail(504, "等待工具执行器超时")
	case <-time.After(4 * time.Second):
		return core.Fail(503, "工具执行器未连接或正在忙，请稍后重试")
	}
	select {
	case <-ctx.Done():
		return core.Fail(504, "工具已取消或执行超时")
	case r := <-job.result:
		if r.Error != "" && core.Text(r.Error, 360) {
			return core.Fail(502, r.Error)
		}
		if r.Error != "" || len(r.Data) == 0 || string(r.Data) == "null" || json.Unmarshal(r.Data, dest) != nil {
			return core.Fail(502, "工具返回格式无效")
		}
		return nil
	}
}

func (a *App) invokeTool(ctx context.Context, svc config.MCPService, q agent.ToolRequest) (agent.ToolResult, error) {
	return a.invokeForRun(ctx, svc, q, 0, nil)
}

func (a *App) invokeForRun(ctx context.Context, svc config.MCPService, q agent.ToolRequest, agentID int64, pending **labCommit) (agent.ToolResult, error) {
	ext := svc.Extension
	if !ext.IsAction() {
		return (agent.PrivateTools{Service: svc}).Invoke(ctx, q)
	}
	var result agent.ToolResult
	if a.spaceID != 0 || q.Name != "run" || !ext.Allows(q.User) {
		return result, core.Denied
	}
	if q.CheckOnly {
		var ok bool
		if e := a.toolWorker.call(ctx, "probe", obj{"kind": ext.Protocol}, 6, &ok); e != nil {
			return result, e
		}
		if !ok {
			return result, core.Fail(503, "执行环境尚未就绪")
		}
		return result, nil
	}
	if q.Assertion != "" || !q.User.Can(ext.Permission()) {
		return result, core.Denied
	}
	if e := ext.ValidateAction(q.Arguments); e != nil {
		return result, e
	}
	if ext.Workspace != nil && (agentID == 0 || pending == nil) {
		return result, core.Denied
	}
	input := q.Arguments
	var commit *labCommit
	if ext.Workspace != nil {
		var e error
		input, commit, e = labInput(a.DB.WithContext(ctx), q.User, agentID, ext, q.Arguments, false)
		if e != nil {
			return result, e
		}
	}
	var data struct {
		Files      map[string][]byte `json:"files"`
		Text       string            `json:"text"`
		Structured json.RawMessage   `json:"structured"`
	}
	if e := a.toolWorker.call(ctx, ext.Protocol, input, svc.Timeout, &data); e != nil {
		return result, e
	}
	if strings.TrimSpace(data.Text) == "" || strings.ContainsRune(data.Text, 0) || len(data.Text) > 48000 || len(data.Structured) > 64000 || strings.Contains(string(data.Structured), `\u0000`) {
		return result, core.Fail(502, "工具输出为空、包含无效字符或超出限制")
	}
	if commit != nil {
		if e := validProjectFiles(data.Files); e != nil {
			return result, e
		}
		commit.Files = data.Files
		*pending = commit
		data.Text += fmt.Sprintf("\n项目 %s 已保存为第 %d 版，共 %d 个文件。", commit.Project.Code, commit.Project.Revision+1, len(data.Files))
	} else if data.Files != nil {
		return result, core.Denied
	}
	return agent.ToolResult{Text: data.Text, Structured: data.Structured}, nil
}
