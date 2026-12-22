package main

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var (
	errOutside = errors.New("madoで見せる設定になっていない場所です")
	errSecret  = errors.New("鍵や認証情報の可能性があるため表示しません")
)

// 配信しない名前。パスのどの階層にあっても隠す。走査のたびに全ファイルで調べるので、
// 表引きで済むものは表に置き、残りだけを照合する。
var (
	secretExact = set(".git .ssh .gnupg .pki .aws .kube .docker secrets .secrets .env .netrc .npmrc .pypirc .git-credentials " +
		".htpasswd .modal.toml id_rsa id_ed25519 id_ecdsa auth.json token.json tokens.json cookies cookies.sqlite")
	secretExt     = set("env pem key p12 pfx jks keystore kdbx gpg age token pass")
	secretPattern = []string{".env.*", "*credentials*.json", "client_secret*.json", "*vault*.json", "*cookies*.json", "*cookies*.txt", "login data*"}
	notSecret     = set(".env.example .env.sample .env.template")
)

func set(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

func isSecretName(name string) bool {
	name = strings.ToLower(name)
	if notSecret[name] {
		return false
	}
	if secretExact[name] || secretExt[strings.TrimPrefix(path.Ext(name), ".")] {
		return true
	}
	if !strings.HasPrefix(name, ".env.") && !strings.HasPrefix(name, "login data") && !strings.HasSuffix(name, ".json") && !strings.HasSuffix(name, ".txt") {
		return false
	}
	for _, pat := range secretPattern {
		if ok, _ := path.Match(pat, name); ok {
			return true
		}
	}
	return false
}

// Fence は「スマホに見せてよいパス」を決める唯一の場所。
type Fence struct {
	home   string
	roots  []string
	hidden []string // ホーム直下の隠しフォルダのうち、例外として見せる絶対パス
	blocks []string // mado 自身の鍵など、必ず隠す絶対パス
}

func within(p, dir string) bool {
	return dir != "" && (p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/"))
}

func (f *Fence) isRoot(p string) bool {
	for _, r := range f.roots {
		if p == r {
			return true
		}
	}
	return false
}

func (f *Fence) check(p string) error {
	root := ""
	for _, r := range f.roots {
		if within(p, r) && len(r) > len(root) {
			root = r
		}
	}
	if root == "" {
		return errOutside
	}
	for _, b := range f.blocks {
		if within(p, b) {
			return errSecret
		}
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
	if rel == "" {
		return nil
	}
	for _, part := range strings.Split(rel, "/") {
		if isSecretName(part) {
			return errSecret
		}
	}
	if root == f.home && strings.HasPrefix(rel, ".") {
		for _, h := range f.hidden {
			if within(p, h) || within(h, p) {
				return nil
			}
		}
		return errSecret
	}
	return nil
}

// Node は検査を通ったファイルかフォルダ。real はリンクを解決した実体のパス。
type Node struct {
	path string
	real string
	info fs.FileInfo
}

func (f *Fence) Resolve(p string) (*Node, error) {
	if !filepath.IsAbs(p) || strings.ContainsRune(p, 0) {
		return nil, errOutside
	}
	p = filepath.Clean(p)
	if err := f.check(p); err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return nil, err
	}
	if err := f.check(real); err != nil {
		return nil, err
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	// 名前付きパイプやデバイスは、開くだけで止まることがある。
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, errOutside
	}
	return &Node{path: p, real: real, info: info}, nil
}
