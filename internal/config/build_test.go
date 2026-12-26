package config

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestShortRevision(t *testing.T) {
	for _, tc := range []struct{ revision, modified, want string }{
		{"", "true", ""},
		{"not a commit", "false", ""},
		{strings.Repeat("z", 40), "false", ""},
		{strings.Repeat("abcd", 10), "false", "abcdabcdabcd"},
		{strings.Repeat("ab12", 16), "true", "ab12ab12ab12+dirty"},
	} {
		got := shortRevision([]debug.BuildSetting{
			{Key: "vcs.modified", Value: tc.modified},
			{Key: "vcs.revision", Value: tc.revision},
		})
		if got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
