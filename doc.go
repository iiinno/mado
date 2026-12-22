package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/unicode"
)

const (
	maxWhole   = 512 << 10 // 一度に全体を送る上限。超えたら分割して送る
	chunkBytes = 192 << 10 // 分割して送るときの1回分
	maxRows    = 2000
)

// Doc は1つのファイルを表示するのに必要なものすべて。中身の形は Kind で決まる。
type Doc struct {
	Path    string    `json:"p"`
	Kind    Kind      `json:"k"`
	Size    int64     `json:"s"`
	Time    int64     `json:"t"`
	Version string    `json:"v"`
	HTML    string    `json:"html,omitempty"`
	TOC     []Heading `json:"toc,omitempty"`
	Lines   int       `json:"lines,omitempty"`
	View    string    `json:"view,omitempty"`  // html を隔離して開くURL
	Site    string    `json:"site,omitempty"`  // そのHTMLにとっての一番上のURL
	Page    string    `json:"page,omitempty"`  // フォルダをサイトとして開くときの入り口
	Chunk   *Chunk    `json:"chunk,omitempty"` // 大きなテキストの最初の1回分
	Note    string    `json:"note,omitempty"`
	Entries []Hit     `json:"ls,omitzero"`
	Hidden  int       `json:"hidden,omitempty"`
	Servers []Live    `json:"servers,omitempty"` // このフォルダで動いている開発サーバー
	Scripts []Script  `json:"scripts,omitempty"` // package.json に書いてある、動かせる命令
}

type Chunk struct {
	HTML string `json:"html"`
	From int64  `json:"from"`
	To   int64  `json:"to"`
	Size int64  `json:"size"`
}

func fileVersion(info fs.FileInfo) string {
	return fmt.Sprintf("%x-%x", info.ModTime().UnixNano(), info.Size())
}

// version は中身が変わったかを調べる印。フォルダは、直下の項目の更新も含める。
func (s *Server) version(n *Node) string {
	if !n.info.IsDir() {
		v := fileVersion(n.info)
		if kindOf(n.path) == KHTML {
			if page, _ := s.sitePage(n, false); page != nil {
				v += fmt.Sprintf(".%d", s.parts.version(s.viewScope(page.path)))
			}
		}
		return v
	}
	entries, _, _ := s.list(n)
	return dirVersion(entries)
}

func dirVersion(entries []Hit) string {
	h := fnv.New64a()
	for _, e := range entries {
		fmt.Fprintf(h, "%s|%d|%d\n", e.Path, e.Time, e.Size)
	}
	return fmt.Sprintf("%x", h.Sum64())
}

// list はフォルダの中身を返す。見せない項目は件数だけを数える。
func (s *Server) list(n *Node) (entries []Hit, hidden int, err error) {
	items, err := os.ReadDir(n.real)
	if err != nil {
		return nil, 0, err
	}
	entries = make([]Hit, 0, len(items))
	for _, it := range items {
		full := n.path + "/" + it.Name()
		var info fs.FileInfo
		var err error
		if it.Type()&fs.ModeSymlink != 0 {
			var c *Node
			if c, err = s.fence.Resolve(full); err == nil {
				info = c.info
			}
		} else if err = s.fence.check(full); err == nil {
			info, err = it.Info()
		}
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			hidden++
			continue
		}
		k := KDir
		if !info.IsDir() {
			k = kindOf(it.Name())
		}
		entries = append(entries, Hit{Path: full, Kind: k, Time: info.ModTime().UnixMilli(), Size: info.Size()})
	}
	return entries, hidden, nil
}

// decodeText は文字コードを判定してUTF-8にする。日本語のCSVや古い文書に多い Shift_JIS と EUC-JP も読む。
func decodeText(b []byte) (string, bool) {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		b = b[3:]
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}), bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		if out, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(b); err == nil {
			return string(out), true
		}
	}
	if bytes.IndexByte(b[:min(len(b), 8192)], 0) >= 0 {
		return "", false
	}
	if utf8.Valid(b) {
		return string(b), true
	}
	// 切れ目で途切れた末尾の1文字だけが不正なら、UTF-8とみなす。
	if i := bytes.IndexFunc(b, func(r rune) bool { return r == utf8.RuneError }); i > len(b)-utf8.UTFMax {
		return string(b[:i]), true
	}
	best, bad := "", len(b)
	for _, enc := range []encoding.Encoding{japanese.ShiftJIS, japanese.EUCJP} {
		out, _ := enc.NewDecoder().Bytes(b)
		if n := bytes.Count(out, []byte("\uFFFD")); n < bad {
			best, bad = string(out), n
		}
	}
	if bad*50 > len(b) {
		return strings.ToValidUTF8(string(b), "\uFFFD"), true
	}
	return best, true
}

func isBinary(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 8192)
	n, _ := io.ReadFull(f, head)
	_, ok := decodeText(head[:n])
	return !ok
}

func (s *Server) buildDoc(n *Node, source, ja bool) (*Doc, error) {
	d := &Doc{Path: n.path, Size: n.info.Size(), Time: n.info.ModTime().UnixMilli()}
	if n.info.IsDir() {
		d.Kind = KDir
		var err error
		if d.Entries, d.Hidden, err = s.list(n); err != nil {
			return nil, err
		}
		d.Version = dirVersion(d.Entries)
		if p, raw := s.pageOf(n.real); !raw && p != "" {
			d.Page = n.path + strings.TrimPrefix(p, n.real)
		}
		return d, nil
	}
	d.Version = s.version(n)
	d.Kind = kindOf(filepath.Base(n.path))

	switch d.Kind {
	case KImage, KVideo, KAudio, KPDF:
		return d, nil
	case KHTML:
		if !source {
			page, note := s.sitePage(n, ja)
			if d.Note = note; page != nil {
				src, _ := os.ReadFile(page.real)
				t := s.openSite(page.path, s.viewScope(page.path), s.token(page.path), src)
				d.View, d.Site = s.viewURL(page), t.token+escape(t.root)
			}
			return d, nil
		}
	case KOther:
		return d, nil
	default:
		if isBinary(n.real) {
			d.Kind = KOther
			return d, nil
		}
	}

	if d.Size > maxWhole {
		c, err := readChunk(n, 0, n.info.Size())
		d.Chunk = c
		return d, err
	}
	raw, err := os.ReadFile(n.real)
	if err != nil {
		return nil, err
	}
	src, _ := decodeText(raw)
	name := filepath.Base(n.path)
	switch {
	case d.Kind == KMd && !source:
		snap := s.index.Current()
		d.HTML, d.TOC, err = renderMarkdown([]byte(src), links{names: s.names, dir: filepath.Dir(n.path), ja: ja,
			note: func(t string) string { return snap.FindNote(t, n.path) },
			exist: func(p string) (Kind, bool) {
				if t, err := s.fence.Resolve(p); err != nil {
					return "", false
				} else if t.info.IsDir() {
					return KDir, true
				}
				return kindOf(filepath.Base(p)), true
			}})
		return d, err
	case d.Kind == KTable && !source:
		if t, rows, ok := tableHTML(src, extOf(name) == "tsv"); ok {
			d.HTML, d.Lines = t, rows
			if rows > maxRows {
				d.Note = trf(ja, "%d行のうち先頭%d行を表示しています", rows, maxRows)
			}
			return d, nil
		}
		d.Note = tr(ja, "表として読めないため、文字で表示しています")
	case extOf(name) == "json" && !source && strings.Count(src, "\n") < 3 && len(src) > 200:
		var out bytes.Buffer
		if json.Indent(&out, []byte(src), "", "  ") == nil {
			src = out.String()
			d.Note = tr(ja, "1行のJSONを整形して表示しています")
		}
	}
	if d.Kind == KMd || d.Kind == KHTML || d.Kind == KTable {
		d.Kind = KCode
	}
	d.HTML, d.Lines = codeHTML(src, name, 1)
	return d, nil
}

func tableHTML(src string, tabs bool) (string, int, bool) {
	r := csv.NewReader(strings.NewReader(src))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	if tabs {
		r.Comma = '\t'
	}
	var b strings.Builder
	rows := 0
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", 0, false
		}
		rows++
		if rows > maxRows {
			continue
		}
		cell := "td"
		if rows == 1 {
			b.WriteString("<table class=\"sheet\"><thead>")
			cell = "th"
		}
		b.WriteString("<tr>")
		for _, f := range rec {
			b.WriteString("<" + cell)
			if cell == "td" && isNumber(f) {
				b.WriteString(` class="num"`)
			}
			b.WriteString(">" + html.EscapeString(f) + "</" + cell + ">")
		}
		b.WriteString("</tr>")
		if rows == 1 {
			b.WriteString("</thead><tbody>")
		}
	}
	if rows == 0 {
		return "", 0, false
	}
	return b.String() + "</tbody></table>", rows, true
}

func isNumber(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	digits := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case strings.ContainsRune("+-.,eE%", r):
		default:
			return false
		}
	}
	return digits > 0
}

// readChunk は大きなテキストの [from, end) を最大1回分、行の切れ目に合わせて読む。
// 収まらないときは from から先を返す。from が負なら end で終わる1回分を返す(末尾や、手前の部分に使う)。
func readChunk(n *Node, from, end int64) (*Chunk, error) {
	f, err := os.Open(n.real)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	size := n.info.Size()
	end = min(end, size)
	backward := from < 0
	if backward {
		from = max(0, end-chunkBytes)
	}
	from = min(from, end)
	buf := make([]byte, min(chunkBytes, end-from))
	got, err := f.ReadAt(buf, from)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	buf = buf[:got]
	if backward && from > 0 {
		if nl := bytes.IndexByte(buf, '\n'); nl >= 0 && nl+1 < len(buf) {
			from += int64(nl + 1)
			buf = buf[nl+1:]
		}
	}
	if from+int64(len(buf)) < end {
		if nl := bytes.LastIndexByte(buf, '\n'); nl > 0 {
			buf = buf[:nl+1]
		} else {
			// 改行のない長い行は、文字の途中で切らない。
			for range utf8.UTFMax - 1 {
				if r, w := utf8.DecodeLastRune(buf); r != utf8.RuneError || w != 1 {
					break
				}
				buf = buf[:len(buf)-1]
			}
		}
	}
	src, _ := decodeText(buf)
	body, _ := codeHTML(src, "", 0)
	return &Chunk{HTML: body, From: from, To: from + int64(len(buf)), Size: size}, nil
}
