// A network-free sample plugin. Build for wasip1/wasm and pin its SHA-256.
package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
	"zhiheng/sdk/plugin"
)

func main() { plugin.Main("text_inspector", "1.0.0", inspect) }
func inspect(in plugin.Request) (plugin.Result, error) {
	var b strings.Builder
	for _, v := range in.Files {
		n := strings.Count(v.Content, "\n")
		if !strings.HasSuffix(v.Content, "\n") {
			n++
		}
		fmt.Fprintf(&b, "%s · %d 行 · %d 字符\n", v.Path, n, utf8.RuneCountInString(v.Content))
	}
	out := plugin.Result{Text: fmt.Sprintf("共检查 %d 份文本。任务说明共 %d 字符。", len(in.Files), utf8.RuneCountInString(in.Input))}
	if len(in.Files) > 0 {
		out.Text += "\n" + b.String()
	}
	if in.Writable {
		out.Files = []plugin.File{{Path: "result/summary.txt", Content: out.Text}}
	}
	return out, nil
}
