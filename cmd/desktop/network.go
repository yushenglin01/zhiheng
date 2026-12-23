package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
	"zhiheng/internal/netpolicy"
)

func validOrigin(input string) bool { return netpolicy.Origin(input, true) }

func private(ctx context.Context, origin string) error {
	if !validOrigin(origin) {
		return errors.New("平台地址格式无效")
	}
	u, _ := url.Parse(origin)
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if e != nil || len(ips) == 0 {
		return errors.New("无法解析平台地址，请检查内网 DNS")
	}
	for _, ip := range ips {
		if !netpolicy.Allowed(ip) {
			return errors.New("平台地址含有非内网地址，已停止启动")
		}
	}
	return nil
}
func check(ctx context.Context, origin string) error {
	if e := private(ctx, origin); e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "GET", origin+"/readyz", nil)
	if e != nil {
		return e
	}
	res, e := netpolicy.Client(8 * time.Second).Do(req)
	if e != nil {
		return fmt.Errorf("检查服务失败 %w", e)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1024))
	if res.StatusCode != 200 {
		return fmt.Errorf("服务未就绪，HTTP %d", res.StatusCode)
	}
	return nil
}
