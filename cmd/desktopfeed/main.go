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
)

func sign(keyFile, binary string, out, notice io.Writer) error {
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
	h := sha256.New()
	size, e := io.Copy(h, io.LimitReader(file, (64<<20)+1))
	if e != nil || size < 1 || size > 64<<20 {
		return errors.New("请检查客户端大小")
	}
	code := fmt.Sprintf("%x", h.Sum(nil))
	data := fmt.Sprintf("zhiheng.intranet.desktop/v1\nlinux/amd64\n%s\n%d\n%s\n", config.Version, size, code)
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(k, []byte(data)))
	fmt.Fprintln(notice, "版本", config.Version, "publicKey", base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey)))
	return json.NewEncoder(out).Encode(map[string]any{"version": config.Version, "size": size, "sha256": code, "signature": signature})
}
func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "用法：desktopfeed 私钥路径 桌面程序路径")
		os.Exit(2)
	}
	if e := sign(os.Args[1], os.Args[2], os.Stdout, os.Stderr); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
