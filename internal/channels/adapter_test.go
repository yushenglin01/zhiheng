package channels

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
	"zhiheng/internal/config"
	"zhiheng/sdk/relay"
)

func TestOnlyPinnedStaff(t *testing.T) {
	for _, v := range []struct{ network, raw, department, kind string }{
		{"wecom", `{"cmd":"aibot_msg_callback","body":{"msgid":"m","aibotid":"bot","chattype":"single","from":{"userid":"staff"},"msgtype":"text","text":{"content":" 收入 "}}}`, "bot", "single"},
		{"dingtalk", `{"msgId":"m","robotCode":"bot","senderStaffId":"staff","senderCorpId":"corp","chatbotCorpId":"corp","conversationType":"1","msgtype":"text","text":{"content":"收入"}}`, "corp", `"1"`},
		{"feishu", `{"schema":"2.0","header":{"event_type":"im.message.receive_v1","app_id":"bot","tenant_key":"corp"},"event":{"sender":{"sender_id":{"open_id":"staff"},"sender_type":"user","tenant_key":"corp"},"message":{"message_id":"m","chat_type":"p2p","message_type":"text","content":"{\"text\":\"收入\"}"}}}`, "corp", "p2p"},
	} {
		c := config.Channel{Network: v.network, Tenant: "corp", AppID: "bot"}
		got, e := Decode(c, []byte(v.raw))
		if e != nil || got.ID != "m" || got.Text != "收入" || got.Remote != "staff" {
			t.Fatalf("valid %s callback rejected %v", v.network, e)
		}
		for _, invalid := range []string{strings.Replace(v.raw, v.department, "other", 1), strings.Replace(v.raw, v.kind, `"group"`, 1), strings.Replace(v.raw, "staff", "bad user", 1), strings.Replace(v.raw, "收入", strings.Repeat("一", 501), 1)} {
			if _, e := Decode(c, []byte(invalid)); e == nil {
				t.Fatal("invalid callback", v.network)
			}
		}
		out, e := Encode(c, got.Remote, "<@all> [secret](https://unapproved/)"+strings.Repeat("正", 3000))
		var x relay.Reply
		if e != nil || json.Unmarshal(out, &x) != nil || x.Recipient != "staff" || !utf8.Valid(out) || strings.ContainsAny(string(out), "@<>") || strings.Contains(string(out), "https://") || len(out) > 2100 {
			t.Fatal("unsafe reply", v.network)
		}
	}
}
