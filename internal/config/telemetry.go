package config

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

type Langfuse struct {
	Endpoint  string `json:"endpoint"`
	ProjectID string `json:"projectId"`
	SecretKey string `json:"secretKey"`
}

func (l Langfuse) Validate() error {
	if l == (Langfuse{}) {
		return nil
	}
	u, err := url.Parse(l.Endpoint)
	if err != nil || !approvedEndpoint(l.Endpoint) || u.Scheme != "https" || u.RawPath != "" || strings.Contains(u.Path, "..") || !regexp.MustCompile("^(/[a-zA-Z0-9_-]+)*/?$").MatchString(u.Path) || !regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$").MatchString(l.ProjectID) || len(l.SecretKey) < 24 || len(l.SecretKey) > 4096 || strings.ContainsAny(l.SecretKey, " \t\r\n\x00") {
		return errors.New("invalid private Langfuse configuration")
	}
	return nil
}
