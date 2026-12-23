package netpolicy

import (
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var portalHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Origin accepts only canonical web origins. DNS must be resolved separately.
func Origin(input string, loopbackHTTP bool) bool {
	return validOrigin(input, loopbackHTTP, false)
}

// PublicOrigin accepts HTTPS domains and canonical, globally routable IPs.
// Keep this separate from the private portal and desktop update policies.
func PublicOrigin(input string) bool {
	return validOrigin(input, false, true)
}

func validOrigin(input string, loopbackHTTP, public bool) bool {
	u, e := url.Parse(input)
	if e != nil || u.Host == "" || u.User != nil || input != u.Scheme+"://"+u.Host || strings.HasSuffix(u.Host, ":") || len(u.Hostname()) > 253 {
		return false
	}
	name := u.Hostname()
	loop := name == "localhost"
	if ip, e := netip.ParseAddr(name); e == nil {
		if ip.String() != name || public && (!PublicAddress(ip) || ip.Is4In6()) || !public && !Allowed(ip) {
			return false
		}
		if public && ip.Is4() && strings.HasPrefix(u.Host, "[") {
			return false
		}
		loop = ip.IsLoopback()
	} else {
		if strings.ContainsAny(u.Host, "[]") || public && !strings.Contains(name, ".") {
			return false
		}
		for _, part := range strings.Split(name, ".") {
			if !portalHost.MatchString(part) {
				return false
			}
		}
		last := name[strings.LastIndex(name, ".")+1:]
		if _, e := strconv.ParseUint(last, 10, 64); e == nil || strings.HasPrefix(last, "0x") {
			return false
		}
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p || u.Scheme == "http" && n == 80 || u.Scheme == "https" && n == 443 {
			return false
		}
	}
	return u.Scheme == "https" || loopbackHTTP && loop && u.Scheme == "http"
}
