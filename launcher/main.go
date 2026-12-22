//go:build windows

// mado-serve は、Windowsにログインしたときに始まり、窓を出さずに mado serve を動かし続ける。
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const noWindow, maxLog = 0x08000000, 1 << 20

func main() {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	bin := filepath.Dir(exe)
	file := filepath.Join(filepath.Dir(bin), "data", "mado.log")
	for {
		if info, err := os.Stat(file); err == nil && info.Size() > maxLog {
			_ = os.Remove(file)
		}
		log, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			os.Exit(1)
		}
		cmd := exec.Command(filepath.Join(bin, "mado.exe"), "serve")
		cmd.Stdout, cmd.Stderr = log, log
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow}
		if err := cmd.Run(); err != nil {
			_, _ = log.WriteString(time.Now().Format(time.DateTime) + " " + err.Error() + "\n")
		}
		log.Close()
		time.Sleep(2 * time.Second)
	}
}
