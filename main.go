// mado は、PCのファイルを Tailscale 越しにスマホで読むための閲覧専用サーバー。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Place struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type Config struct {
	Listen  string   `json:"listen"`  // PC内だけで待ち受けるアドレス
	Port    int      `json:"port"`    // tailscale serve で見せるポート
	Roots   []string `json:"roots"`   // 開いてよい範囲
	Hidden  []string `json:"hidden"`  // ホーム直下の隠しフォルダのうち、見せるもの
	Index   []string `json:"index"`   // 検索と「最近」の対象
	Skip    []string `json:"skip"`    // 検索と「最近」から外すフォルダ名か絶対パス
	Places  []Place  `json:"places"`  // ホーム画面に並べる場所
	Devices []string `json:"devices"` // 許可する端末名。空なら自分のスマホとこのPC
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
	fence := &Fence{home: home, roots: c.Roots, hidden: c.Hidden, blocks: []string{data}}
	s := &Server{fence: fence, index: newIndex(fence, c.Index, c.Skip), places: c.Places, key: key, data: data, thumbs: make(chan struct{}, 4)}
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
	access := &Access{hosts: []string{host, c.Listen}, devices: c.Devices, lookup: whois, cache: map[string]cached{}}
	log.Printf("https://%s (内部 http://%s)", host, c.Listen)
	srv := &http.Server{Addr: c.Listen, Handler: access.Wrap(s.Handler()), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	return srv.ListenAndServe()
}

func main() {
	log.SetFlags(0)
	dir := flag.String("dir", "", "config.json と data を置くフォルダ(既定は bin の1つ上)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "使い方:\n  mado serve         サーバーを動かす\n  mado link <パス>   スマホで開けるURLを表示する")
		flag.PrintDefaults()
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
	c, home, err := loadConfig(*dir)
	if err != nil {
		log.Fatal(err)
	}
	switch flag.Arg(0) {
	case "serve":
		log.Fatal(serve(*dir, c, home))
	case "link":
		host, err := publicHost(context.Background(), c.Port)
		if err != nil {
			log.Fatal(err)
		}
		for _, p := range flag.Args()[1:] {
			abs, err := filepath.Abs(p)
			if err != nil {
				log.Fatal(err)
			}
			fmt.Println("https://" + host + "/f" + (&url.URL{Path: abs}).EscapedPath())
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
}
