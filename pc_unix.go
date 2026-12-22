//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// viaShell は、端末を開いたときと同じ PATH で動かすため、利用者のシェルを通す。命令の名前は引数として渡し、シェルには解釈させない
func viaShell(shell, flags, manager, script string) *exec.Cmd {
	line := `exec "$0" run "$1"`
	if filepath.Base(shell) == "fish" {
		line = `exec $argv[1] run $argv[2]`
	}
	return exec.Command(shell, flags, line, manager, script)
}

func linkPath() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin", "mado"), err
}

// command は、どのフォルダからでも mado と打てるようにする。
func command(dir string) error {
	bin, err := linkPath()
	if err != nil {
		return err
	}
	own := program(dir)
	if to, err := os.Readlink(bin); err == nil && to == own {
		return reachable(bin)
	}
	if _, err := os.Lstat(bin); err == nil {
		fmt.Printf(tr(cliJa(), "- %s がすでにあるので、mado コマンドは置きませんでした。%s を使ってください\n"), bin, own)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return err
	}
	if err := os.Symlink(own, bin); err != nil {
		return err
	}
	return reachable(bin)
}

func reachable(bin string) error {
	if _, err := exec.LookPath("mado"); err != nil {
		fmt.Printf(tr(cliJa(), "- mado と打って使うには、シェルの設定に export PATH=\"%s:$PATH\" を足してください\n"), filepath.Dir(bin))
	}
	return nil
}

func removeCommand(dir string) error {
	bin, err := linkPath()
	if err != nil {
		return err
	}
	if to, err := os.Readlink(bin); err != nil || to != program(dir) {
		return nil
	}
	if err := os.Remove(bin); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func prepareConsole() {}
