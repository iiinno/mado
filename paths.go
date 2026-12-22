package main

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// ファイルの場所は、どのOSでも / で区切って持つ。WindowsのCドライブは C:/Users/me になる。

func clean(p string) string { return filepath.ToSlash(filepath.Clean(p)) }

func dirOf(p string) string { return filepath.ToSlash(filepath.Dir(p)) }

// in は、フォルダの直下の項目を指す。dir が / や C:/ でも、区切りを重ねない。
func in(dir, name string) string { return strings.TrimSuffix(dir, "/") + "/" + name }

func isTop(p string) bool { return dirOf(p) == p }

// foldCase は、大文字と小文字を区別しないファイルシステムを使うOSで真になる。
var foldCase = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

var folder = cases.Fold()

// fold は、OSが同じ名前とみなすものを同じ綴りにそろえる。見えない文字は、macOSの古い形式が読み飛ばす。
func fold(s string) string {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return folder.String(norm.NFD.String(strings.Map(func(r rune) rune {
				if unicode.Is(unicode.Cf, r) {
					return -1
				}
				return r
			}, s)))
		}
	}
	return strings.ToLower(s)
}

func samePath(a, b string) bool { return a == b || foldCase && fold(a) == fold(b) }

// under は、p が dir の中にあれば、dir から見た場所を返す。
func under(dir, p string) (string, bool) {
	if dir == "" {
		return "", false
	}
	dir = strings.TrimSuffix(dir, "/")
	depth := strings.Count(dir, "/")
	for at := 0; at <= len(p); at++ { // p のうち、dir と同じ深さまでを比べる
		if at < len(p) && p[at] != '/' {
			continue
		}
		if depth == 0 {
			return strings.TrimPrefix(p[at:], "/"), samePath(p[:at], dir)
		}
		depth--
	}
	return "", false
}

func within(p, dir string) bool { _, ok := under(dir, p); return ok }

var drive = regexp.MustCompile(`^/[A-Za-z]:(/|$)`)

// slash は、URLに置くために、場所を / で始める。Windowsでは /C:/Users/me になる。
func slash(p string) string { return "/" + strings.TrimPrefix(p, "/") }

// unslash は slash の逆。
func unslash(p string) string {
	if runtime.GOOS == "windows" && drive.MatchString(p) {
		if p = p[1:]; len(p) == 2 {
			p += "/" // D: だけでは、Dドライブの今のフォルダになる
		}
		return p
	}
	return p
}

// lower は、検索で比べるための綴り。macOSのファイル名は「が」を2文字に分けていることがある。
func lower(s string) string {
	if runtime.GOOS == "darwin" {
		s = norm.NFC.String(s)
	}
	return strings.ToLower(s)
}
