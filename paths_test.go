package main

import (
	"os"
	"runtime"
	"testing"
)

func TestUnder(t *testing.T) {
	for _, c := range []struct {
		dir, p, rest string
		ok           bool
	}{
		{"/a", "/a/b/c", "b/c", true}, {"/a", "/a", "", true}, {"/a", "/ab", "", false}, {"/a/b", "/a", "", false}, {"/", "/x/y", "x/y", true},
		{"C:/", "C:/x", "x", true}, {"C:/", "C:/", "", true}, {"C:/Users/me", "C:/Users/me/a.md", "a.md", true}, {"C:/a", "D:/a", "", false}, {"", "/a", "", false},
	} {
		if rest, ok := under(c.dir, c.p); ok != c.ok || ok && rest != c.rest {
			t.Errorf("under(%q, %q) = %q, %v", c.dir, c.p, rest, ok)
		}
	}
	if in("C:/", "a") != "C:/a" || in("/", "a") != "/a" || in("/a", "b") != "/a/b" {
		t.Error("区切りが重なった")
	}
}

// 大文字と小文字を区別しないOSで、綴りを変えても鍵は読めない
func TestFenceIgnoresCase(t *testing.T) {
	defer func(was bool, home []string) { foldCase, privateHome = was, home }(foldCase, privateHome)
	foldCase, privateHome = true, []string{"Library", "AppData"}
	f := &Fence{home: "/Users/me", roots: []string{"/Users/me", "/tmp"}, real: []string{"/Users/me", "/private/tmp"}, hidden: []string{"/Users/me/Library/Notes"}, blocks: []string{"/Users/me/opt/mado/data"}}
	for _, p := range []string{"/Users/me/opt/mado/DATA/key", "/users/ME/.SSH/config", "/Users/me/p/.ENV", "/Users/me/p/.\u017fecrets/a", "/Users/me/p/id_r\u017fa", "/Users/me/p/.g\u200cit/config", "/Users/me/p/a.\u212aey",
		"/Users/me/library/Mail/a", "/Users/me/APPDATA/x", "/Users/me/NTUSER.DAT"} {
		if err := f.check(f.named(p)); err == nil {
			t.Errorf("%q が読める", p)
		}
	}
	for p, want := range map[string]string{"/users/me/P/a.md": "/Users/me/P/a.md", "/private/tmp/x/a.log": "/tmp/x/a.log", "/Private/TMP": "/tmp", "/Users/me/Library/Notes/a.md": "/Users/me/Library/Notes/a.md"} {
		if got := f.named(p); got != want || f.check(got) != nil {
			t.Errorf("%s → %s (%v)、期待は %s", p, got, f.check(got), want)
		}
	}
	if f.check("/var/x") == nil {
		t.Error("範囲の外が読める")
	}
}

// 範囲や鍵の置き場がリンクの先にあっても、同じものとして扱う
func TestFenceFollowsRoots(t *testing.T) {
	home := tempDir(t)
	write(t, home+"/real/a.md", "a")
	write(t, home+"/real/mado/data/key", "k")
	if err := os.Symlink(home+"/real", home+"/link"); err != nil {
		t.Skip(err)
	}
	f := newFence(home+"/real/mado", &Config{Roots: []string{home + "/link"}}, home+"/none")
	for _, p := range []string{home + "/link/a.md", home + "/real/a.md"} {
		if n, err := f.Resolve(p); err != nil || n.path != home+"/link/a.md" {
			t.Errorf("%s: %+v %v", p, n, err)
		}
	}
	for _, p := range []string{home + "/link/mado/data/key", home + "/real/mado/data/key"} {
		if _, err := f.Resolve(p); err == nil {
			t.Errorf("鍵が読める: %s", p)
		}
	}
}

func TestDriveURL(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("ドライブがあるのはWindowsだけ")
	}
	n := Names{"C:/Users/me", "C:/Users/me/p"}
	for p, want := range map[string]string{"D:/x/a b.md": "/f/D%3A/x/a%20b.md", "C:/Users/me/p/web/b.go": "/web/b.go", "C:/Users/me/d.md": "/~/d.md", "D:/": "/f/D%3A/"} {
		if got := n.URL(p, 3); got != want+":3" {
			t.Errorf("%s → %s、期待は %s", p, got, want)
		}
		if got, _ := n.Path("/f/D%3A"); got != "D:/" {
			t.Errorf("ドライブだけのURL: %s", got)
		}
		if got, line := n.Path(want + ":3"); got != p || line != 3 {
			t.Errorf("%s → %s:%d、期待は %s", want, got, line, p)
		}
	}
}
