// mado は、PCのファイルを Tailscale 越しにスマホで読むための閲覧専用サーバー。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Place struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type Config struct {
	Listen   string   `json:"listen"`   // PC内だけで待ち受けるアドレス
	Port     int      `json:"port"`     // tailscale serve で見せるポート
	Servers  []int    `json:"servers"`  // 開発サーバーを見せるポート。この数だけ同時に開ける
	Roots    []string `json:"roots"`    // 開いてよい範囲
	Hidden   []string `json:"hidden"`   // ホーム直下の隠しフォルダのうち、見せるもの
	Index    []string `json:"index"`    // 検索と「最近」の対象
	Skip     []string `json:"skip"`     // 検索と「最近」から外すフォルダ名か絶対パス
	Places   []Place  `json:"places"`   // ホーム画面に並べる場所
	Projects string   `json:"projects"` // URLの先頭に名前を出すフォルダの親
	Devices  []string `json:"devices"`  // 許可する端末名。空なら自分のスマホとこのPC
}

// program は、mado の本体の場所。
func program(dir string) string { return filepath.Join(dir, "bin", "mado"+exeExt) }

// version は make が、いちばん新しい v0.1.0 のようなタグから入れる。
var version = "dev"

func expand(home string, list []string) []string {
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = expandOne(home, p)
	}
	return out
}

func expandOne(home, p string) string {
	p = filepath.ToSlash(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		return clean(home + p[1:])
	}
	return p
}

// homeDir は、綴りをOSの記録にそろえたホーム。
func homeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return trueCase(clean(home)), nil
}

func loadConfig(dir string) (*Config, string, error) {
	home, err := homeDir()
	if err != nil {
		return nil, "", err
	}
	c := standard(home)
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err == nil {
		c = Config{}
		err = json.Unmarshal(b, &c)
	}
	if err != nil && !os.IsNotExist(err) {
		return nil, "", fmt.Errorf("config.json: %w", err)
	}
	c.Roots, c.Hidden, c.Index, c.Skip = expand(home, c.Roots), expand(home, c.Hidden), expand(home, c.Index), expand(home, c.Skip)
	c.Projects = expandOne(home, c.Projects)
	for i := range c.Places {
		c.Places[i].Path = expandOne(home, c.Places[i].Path)
	}
	return &c, home, nil
}

func publicHost(ctx context.Context, port int) (string, error) {
	var st tsStatus
	if err := tailscaleStatus(ctx, &st); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s:%d", strings.TrimSuffix(st.Self.DNSName, "."), port), nil
}

func serve(dir string, c *Config, home string) error {
	data := filepath.Join(dir, "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	key, err := loadKey(filepath.Join(data, "key"))
	if err != nil {
		return err
	}
	// PCの起動直後は tailscaled がまだ答えないことがある。
	host := ""
	for {
		if host, err = publicHost(context.Background(), c.Port); err == nil && !strings.HasPrefix(host, ":") {
			break
		}
		log.Printf("Tailscale の応答を待っています: %v", err)
		time.Sleep(3 * time.Second)
	}
	fence := newFence(dir, c, home)
	names := Names{home, c.Projects}
	s := &Server{desk: newDesk(fence, names, filepath.Join(data, "desk.json")), keep: &Keeper{dir: filepath.Join(data, "kept")}, listen: c.Listen, servers: newServers(fence, c.Servers, filepath.Join(data, "servers.json"), askPorts), host: host, fence: fence, names: names, app: filepath.Join(dir, "dist", "mado.apk"), index: newIndex(fence, c.Index, c.Skip, c.Projects), places: c.Places, key: key, data: data, thumbs: make(chan struct{}, 4)}
	go s.sweep()
	web, err := fs.Sub(embedded, "web")
	if err != nil {
		return err
	}
	if err := s.prepareWeb(web); err != nil {
		return err
	}
	go func() {
		snap := s.index.Since(time.Now())
		log.Printf("%d件を%sで走査しました", len(snap.entries), snap.took.Round(time.Millisecond))
		if snap.took > 3*time.Second {
			top, n := snap.crowded(5)
			log.Printf("走査が遅いため、最も件数の多い %s (%d件) を config.json の skip に足すことを検討してください", top, n)
		}
	}()
	access := &Access{hosts: []string{host, c.Listen}, gates: c.Servers, devices: c.Devices, lookup: whois, cache: map[string]cached{}}
	cleanUpOnExit()
	log.Printf("https://%s (内部 http://%s)", host, c.Listen)
	srv := &http.Server{Addr: c.Listen, Handler: access.Wrap(s.Handler()), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	return srv.ListenAndServe()
}

// phoneLinks は、開けないファイルのURLを出さない。AIが貼ったリンクを押してから断られるのを防ぐ。
func phoneLinks(dir string, c *Config, home string, paths []string, md bool) (out []string, bad error) {
	host, err := publicHost(context.Background(), c.Port)
	if err != nil {
		return nil, err
	}
	fence, names := newFence(dir, c, home), Names{home, c.Projects}
	servers := newServers(fence, nil, "", listening)
	for _, p := range paths {
		label, u, err := linkTo(p, fence, names, servers)
		if err != nil {
			bad = errors.Join(bad, fmt.Errorf("%s: %w", p, err))
			continue
		}
		u = "https://" + host + u
		if md {
			u = "[" + strings.NewReplacer("[", `\[`, "]", `\]`).Replace(label) + "](" + strings.NewReplacer("(", "%28", ")", "%29").Replace(u) + ")"
		}
		out = append(out, u)
	}
	return out, bad
}

func linkTo(p string, fence *Fence, names Names, servers *Servers) (label, u string, err error) {
	if port, rest, ok := splitLocal(p); ok {
		_, err := servers.find(port)
		return "localhost:" + strconv.Itoa(port), localLink(port, rest), err
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", "", err
	}
	line := 0
	n, err := fence.Resolve(abs)
	if m := lineTail.FindStringSubmatch(abs); err != nil && m != nil {
		line, _ = strconv.Atoi(m[1])
		n, err = fence.Resolve(strings.TrimSuffix(abs, m[0]))
	}
	if errors.Is(err, os.ErrNotExist) {
		err = errors.New(tr(cliJa(), "見つかりません"))
	} else if err != nil {
		err = errors.New(errText(cliJa(), err))
	}
	if err != nil {
		return "", "", err
	}
	label, u = filepath.Base(n.path), names.URL(n.path, line)
	if line > 0 {
		label += ":" + strconv.Itoa(line)
	} else if !n.info.IsDir() && isMedia(n.path) {
		u += "/" // AIのアプリは .wav や .png で終わるURLを、リンクとして開かずに自分で再生しようとする
	}
	return label, u, nil
}

func main() {
	log.SetFlags(0)
	prepareConsole()
	ja := cliJa()
	dir := flag.String("dir", "", tr(ja, "config.json と data を置くフォルダ(既定は bin の1つ上)"))
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, tr(ja, `使い方:
  mado link <パス>…      スマホで開けるURLを表示する。main.go:42 のように行も指せる
  mado link http://localhost:5173/…  動いている開発サーバーを、スマホで開くURLを表示する
  mado link -m <パス>…   [ファイル名](URL) の形で表示する。チャットに貼るとき用
  mado agents            このPCのAIと、madoにつながっているかを表示する。on でつなぎ、off で外す
  mado mcp               AIのアプリから呼ばれ、標準入出力で道具を渡す(MCP)
  mado setup             このPCで使えるようにして、スマホで読み取るQRコードを出す
  mado serve             サーバーを動かす
  mado remove            このPCでの公開と自動の開始、AIへの登録をやめる
  mado version           版を表示する`))
	}
	flag.Parse()
	if *dir == "" {
		exe, err := os.Executable()
		if err != nil {
			log.Fatal(err)
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil {
			log.Fatal(err)
		}
		*dir = dirOf(dirOf(exe))
	}
	if flag.Arg(0) == "version" {
		fmt.Println(version)
		return
	}
	if flag.Arg(0) == "ports" { // Linuxの mado-ports.socket が呼ぶ
		all, err := listening()
		if err != nil {
			log.Fatal(err)
		}
		_ = json.NewEncoder(os.Stdout).Encode(all)
		return
	}
	c, home, err := loadConfig(*dir)
	if err != nil {
		log.Fatal(err)
	}
	switch flag.Arg(0) {
	case "serve":
		log.Fatal(serve(*dir, c, home))
	case "link":
		fs := flag.NewFlagSet("link", flag.ExitOnError)
		md := fs.Bool("m", false, tr(ja, "[ファイル名](URL) の形で表示する"))
		_ = fs.Parse(flag.Args()[1:])
		out, err := phoneLinks(*dir, c, home, fs.Args(), *md)
		for _, u := range out {
			fmt.Println(u)
		}
		if err != nil {
			log.Fatal(err)
		}
	case "mcp":
		if err := runMCP(*dir, c, home, flag.Args()[1:]); err != nil {
			log.Fatal(err)
		}
	case "agents":
		if err := agents(home, program(*dir), flag.Arg(1), os.Stdout); err != nil {
			log.Fatal(err)
		}
	case "setup":
		if err := setUp(*dir, c, home); err != nil {
			log.Fatal("\n✗ " + err.Error())
		}
	case "remove":
		if err := takeDown(*dir, c, home); err != nil {
			log.Fatal("\n✗ " + err.Error())
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
}
