// Command desktopfeed prepares the signed release.json on a release host.
// The signing key is never included in an update or client policy.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"

	"zhiheng/internal/config"
	"zhiheng/internal/desktoprelease"
)

func sign(keyFile, binary string, out, notice io.Writer) error {
	return signFor(keyFile, binary, "linux/amd64", out, notice)
}

func signFor(keyFile, binary, target string, out, notice io.Writer) error {
	st, e := os.Lstat(keyFile)
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 8192 {
		return errors.New("请指定仅签发人可读的 Ed25519 PKCS#8 文件")
	}
	key, e := os.ReadFile(keyFile)
	if e != nil {
		return e
	}
	block, rest := pem.Decode(key)
	if block == nil || block.Type != "PRIVATE KEY" || len(rest) != 0 {
		return errors.New("需要 PKCS#8 PEM 文件")
	}
	value, e := x509.ParsePKCS8PrivateKey(block.Bytes)
	k, ok := value.(ed25519.PrivateKey)
	if e != nil || !ok {
		return errors.New("签名需要 Ed25519")
	}
	file, e := os.Open(binary)
	if e != nil {
		return e
	}
	defer file.Close()
	limit := int64(64 << 20)
	if target == "linux/amd64" {
		info, e := buildinfo.Read(file)
		if e != nil || info.Path != "zhiheng/cmd/desktop" {
			return errors.New("需要知衡桌面可执行文件")
		}
		attrs := map[string]string{}
		for _, v := range info.Settings {
			attrs[v.Key] = v.Value
		}
		if attrs["GOARCH"] != "amd64" || attrs["GOOS"] != "linux" {
			return errors.New("仅支持 Linux amd64")
		}

	} else {
		limit = desktoprelease.MaxSize
		st, e = file.Stat()
		if e != nil || !st.Mode().IsRegular() || !desktoprelease.Valid(target, file, st.Size()) {
			return errors.New("请核对安装包格式与目标系统")
		}
	}
	h := sha256.New()
	size, e := io.Copy(h, io.LimitReader(file, limit+1))
	if e != nil || size < 1 || size > limit {
		return errors.New("请检查客户端大小")
	}
	code := fmt.Sprintf("%x", h.Sum(nil))
	data := fmt.Sprintf("zhiheng.intranet.desktop/v1\n%s\n%s\n%d\n%s\n", target, config.Version, size, code)
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(k, []byte(data)))
	fmt.Fprintln(notice, "目标", target, "版本", config.Version, "publicKey", base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey)))
	return json.NewEncoder(out).Encode(map[string]any{"version": config.Version, "size": size, "sha256": code, "signature": signature})
}
func main() {
	target := "linux/amd64"
	if len(os.Args) == 4 {
		target = os.Args[3]
	} else if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "用法 desktopfeed 私钥路径 桌面程序路径 [linux/amd64 | darwin/arm64 | darwin/amd64 | windows/amd64]")
		os.Exit(2)
	}
	if e := signFor(os.Args[1], os.Args[2], target, os.Stdout, os.Stderr); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
