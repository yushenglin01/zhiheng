package agent

import (
	"net/http"
	"testing"
)

func TestSSEPostPin(t *testing.T) {
	p := toolTransport{legacy: true, endpoint: "https://intranet/events", postPath: "/send"}
	for path, ok := range map[string]bool{"https://intranet/send?session_id=x": true, "https://different/send?sessionid=a": false, "https://intranet/other?sessionid=a": false, "https://intranet/send?sessionid=x&sessionid=y": false, "https://intranet/send?session_id=x&url=https://outside": false, "http://intranet/send?sessionid=a": false, "https://intranet:9443/send?sessionid=a": false} {
		r, e := http.NewRequest("POST", path, nil)
		if e != nil || p.permits(r) != ok {
			t.Error(path)
		}
	}
}
