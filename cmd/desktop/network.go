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

func validOrigin(input string) bool {
	return netpolicy.Origin(input, true) || netpolicy.PublicOrigin(input)
}

func private(ctx context.Context, origin string) error {
	public, err := platformNetwork(ctx, origin)
	if public {
		return errors.New("更新地址必须使用内网")
	}
	return err
}

func platformNetwork(ctx context.Context, origin string) (bool, error) {
	if !validOrigin(origin) {
		return false, errors.New("平台地址格式无效")
	}
	u, _ := url.Parse(origin)
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if e != nil || len(ips) == 0 {
		return false, errors.New("无法解析平台地址，请检查 DNS")
	}
	public := netpolicy.PublicAddress(ips[0])
	permitted := netpolicy.Allowed
	if public {
		permitted = netpolicy.PublicAddress
	}
	for _, ip := range ips {
		if !permitted(ip) || u.Scheme == "http" && !ip.Unmap().IsLoopback() {
			return false, errors.New("平台地址解析结果不受支持")
		}
	}
	if public && !netpolicy.PublicOrigin(origin) {
		return false, errors.New("请使用完整的 HTTPS 平台域名或公网 IP")
	}
	return public, nil
}
func check(ctx context.Context, origin string) error {
	public, e := platformNetwork(ctx, origin)
	if e != nil {
		return e
	}
	if public {
		_, e = probeAt(ctx, origin, true)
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
