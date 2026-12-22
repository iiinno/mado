package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

func hasJapanese(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han) ||
			(r >= 0x3000 && r <= 0x303f) || (r >= 0xff00 && r <= 0xffef) {
			return true
		}
	}
	return false
}

// web/ の t("…") と index.html の固定文がすべて web/en.js にあり、訳に日本語が残っていないこと。
func TestWebTranslations(t *testing.T) {
	raw, err := os.ReadFile("web/en.js")
	if err != nil {
		t.Fatal(err)
	}
	// en.js の「"鍵": 値」をすべて取り出す
	entryRe := regexp.MustCompile(`(?m)^\s*"((?:\\.|[^"\\])*)"\s*:\s*(.+?),?\s*$`)
	en := map[string]string{}
	for _, m := range entryRe.FindAllStringSubmatch(string(raw), -1) {
		key, err := strconv.Unquote(`"` + m[1] + `"`)
		if err != nil {
			t.Fatalf("web/en.js の鍵を読めない: %q (%v)", m[1], err)
		}
		en[key] = m[2]
		if hasJapanese(m[2]) {
			t.Errorf("web/en.js の訳に日本語が残っている: %q -> %s", key, m[2])
		}
	}
	if len(en) == 0 {
		t.Fatal("web/en.js に項目がない")
	}

	// web/*.js の t("...") をすべて確認する
	callRe := regexp.MustCompile(`\bt\("((?:\\.|[^"\\])*)"`)
	files, err := filepath.Glob("web/*.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if filepath.Base(f) == "en.js" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range callRe.FindAllStringSubmatch(string(b), -1) {
			key, err := strconv.Unquote(`"` + m[1] + `"`)
			if err != nil {
				t.Fatalf("%s の鍵を読めない: %q", f, m[1])
			}
			if _, ok := en[key]; !ok {
				t.Errorf("%s の t(%q) が web/en.js にない", f, key)
			}
		}
	}

	// index.html の aria-label / placeholder の日本語もすべて web/en.js にあること
	htmlBytes, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	attrRe := regexp.MustCompile(`(?:aria-label|placeholder)="([^"]+)"`)
	for _, m := range attrRe.FindAllStringSubmatch(string(htmlBytes), -1) {
		if hasJapanese(m[1]) {
			if _, ok := en[m[1]]; !ok {
				t.Errorf("web/index.html の %q が web/en.js にない", m[1])
			}
		}
	}
}

// Go の tr / trf の鍵がすべて enText にあり、訳に日本語が残っていないこと。
func TestGoTranslations(t *testing.T) {
	for k, v := range enText {
		if hasJapanese(v) {
			t.Errorf("lang.go の訳に日本語が残っている: %q -> %q", k, v)
		}
	}
	if n := len(enText[guide]); n > 512 {
		t.Errorf("英語の guide が 512 文字を超えている: %d", n)
	}
	// 定数名→値 (guide, pageGuide 等)
	consts := map[string]string{"guide": guide, "pageGuide": pageGuide}

	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok || (id.Name != "tr" && id.Name != "trf") || len(call.Args) < 2 {
				return true
			}
			switch arg := call.Args[1].(type) {
			case *ast.BasicLit:
				key, err := strconv.Unquote(arg.Value)
				if err != nil {
					t.Errorf("%s: 文字列を読めない: %s", name, arg.Value)
					return true
				}
				if _, ok := enText[key]; !ok {
					t.Errorf("%s: %s(%q) が lang.go の enText にない", name, id.Name, key)
				}
			case *ast.Ident:
				if val, ok := consts[arg.Name]; ok {
					if _, ok := enText[val]; !ok {
						t.Errorf("%s: %s(%s) が lang.go の enText にない", name, id.Name, arg.Name)
					}
				}
			}
			return true
		})
	}
}

func TestLanguageDetection(t *testing.T) {
	for h, want := range map[string]bool{
		"":                           false,
		"en-US,en;q=0.9":             false,
		"en-US,en;q=0.9,ja;q=0.8":    false,
		"ja":                         true,
		"ja-JP,ja;q=0.9,en-US;q=0.8": true,
		"en-US;q=0.8, ja;q=0.9":      true,
		"fr-FR,fr;q=0.9":             false,
	} {
		if got := isJaHeader(h); got != want {
			t.Errorf("isJaHeader(%q) = %v, 期待 %v", h, got, want)
		}
	}

	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "ja_JP.UTF-8")
	if !cliJa() {
		t.Error("LANG=ja_JP.UTF-8 で日本語にならない")
	}
	t.Setenv("LC_ALL", "C")
	if cliJa() {
		t.Error("LC_ALL=C が LANG を上書きしていない")
	}
}

func TestHTTPByLanguage(t *testing.T) {
	home, srv, h := setup(t)
	srv.places = []Place{{Name: "ホーム", Path: home}}
	write(t, home+"/p/alert.md", "---\nnested:\n  a: 1\n---\n> [!NOTE]\n> hello\n")

	// HTML lang と Vary
	wEn := get(h, "/", "Accept-Language", "en-US")
	wJa := get(h, "/", "Accept-Language", "ja-JP")
	if !strings.Contains(wEn.Body.String(), `<html lang="en">`) || wEn.Header().Get("Vary") != "Accept-Language" {
		t.Errorf("英語の index.html がおかしい: %q", wEn.Header().Get("Vary"))
	}
	if !strings.Contains(wJa.Body.String(), `<html lang="ja">`) {
		t.Error("日本語の index.html の lang が変わっている")
	}

	// manifest
	mEn := get(h, "/manifest.webmanifest", "Accept-Language", "en-US")
	mJa := get(h, "/manifest.webmanifest", "Accept-Language", "ja-JP")
	if !strings.Contains(mEn.Body.String(), `"lang": "en"`) || hasJapanese(mEn.Body.String()) {
		t.Errorf("英語の manifest に日本語が残っている: %s", mEn.Body)
	}
	if !strings.Contains(mJa.Body.String(), `"PCのファイルを開く窓"`) {
		t.Errorf("日本語の manifest が変わっている: %s", mJa.Body)
	}

	// /api/home のホーム名
	var homeEn, homeJa struct{ Names map[string]string }
	_ = json.Unmarshal(get(h, "/api/home", "Accept-Language", "en-US").Body.Bytes(), &homeEn)
	_ = json.Unmarshal(get(h, "/api/home", "Accept-Language", "ja-JP").Body.Bytes(), &homeJa)
	if homeEn.Names[home] != "Home" || homeJa.Names[home] != "ホーム" {
		t.Errorf("ホーム名: en=%q ja=%q", homeEn.Names[home], homeJa.Names[home])
	}

	// Markdown の注意書き・プロパティ
	var docEn, docJa Doc
	_ = json.Unmarshal(get(h, "/api/doc?p="+url.QueryEscape(home+"/p/alert.md"), "Accept-Language", "en-US").Body.Bytes(), &docEn)
	_ = json.Unmarshal(get(h, "/api/doc?p="+url.QueryEscape(home+"/p/alert.md"), "Accept-Language", "ja-JP").Body.Bytes(), &docJa)
	if !strings.Contains(docEn.HTML, `data-title="Note"`) || !strings.Contains(docEn.HTML, `<summary>Properties</summary>`) {
		t.Errorf("英語の Markdown がおかしい: %s", docEn.HTML)
	}
	if !strings.Contains(docJa.HTML, `data-title="メモ"`) || !strings.Contains(docJa.HTML, `<summary>プロパティ</summary>`) {
		t.Errorf("日本語の Markdown がおかしい: %s", docJa.HTML)
	}

	// エラー文の言語
	errEn := get(h, "/api/doc?p="+url.QueryEscape(home+"/.ssh/id_ed25519"), "Accept-Language", "en-US").Body.String()
	errJa := get(h, "/api/doc?p="+url.QueryEscape(home+"/.ssh/id_ed25519"), "Accept-Language", "ja-JP").Body.String()
	if hasJapanese(errEn) || !strings.Contains(errJa, "鍵や認証情報") {
		t.Errorf("エラー文: en=%q ja=%q", errEn, errJa)
	}
}
