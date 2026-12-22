package main

import (
	"html"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

const (
	maxHighlight = 400 << 10 // これより大きいコードは色分けせず、文字だけを出す
	linesPerBlk  = 80        // 画面外の描画を省く単位
)

// tokenClass は字句の種類を、CSSで色を付ける9種類にまとめる。
func tokenClass(t chroma.TokenType) string {
	switch {
	case t.InCategory(chroma.Comment):
		return "c"
	case t == chroma.KeywordType:
		return "t"
	case t.InCategory(chroma.Keyword):
		return "k"
	case t.InSubCategory(chroma.LiteralString):
		return "s"
	case t.InCategory(chroma.Literal):
		return "n"
	case t == chroma.NameFunction, t == chroma.NameFunctionMagic:
		return "f"
	case t == chroma.NameClass, t == chroma.NameBuiltin, t == chroma.NameNamespace, t == chroma.NameException:
		return "t"
	case t == chroma.NameTag, t == chroma.NameDecorator:
		return "k"
	case t == chroma.NameAttribute, t == chroma.NameProperty:
		return "a"
	case t == chroma.GenericInserted:
		return "ins"
	case t == chroma.GenericDeleted:
		return "del"
	case t == chroma.GenericHeading, t == chroma.GenericSubheading:
		return "f"
	}
	return ""
}

func writeToken(b *strings.Builder, t chroma.Token) {
	v := strings.TrimSuffix(t.Value, "\n")
	if v == "" {
		return
	}
	if c := tokenClass(t.Type); c != "" {
		b.WriteString(`<i class="`)
		b.WriteString(c)
		b.WriteString(`">`)
		b.WriteString(html.EscapeString(v))
		b.WriteString("</i>")
		return
	}
	b.WriteString(html.EscapeString(v))
}

func tokenLines(src string, lexer chroma.Lexer) [][]chroma.Token {
	if lexer != nil && len(src) <= maxHighlight {
		if it, err := chroma.Coalesce(lexer).Tokenise(nil, src); err == nil {
			return chroma.SplitTokensIntoLines(it.Tokens())
		}
	}
	lines := strings.Split(strings.TrimSuffix(src, "\n"), "\n")
	out := make([][]chroma.Token, len(lines))
	for i, l := range lines {
		out[i] = []chroma.Token{{Type: chroma.Text, Value: l}}
	}
	return out
}

// codeHTML は行番号付きの全画面表示用。80行ごとに区切り、ブラウザが見える範囲だけを描けるようにする。
func codeHTML(src, name string, first int) (string, int) {
	lines := tokenLines(src, lexers.Match(name))
	var b strings.Builder
	b.Grow(len(src) * 2)
	for i, l := range lines {
		if i%linesPerBlk == 0 {
			if i > 0 {
				b.WriteString("</div>")
			}
			n := min(linesPerBlk, len(lines)-i)
			b.WriteString(`<div class="blk" style="--n:` + strconv.Itoa(n) + `">`)
		}
		b.WriteString(`<div class="l"`)
		if first > 0 {
			b.WriteString(` data-n="` + strconv.Itoa(first+i) + `"`)
		}
		b.WriteString(`>`)
		mark := b.Len()
		for _, t := range l {
			writeToken(&b, t)
		}
		if b.Len() == mark {
			b.WriteString("\n")
		}
		b.WriteString("</div>")
	}
	b.WriteString("</div>")
	return b.String(), len(lines)
}

// snippetHTML は Markdown の中のコードブロック用。
func snippetHTML(src, lang string) string {
	var lexer chroma.Lexer
	if lang != "" {
		lexer = lexers.Get(lang)
	}
	var b strings.Builder
	for i, l := range tokenLines(src, lexer) {
		if i > 0 {
			b.WriteByte('\n')
		}
		for _, t := range l {
			writeToken(&b, t)
		}
	}
	return b.String()
}
