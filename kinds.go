package main

import (
	"path/filepath"
	"strings"
)

// Kind は表示方法の種類。一覧のアイコン、絞り込み、ビューアの選択がすべてこれに従う。
type Kind string

const (
	KDir   Kind = "dir"
	KMd    Kind = "md"
	KHTML  Kind = "html"
	KCode  Kind = "code"
	KText  Kind = "text"
	KTable Kind = "table"
	KImage Kind = "image"
	KVideo Kind = "video"
	KAudio Kind = "audio"
	KPDF   Kind = "pdf"
	KOther Kind = "other"
)

var extKinds = func() map[string]Kind {
	m := map[string]Kind{}
	for k, exts := range map[Kind]string{
		KMd:    "md markdown mdx mdown",
		KHTML:  "html htm xhtml",
		KTable: "csv tsv",
		KImage: "png jpg jpeg webp gif avif svg bmp ico",
		KVideo: "mp4 m4v webm mov mkv ogv",
		KAudio: "mp3 m4a aac wav ogg oga opus flac",
		KPDF:   "pdf",
		KText:  "txt log text out err srt vtt ass ndjson jsonl",
		KCode: "go rs py pyi js mjs cjs jsx ts mts cts tsx java kt kts c h cc cpp hpp cs swift rb php lua dart zig sh bash zsh fish ps1 " +
			"json jsonc json5 yaml yml toml ini conf cfg xml css scss less sql graphql proto vue svelte astro tex bib r jl hs ex exs erl clj scala " +
			"gradle cmake mk nix tf diff patch dockerfile service timer desktop canvas base ipynb gcode ino v sv vhd",
		KOther: "zip 7z gz xz zst bz2 tar rar jar aar apk exe dll so o a class bin dat iso img dmg deb rpm whl pyc woff woff2 ttf otf " +
			"docx xlsx pptx doc xls ppt odt ods odp db sqlite sqlite3 pt pth onnx safetensors gguf npy npz pkl parquet blend stl dxf psd ai wasm heic",
	} {
		for _, e := range strings.Fields(exts) {
			m[e] = k
		}
	}
	return m
}()

func extOf(name string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
}

// kindOf は名前だけで決める。拡張子がないファイルは、開いたときに中身で text か other に決まる。
func kindOf(name string) Kind {
	if k, ok := extKinds[extOf(name)]; ok {
		return k
	}
	switch strings.ToLower(name) {
	case "dockerfile", "makefile", "justfile", "pkgbuild", ".gitignore", ".bashrc", ".zshrc":
		return KCode
	}
	return KText
}

// isMedia は、文字として読むもの以外。画像、動画、音声、PDF、表と、madoの知らない拡張子を指す。
func isMedia(name string) bool {
	switch extKinds[extOf(name)] {
	case KMd, KHTML, KCode, KText:
		return false
	}
	return extOf(name) != "" && kindOf(name) != KCode
}

// generated は、AIや道具が大量に書き換えるだけで人が読まないファイル。「最近」から外す。
func generated(name string) bool {
	switch strings.ToLower(name) {
	case "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "cargo.lock", "go.sum", "uv.lock", "bun.lock", "cachedir.tag":
		return true
	}
	switch extOf(name) {
	case "log", "jsonl", "ndjson", "lock", "map", "pid", "tmp", "tsbuildinfo", "sum", "d", "rmeta", "rlib":
		return true
	}
	return strings.HasSuffix(name, ".d.ts") || strings.HasSuffix(name, ".min.js")
}
