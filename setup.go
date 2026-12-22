package main

import (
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

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), text)
	}
	return text, nil
}

// setUp は何度実行しても同じ状態になる。止まったときは、次にすることを1つだけ示す。
func setUp(dir string, c *Config) error {
	done := func(text string) { fmt.Println("✓ " + text) }

	if _, err := exec.LookPath("tailscale"); err != nil {
		return errors.New("Tailscaleが入っていません。https://tailscale.com/download から入れて、もう一度実行してください")
	}
	var st struct {
		BackendState string
		CertDomains  []string
	}
	if err := localAPI(context.Background(), "status?peers=false", &st); err != nil {
		return fmt.Errorf("Tailscaleが動いていません。sudo systemctl enable --now tailscaled のあと、もう一度実行してください (%w)", err)
	}
	if st.BackendState != "Running" {
		return errors.New("Tailscaleにログインしていません。sudo tailscale up のあと、もう一度実行してください")
	}
	if len(st.CertDomains) == 0 {
		return errors.New("HTTPSが無効です。https://login.tailscale.com/admin/dns の下にある Enable HTTPS を押し、もう一度実行してください")
	}
	host, err := publicHost(context.Background(), c.Port)
	if err != nil {
		return err
	}
	done("Tailscaleにつながっています")

	if err := installService(dir); err != nil {
		return err
	}
	if err := waitFor("http://" + c.Listen + "/"); err != nil {
		return err
	}
	done("サーバーが動いています(PCにログインすると自動で始まります)")

	if err := publish(host, c); err != nil {
		return err
	}
	done("自分のスマホだけに公開しました")

	if err := command(dir); err != nil {
		return err
	}
	fmt.Printf("\nスマホのTailscaleをオンにして、これを読み取ってください。\n\n%s\n  https://%s\n\n", qrText("https://"+host), host)
	if _, err := os.Stat(filepath.Join(dir, "dist", "mado.apk")); err == nil {
		fmt.Println("開いた画面の「アプリを入れる」から、Androidアプリも入れられます。")
	} else {
		fmt.Println("ブラウザのまま使えます。Androidアプリを作るときは make apk を実行します。")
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
	path := filepath.Join(conf, "systemd", "user", "mado.service")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// 以前の版は、リポジトリの中のファイルへのリンクを置いていた
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	body := strings.ReplaceAll(unit, "{{DIR}}", strings.ReplaceAll(dir, "%", "%%"))
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "mado"}, {"restart", "mado"}} {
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
	return errors.New("サーバーが応答しません。journalctl --user -u mado -n 20 で理由を確かめてください")
}

func publish(host string, c *Config) error {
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
	if web, used := now.Web[host]; used {
		proxy := web.Handlers["/"].Proxy
		if proxy == target {
			return nil
		}
		return fmt.Errorf("ポート%dは別の用途 (%s) で使っています。config.json の port を変えて、もう一度実行してください", c.Port, proxy)
	}
	if _, err := run("tailscale", "serve", "--bg", fmt.Sprintf("--https=%d", c.Port), target); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "denied") {
			return errors.New("公開する許可がありません。sudo tailscale set --operator=$USER のあと、もう一度実行してください")
		}
		return err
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
		fmt.Printf("- %s がすでにあるので、mado コマンドは置きませんでした。%s を使ってください\n", bin, own)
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
