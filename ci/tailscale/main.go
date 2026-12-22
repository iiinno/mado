// 導入の試験で、本物の代わりに使う tailscale コマンド。公開の設定を覚え、決まった端末だけを知っている。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type object = map[string]any

func main() {
	args := strings.Join(os.Args[1:], " ")
	file := filepath.Join(os.TempDir(), "fake-tailscale.json")
	if at := os.Getenv("FAKE_TAILSCALE"); at != "" {
		file = at
	}
	web := object{}
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &web)
	}
	say := func(v any) { _ = json.NewEncoder(os.Stdout).Encode(v) }
	const host = "pc.example.ts.net"
	who := func(name, system string, user int) {
		say(object{"Node": object{"Name": name + ".example.ts.net.", "User": user, "Hostinfo": object{"OS": system}}})
	}
	var port int
	switch {
	case args == "status --json --peers=false":
		say(object{"BackendState": "Running", "CertDomains": []string{host}, "Self": object{"DNSName": host + ".", "UserID": 1}})
	case args == "whois --json 100.64.0.2":
		who("phone", "android", 1)
	case args == "whois --json 100.64.0.3":
		who("other", "android", 2)
	case args == "serve status --json":
		say(object{"Web": web})
	case strings.HasPrefix(args, "serve --bg --https="):
		_, _ = fmt.Sscanf(args, "serve --bg --https=%d", &port)
		web[fmt.Sprintf("%s:%d", host, port)] = object{"Handlers": object{"/": object{"Proxy": os.Args[len(os.Args)-1]}}}
	case strings.HasPrefix(args, "serve --https=") && strings.HasSuffix(args, " off"):
		_, _ = fmt.Sscanf(args, "serve --https=%d", &port)
		delete(web, fmt.Sprintf("%s:%d", host, port))
	default:
		fmt.Fprintln(os.Stderr, "unknown:", args)
		os.Exit(1)
	}
	b, _ := json.Marshal(web)
	if err := os.WriteFile(file, b, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
