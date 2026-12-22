package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// PC は、同じPCで動いている mado サーバーへの口。
type PC struct{ listen, key string }

func newPC(dir string, c *Config) (*PC, error) {
	key, err := os.ReadFile(filepath.Join(dir, "data", "key"))
	if err != nil {
		return nil, fmt.Errorf("mado setup がまだ済んでいません: %w", err)
	}
	return &PC{c.Listen, (&Server{key: key}).pcKey()}, nil
}

func (pc *PC) call(limit time.Duration, name string, in, out any) error {
	var body io.Reader
	method := "GET"
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		method, body = "POST", bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "http://"+pc.listen+"/pc/"+name, body)
	if err != nil {
		return err
	}
	req.Header.Set(pcHeader, pc.key)
	res, err := (&http.Client{Timeout: limit}).Do(req)
	if err != nil {
		return fmt.Errorf("mado が動いていません。systemctl --user start mado で始めてください (%w)", err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return errors.New(strings.TrimSpace(string(b)))
	}
	return json.Unmarshal(b, out)
}

const askWait = 100 // 秒。AIのCLIがコマンドを打ち切る時間(多くは2分)より短くする

// ask は、質問と案をスマホに出し、答えを標準出力に書く。wants が false なら、見せるだけで待たない。
func ask(pc *PC, args []string, wants bool, out io.Writer) error {
	c, wait, texts := Card{Ask: wants, Job: os.Getenv("CLAUDE_CODE_SESSION_ID")}, askWait, []string{}
	c.Dir, _ = os.Getwd()
	add := func(name, path string) error {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		c.Items = append(c.Items, Item{Name: name, Path: abs})
		return nil
	}
	// どのAIも同じ順で書くとは限らないので、-o などは文の前でも後ろでも受け取る
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			if i++; i < len(args) {
				return args[i]
			}
			return ""
		}
		switch strings.TrimLeft(a, "-") {
		case "o":
			v := next()
			name, path, ok := strings.Cut(v, "=")
			if _, err := os.Stat(path); ok && err == nil {
				if err := add(name, path); err != nil {
					return err
				}
			} else {
				c.Items = append(c.Items, Item{Name: v})
			}
			continue
		case "t":
			n, err := strconv.Atoi(next())
			if err != nil {
				return errors.New("-t には秒数を書いてください。0 なら、答えが届くまで待ちます")
			}
			wait = n
			continue
		case "many":
			c.Many = true
			continue
		case "m":
			texts = append(texts, next())
			continue
		}
		if _, err := os.Stat(a); err == nil {
			if err := add("", a); err != nil {
				return err
			}
		} else if strings.ContainsAny(filepath.Ext(a), " 　。、?？") || !strings.Contains(a, "/") && filepath.Ext(a) == "" {
			texts = append(texts, a)
		} else {
			return fmt.Errorf("%s が見つかりません", a)
		}
	}
	c.Text = strings.TrimSpace(strings.Join(texts, "\n"))
	if c.Text == "" {
		if wants || len(c.Items) == 0 {
			return errors.New("聞きたいことを書いてください。例: mado ask \"どの案がいいですか\" a.html b.html")
		}
		c.Text = "できました"
	}
	if err := pc.call(10*time.Second, "card", c, &c); err != nil {
		return err
	}
	if !wants {
		fmt.Fprintf(out, "スマホに出しました(%s)\n", c.ID)
		return nil
	}
	return waitAnswer(pc, c.ID, wait, out)
}

func waitAnswer(pc *PC, id string, sec int, out io.Writer) error {
	limit := time.Duration(0)
	if sec > 0 {
		limit = time.Duration(sec+10) * time.Second
	}
	var a *Answer
	if err := pc.call(limit, "wait?id="+url.QueryEscape(id)+"&t="+strconv.Itoa(sec), nil, &a); err != nil {
		return err
	}
	if a == nil {
		fmt.Fprintf(out, "まだ答えがありません。続けて待つ: mado wait %s\n", id)
		return nil
	}
	fmt.Fprintln(out, a)
	return nil
}
