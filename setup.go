package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"rsc.io/qr"
)

const unit = `# mado setup が書いたファイル
[Unit]
Description=mado (スマホ用ファイルビューア)
After=network.target

[Service]
ExecStart="{{DIR}}/bin/mado" serve
Restart=on-failure
RestartSec=2
Nice=5
MemoryMax=1G
NoNewPrivileges=yes
ProtectSystem=strict
ReadOnlyPaths=%h
ReadWritePaths="{{DIR}}/data"

[Install]
WantedBy=default.target
`

// サーバー本体は閉じ込めてあり、ほかのプロセスを調べられない。待ち受けの一覧だけを、聞かれたときに答える小さな係を別に置く
const portsSocketUnit = `# mado setup が書いたファイル
[Unit]
Description=mado (動いている開発サーバーの一覧)

[Socket]
ListenStream=%t/` + portsSocket + `
SocketMode=0600
Accept=yes

[Install]
WantedBy=sockets.target
`

const portsUnit = `# mado setup が書いたファイル
[Unit]
Description=mado (動いている開発サーバーの一覧)

[Service]
ExecStart="{{DIR}}/bin/mado" ports
StandardInput=null
StandardOutput=socket
NoNewPrivileges=yes
`

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), text)
	}
	return text, nil
}

// setUp は何度実行しても同じ状態になる。止まったときは、次にすることを1つだけ示す。
func setUp(dir string, c *Config, home string) error {
	ja := cliJa()
	done := func(text string) { fmt.Println("✓ " + text) }

	if _, err := exec.LookPath("tailscale"); err != nil {
		return errors.New(tr(ja, "Tailscaleが入っていません。https://tailscale.com/download から入れて、もう一度実行してください"))
	}
	var st struct {
		BackendState string
		CertDomains  []string
	}
	if err := localAPI(context.Background(), "status?peers=false", &st); err != nil {
		return fmt.Errorf(tr(ja, "Tailscaleが動いていません。sudo systemctl enable --now tailscaled のあと、もう一度実行してください (%w)"), err)
	}
	if st.BackendState != "Running" {
		return errors.New(tr(ja, "Tailscaleにログインしていません。sudo tailscale up のあと、もう一度実行してください"))
	}
	if len(st.CertDomains) == 0 {
		return errors.New(tr(ja, "HTTPSが無効です。https://login.tailscale.com/admin/dns の下にある Enable HTTPS を押し、もう一度実行してください"))
	}
	host, err := publicHost(context.Background(), c.Port)
	if err != nil {
		return err
	}
	done(tr(ja, "Tailscaleにつながっています"))

	if err := writeConfig(dir, home); err != nil {
		return err
	}
	if err := installService(dir); err != nil {
		return err
	}
	if err := waitFor("http://" + c.Listen + "/"); err != nil {
		return err
	}
	done(tr(ja, "サーバーが動いています(PCにログインすると自動で始まります)"))

	if err := publish(host, c); err != nil {
		return err
	}
	done(tr(ja, "自分のスマホだけに公開しました"))

	if err := command(dir); err != nil {
		return err
	}
	var told bytes.Buffer
	if err := agents(home, filepath.Join(dir, "bin", "mado"), "on", &told); err != nil { // AIにつながらなくても、ファイルは見られる
		fmt.Printf(tr(ja, "- つなげなかったAIがあります。直してから mado agents on を実行してください\n%s"), told.String())
	} else {
		done(tr(ja, "AIから使えます(外すときは mado agents off)"))
	}
	fmt.Printf(tr(ja, "\nスマホのTailscaleをオンにして、これを読み取ってください。\n\n%s\n  https://%s\n\n"), qrText("https://"+host), host)
	if _, err := os.Stat(filepath.Join(dir, "dist", "mado.apk")); err == nil {
		fmt.Println(tr(ja, "開いた画面の「アプリを入れる」から、Androidアプリも入れられます。"))
	} else {
		fmt.Println(tr(ja, "ブラウザのまま使えます。Androidアプリを作るときは make apk を実行します。"))
	}
	return nil
}

func installService(dir string) error {
	conf, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
		return err
	}
	units := filepath.Join(conf, "systemd", "user")
	if err := os.MkdirAll(units, 0o755); err != nil {
		return err
	}
	for name, body := range map[string]string{"mado.service": unit, "mado-ports.socket": portsSocketUnit, "mado-ports@.service": portsUnit} {
		path := filepath.Join(units, name)
		// 以前の版は、リポジトリの中のファイルへのリンクを置いていた
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.WriteFile(path, []byte(strings.ReplaceAll(body, "{{DIR}}", strings.ReplaceAll(dir, "%", "%%"))), 0o644); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "mado", "mado-ports.socket"}, {"restart", "mado-ports.socket", "mado"}} {
		if _, err := run("systemctl", append([]string{"--user"}, args...)...); err != nil {
			return err
		}
	}
	return nil
}

func waitFor(url string) error {
	for range 40 {
		if res, err := http.Get(url); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return nil
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New(tr(cliJa(), "サーバーが応答しません。journalctl --user -u mado -n 20 で理由を確かめてください"))
}

// publish は、mado のポートと、開発サーバーの窓口を、Tailscale の中だけに公開する。どれも mado が受けて、相手を確かめてから通す。
func publish(host string, c *Config) error {
	ja := cliJa()
	target := "http://" + c.Listen
	out, err := run("tailscale", "serve", "status", "--json")
	if err != nil {
		return err
	}
	var now struct {
		Web map[string]struct {
			Handlers map[string]struct{ Proxy string }
		}
	}
	if err := json.Unmarshal([]byte(out), &now); err != nil {
		return err
	}
	for i, port := range append([]int{c.Port}, c.Servers...) {
		if web, used := now.Web[fmt.Sprintf("%s:%d", hostname(host), port)]; used {
			proxy := web.Handlers["/"].Proxy
			if proxy == target {
				continue
			}
			key := "port"
			if i > 0 {
				key = "servers"
			}
			return errors.New(trf(ja, "ポート%dは別の用途 (%s) で使っています。config.json の %s を変えて、もう一度実行してください", port, proxy, key))
		}
		if _, err := run("tailscale", "serve", "--bg", fmt.Sprintf("--https=%d", port), target); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "denied") {
				return errors.New(tr(ja, "公開する許可がありません。sudo tailscale set --operator=$USER のあと、もう一度実行してください"))
			}
			return err
		}
	}
	return nil
}

// command は、どのフォルダからでも mado と打てるようにする。
func command(dir string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	bin, own := filepath.Join(home, ".local", "bin", "mado"), filepath.Join(dir, "bin", "mado")
	if to, err := os.Readlink(bin); err == nil && to == own {
		return nil
	}
	if _, err := os.Lstat(bin); err == nil {
		fmt.Printf(tr(cliJa(), "- %s がすでにあるので、mado コマンドは置きませんでした。%s を使ってください\n"), bin, own)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return err
	}
	return os.Symlink(own, bin)
}

// qrText は、白地に黒のQRコードを、1文字で縦2マスを表して描く。
func qrText(text string) string {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return ""
	}
	var b strings.Builder
	const quiet = 2
	for y := -quiet; y < code.Size+quiet; y += 2 {
		b.WriteString("  \x1b[30;107m")
		for x := -quiet; x < code.Size+quiet; x++ {
			switch up, down := code.Black(x, y), code.Black(x, y+1); {
			case up && down:
				b.WriteString("█")
			case up:
				b.WriteString("▀")
			case down:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String()
}
