package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
	"zhiheng/internal/config"
)

// A health probe never contains a conversation, invokes a tool or consumes
// inference tokens. A 405 proves transport reachability only.
type Probe struct {
	State  string `json:"state"`
	Detail string `json:"detail"`
}

func connectionFailure(err error) Probe {
	var cert *tls.CertificateVerificationError
	var ca x509.UnknownAuthorityError
	var host x509.HostnameError
	var op net.Error
	switch {
	case errors.As(err, &cert) || errors.As(err, &ca) || errors.As(err, &host):
		return Probe{"down", "证书验证失败，请核对证书链、主机名和有效期"}
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &op) && op.Timeout():
		return Probe{"down", "连接超时，请核对内网路由和服务状态"}
	default:
		return Probe{"down", "连接失败，请检查内网域名、端口与服务状态"}
	}
}
func serviceProbe(ctx context.Context, method, url, key, header string, extras map[string]string) Probe {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, method, url, nil)
	if e != nil {
		return Probe{"down", "服务地址配置无效"}
	}
	if key != "" {
		if header == "Authorization" {
			key = "Bearer " + key
		}
		req.Header.Set(header, key)
	}
	for k, v := range extras {
		req.Header.Set(k, v)
	}
	resp, e := inner.Do(req)
	if e != nil {
		return connectionFailure(e)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		return Probe{"down", "服务拒绝鉴权，请核对内网服务凭据"}
	case 429:
		return Probe{"cooldown", "服务正在限流，稍后重新探测"}
	case 405, 501:
		if method == http.MethodHead {
			return Probe{"reachable", "服务可达，需另做模型或工具调用测试"}
		}
	case 404:
		return Probe{"down", "未找到服务接口，请核对协议和路径"}
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return Probe{"down", "已拒绝服务重定向，请使用固定内网端点"}
	}
	if resp.StatusCode >= 500 {
		return Probe{"down", "上游暂不可用，请检查服务运行日志"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Probe{"down", "服务拒绝请求，请核对协议和授权"}
	}
	return Probe{"reachable", "服务可达，尚未执行推理"}
}
func ProbeModel(ctx context.Context, p config.ModelService) Probe {
	m := Remote{Service: p, URL: p.Endpoint, Model: p.Name, Key: p.Key}
	h, extra := m.settings()
	if p.Discover {
		u := strings.TrimRight(p.Endpoint, "/") + "/models"
		if p.Protocol == "ollama" {
			u = strings.TrimRight(p.Endpoint, "/") + "/api/tags"
		}
		return serviceProbe(ctx, http.MethodGet, u, p.Key, h, extra)
	}
	req, e := m.request([]message{{Role: "system", Content: "OK"}, {Role: "user", Content: "OK"}}, 16, true, nil)
	if e != nil {
		return Probe{"down", "模型协议或参数配置无效"}
	}
	return serviceProbe(ctx, http.MethodHead, req.url, p.Key, h, extra)
}
func ProbeMCPTransport(ctx context.Context, p config.MCPService) Probe {
	return serviceProbe(ctx, http.MethodHead, p.Endpoint, p.Key, "Authorization", nil)
}
