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

func expand(home string, list []string) []string {
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = expandOne(home, p)
	}
	return out
}

func expandOne(home, p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		return filepath.Clean(home + p[1:])
	}
	return p
}

func loadConfig(dir string) (*Config, string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, "", err
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return nil, "", err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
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
	if err := localAPI(ctx, "status?peers=false", &st); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s:%d", strings.TrimSuffix(st.Self.DNSName, "."), port), nil
}

func newFence(dir string, c *Config, home string) *Fence {
	return &Fence{home: home, roots: c.Roots, hidden: c.Hidden, blocks: []string{filepath.Join(dir, "data")}}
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
	s := &Server{desk: newDesk(fence, names, filepath.Join(data, "desk.json")), keep: &Keeper{dir: filepath.Join(data, "kept")}, listen: c.Listen, servers: newServers(fence, c.Servers, filepath.Join(data, "servers.json"), askPorts), fence: fence, names: names, app: filepath.Join(dir, "dist", "mado.apk"), index: newIndex(fence, c.Index, c.Skip, c.Projects), places: c.Places, key: key, data: data, thumbs: make(chan struct{}, 4)}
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
	log.Printf("https://%s (内部 http://%s)", host, c.Listen)
	srv := &http.Server{Addr: c.Listen, Handler: access.Wrap(s.Handler()), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	return srv.ListenAndServe()
}

func show(md bool, label, u string) {
	if md {
		u = "[" + strings.NewReplacer("[", `\[`, "]", `\]`).Replace(label) + "](" + strings.NewReplacer("(", "%28", ")", "%29").Replace(u) + ")"
	}
	fmt.Println(u)
}

// link は、開けないファイルのURLを出さない。AIが貼ったリンクを押してから断られるのを防ぐ。
func link(dir string, c *Config, home string, args []string) error {
	fs := flag.NewFlagSet("link", flag.ExitOnError)
	md := fs.Bool("m", false, "[ファイル名](URL) の形で表示する")
	_ = fs.Parse(args)
	host, err := publicHost(context.Background(), c.Port)
	if err != nil {
		return err
	}
	fence, names, bad := newFence(dir, c, home), Names{home, c.Projects}, 0
	servers := newServers(fence, nil, "", listening)
	for _, p := range fs.Args() {
		if port, rest, ok := splitLocal(p); ok {
			if _, err := servers.find(port); err != nil {
				log.Printf("%s: %v", p, err)
				bad++
			} else {
				show(*md, "localhost:"+strconv.Itoa(port), "https://"+host+localLink(port, rest))
			}
			continue
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return err
		}
		line := 0
		n, err := fence.Resolve(abs)
		if m := lineTail.FindStringSubmatch(abs); err != nil && m != nil {
			line, _ = strconv.Atoi(m[1])
			n, err = fence.Resolve(strings.TrimSuffix(abs, m[0]))
		}
		if errors.Is(err, os.ErrNotExist) {
			err = errors.New("見つかりません")
		}
		if err != nil {
			log.Printf("%s: %v", p, err)
			bad++
			continue
		}
		label := filepath.Base(n.path)
		if line > 0 {
			label += ":" + strconv.Itoa(line)
		}
		show(*md, label, "https://"+host+names.URL(n.path, line))
	}
	if bad > 0 {
		return fmt.Errorf("%d件は開けません", bad)
	}
	return nil
}

func main() {
	log.SetFlags(0)
	dir := flag.String("dir", "", "config.json と data を置くフォルダ(既定は bin の1つ上)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, `使い方:
  mado link <パス>…      スマホで開けるURLを表示する。main.go:42 のように行も指せる
  mado link http://localhost:5173/…  動いている開発サーバーを、スマホで開くURLを表示する
  mado link -m <パス>…   [ファイル名](URL) の形で表示する。チャットに貼るとき用
  mado ask "質問" <パス>…  案をスマホに並べ、選ばれた答えを表示する。-o はい -o いいえ のように文でも並べられる
  mado wait <番号>       まだ届いていない答えを、続けて待つ
  mado show "ひとこと" <パス>…  できたものをスマホに知らせる
  mado data <HTML>       HTMLがスマホで残した中身(localStorage と mado.send)を表示する
  mado agents            このPCのAIと、様子がスマホに届くかを表示する。on で届くようにし、off で元に戻す
  mado hook <AIの名前>   AIのフックから呼ばれ、標準入力のJSONを受け取る
  mado setup             このPCで使えるようにして、スマホで読み取るQRコードを出す
  mado serve             サーバーを動かす`)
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
		*dir = filepath.Dir(filepath.Dir(exe))
	}
	if flag.Arg(0) == "ports" { // mado-ports.socket が呼ぶ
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
		if err := link(*dir, c, home, flag.Args()[1:]); err != nil {
			log.Fatal(err)
		}
	case "hook": // 会話を止めないよう、つながらないときも黙って終わる
		if pc, err := newPC(*dir, c); err == nil {
			hook(pc, flag.Args()[1:], os.Stdin, os.Stdout)
		}
	case "ask", "show", "wait":
		pc, err := newPC(*dir, c)
		if err == nil && flag.Arg(0) == "wait" {
			err = waitAnswer(pc, flag.Arg(1), askWait, os.Stdout)
		} else if err == nil {
			err = ask(pc, flag.Args()[1:], flag.Arg(0) == "ask", os.Stdout)
		}
		if err != nil {
			log.Fatal(err)
		}
	case "data":
		abs, err := filepath.Abs(flag.Arg(1))
		var v any
		if err == nil {
			v, err = dataOf(&Keeper{dir: filepath.Join(*dir, "data", "kept")}, abs)
		}
		if err != nil {
			log.Fatal(err)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(v)
	case "agents":
		if err := agents(home, filepath.Join(*dir, "bin", "mado"), flag.Arg(1), os.Stdout); err != nil {
			log.Fatal(err)
		}
	case "setup":
		if err := setUp(*dir, c); err != nil {
			log.Fatal("\n✗ " + err.Error())
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
}
