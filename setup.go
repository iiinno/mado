package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"rsc.io/qr"
)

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

	if _, err := tailscaleBin(); err != nil {
		return errors.New(tr(ja, "Tailscaleが入っていません。https://tailscale.com/download から入れて、もう一度実行してください"))
	}
	var st struct {
		BackendState string
		CertDomains  []string
	}
	if err := tailscaleStatus(context.Background(), &st); err != nil {
		return fmt.Errorf(needStart(ja), err)
	}
	if st.BackendState != "Running" {
		return errors.New(needLogin(ja))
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
	if err := waitFor("http://"+c.Listen+"/", dir); err != nil {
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
	if err := agents(home, program(dir), "on", &told); err != nil { // AIにつながらなくても、ファイルは見られる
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

func waitFor(url, dir string) error {
	for range 40 {
		if res, err := http.Get(url); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return nil
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New(trf(cliJa(), "サーバーが応答しません。%s で理由を確かめてください", whyDown(dir)))
}

func tailscale(args ...string) (string, error) {
	bin, err := tailscaleBin()
	if err != nil {
		return "", err
	}
	return run(bin, args...)
}

// serving は、Tailscaleで公開しているもの。
type serving struct {
	Web map[string]struct {
		Handlers map[string]struct{ Proxy string }
	}
}

// publish は、mado のポートと、開発サーバーの窓口を、Tailscale の中だけに公開する。どれも mado が受けて、相手を確かめてから通す。
func publish(host string, c *Config) error {
	ja := cliJa()
	target := "http://" + c.Listen
	out, err := tailscale("serve", "status", "--json")
	if err != nil {
		return err
	}
	var now serving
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
		if _, err := tailscale("serve", "--bg", fmt.Sprintf("--https=%d", port), target); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "denied") {
				return errors.New(tr(ja, "公開する許可がありません。sudo tailscale set --operator=$USER のあと、もう一度実行してください"))
			}
			return err
		}
	}
	return nil
}

// takeDown は、setUp が行ったことを元に戻す。設定とデータは残す。
func takeDown(dir string, c *Config, home string) error {
	ja := cliJa()
	if err := agents(home, program(dir), "off", io.Discard); err != nil {
		return err
	}
	out, err := tailscale("serve", "status", "--json")
	if err != nil {
		return err
	}
	var now serving
	if err := json.Unmarshal([]byte(out), &now); err != nil {
		return err
	}
	for _, port := range append([]int{c.Port}, c.Servers...) {
		for at, web := range now.Web {
			if strings.HasSuffix(at, fmt.Sprintf(":%d", port)) && web.Handlers["/"].Proxy == "http://"+c.Listen {
				if _, err := tailscale("serve", fmt.Sprintf("--https=%d", port), "off"); err != nil {
					return err
				}
			}
		}
	}
	if err := removeService(); err != nil {
		return err
	}
	if err := removeCommand(dir); err != nil {
		return err
	}
	fmt.Printf(tr(ja, "✓ 公開と自動の開始、AIへの登録をやめました。設定とデータも消すときは、このフォルダを消してください\n  %s\n"), filepath.FromSlash(dir))
	return nil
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
