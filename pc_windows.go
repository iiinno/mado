package main

import (
	"encoding/binary"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	privateHome = []string{"AppData", "Application Data", "Local Settings", "Cookies"}
	tempRoots   []string
	tempHidden  = []string{"~/AppData/Local/Temp"}
)

const exeExt = ".exe"

// realPath は、OSが記録している綴りの、リンクをたどった先を返す。短い名前(PROGRA~1)や末尾の点も、ここで元の名前に戻る。
func realPath(p string) (string, error) {
	name, err := windows.UTF16PtrFromString(filepath.FromSlash(p))
	if err != nil {
		return "", err
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	h, err := windows.CreateFile(name, 0, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", &fs.PathError{Op: "open", Path: p, Err: err}
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1<<15)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || int(n) >= len(buf) {
		return "", &fs.PathError{Op: "resolve", Path: p, Err: cmpErr(err, syscall.ENAMETOOLONG)}
	}
	real := windows.UTF16ToString(buf[:n])
	if rest, ok := strings.CutPrefix(real, `\\?\UNC\`); ok {
		return clean(`\\` + rest), nil
	}
	return clean(strings.TrimPrefix(real, `\\?\`)), nil
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func trueCase(p string) string {
	if real, err := realPath(p); err == nil && samePath(real, p) {
		return real
	}
	return p
}

// plainPath は、装置の名前(NUL など)、別の流れ(a.txt:b)、末尾の点と空白を断る。Windowsはどれも別の名前として開く。
func plainPath(rel string) bool {
	if !filepath.IsLocal(rel) || strings.ContainsAny(rel, `:\`) {
		return false
	}
	for part := range strings.SplitSeq(rel, "/") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return true
}

func bundle(name string) bool { return name[0] == '$' }

func statIn(_ *os.File, d fs.DirEntry) (mtime, size int64, ok bool) {
	info, err := d.Info() // 一覧と一緒に届いているので、調べ直さない
	if err != nil {
		return 0, 0, false
	}
	return info.ModTime().UnixMilli(), info.Size(), true
}

func osLang() string {
	list, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil || len(list) == 0 {
		return ""
	}
	return list[0]
}

// userDir は、OneDrive などへ移した「ドキュメント」も見つける。
func userDir(kind string) string {
	id := map[string]*windows.KNOWNFOLDERID{"DOCUMENTS": windows.FOLDERID_Documents, "DOWNLOAD": windows.FOLDERID_Downloads, "PICTURES": windows.FOLDERID_Pictures}[kind]
	if id == nil {
		return ""
	}
	p, err := windows.KnownFolderPath(id, 0)
	if err != nil {
		return ""
	}
	return clean(p)
}

func toolPlaces(name string) (out []string) {
	for _, dir := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if dir != "" && name == "tailscale" {
			out = append(out, filepath.Join(dir, "Tailscale", "tailscale.exe"))
		}
	}
	return out
}

func browsers() (out []string) {
	for _, app := range []string{`Google\Chrome\Application\chrome.exe`, `Chromium\Application\chrome.exe`, `BraveSoftware\Brave-Browser\Application\brave.exe`, `Microsoft\Edge\Application\msedge.exe`} {
		for _, dir := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			if at := os.Getenv(dir); at != "" {
				out = append(out, filepath.Join(at, app))
			}
		}
	}
	return out
}

// ---- 動かしているもの ----

// group は、命令から始まったプロセスのまとまり。mado が終わると、中のものも終わる。
type group struct{ job windows.Handle }

var isProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

func spawn(cmd *exec.Cmd) (*group, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	g := &group{h}
	runtime.AddCleanup(g, func(h windows.Handle) { windows.CloseHandle(h) }, h)
	limit := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limit)), uint32(unsafe.Sizeof(limit))); err != nil {
		return nil, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(h, p)
		windows.CloseHandle(p)
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	return g, nil
}

func (g *group) stop() { g.kill() }
func (g *group) kill() { _ = windows.TerminateJobObject(g.job, 1) }
func (g *group) has(pid int) bool {
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var yes int32
	ok, _, _ := isProcessInJob.Call(uintptr(p), uintptr(g.job), uintptr(unsafe.Pointer(&yes)))
	return ok != 0 && yes != 0
}

func scriptCommand(manager, script string) (*exec.Cmd, error) {
	p, err := exec.LookPath(manager)
	if err != nil {
		return nil, err
	}
	return exec.Command(p, "run", script), nil
}

func cleanUpOnExit() {}

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// listening は、自分が起動したプロセスの待ち受けを調べる。ほかの人のプロセスは、作業フォルダを読めないので外れる。
func listening() ([]Port, error) {
	var out []Port
	dirs := map[uint32]string{}
	// 表の1行の長さと、その中での アドレス・ポート・プロセス番号 の位置
	for _, t := range []struct{ family, row, addr, size, port, pid int }{{windows.AF_INET, 24, 4, 4, 8, 20}, {windows.AF_INET6, 56, 0, 16, 20, 52}} {
		const listeners = 3 // TCP_TABLE_OWNER_PID_LISTENER
		size, buf := uint32(16<<10), []byte(nil)
		for {
			buf = make([]byte, size)
			code, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(t.family), listeners, 0)
			if code == 0 {
				break
			}
			if e := syscall.Errno(code); e != windows.ERROR_INSUFFICIENT_BUFFER {
				return nil, e
			}
		}
		for i := range int(binary.LittleEndian.Uint32(buf)) {
			row := buf[4+i*t.row:][:t.row]
			pid := binary.LittleEndian.Uint32(row[t.pid:])
			dir, ok := dirs[pid]
			if !ok {
				dir = cwdOf(pid)
				dirs[pid] = dir
			}
			if dir == "" {
				continue
			}
			ip, _ := netip.AddrFromSlice(row[t.addr:][:t.size])
			port := binary.BigEndian.Uint16(row[t.port:])
			out = append(out, Port{Port: int(port), Addr: connectable(netip.AddrPortFrom(ip, port)).String(), Dir: dir, ID: fmt.Sprintf("%d:%d", pid, port), Unit: unitWith(int(pid))})
		}
	}
	slices.SortStableFunc(out, func(a, b Port) int { return a.Port - b.Port })
	return slices.CompactFunc(out, func(a, b Port) bool { return a.Port == b.Port }), nil
}

// cwdOf は、プロセスの作業フォルダを、そのプロセスの記録(PEB)から読む。
func cwdOf(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	read := func(at uintptr, to unsafe.Pointer, size uintptr) bool {
		return at != 0 && windows.ReadProcessMemory(h, at, (*byte)(to), size, nil) == nil
	}
	var info windows.PROCESS_BASIC_INFORMATION
	if windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil) != nil {
		return ""
	}
	var params uintptr
	if !read(uintptr(unsafe.Pointer(info.PebBaseAddress))+unsafe.Offsetof(info.PebBaseAddress.ProcessParameters), unsafe.Pointer(&params), unsafe.Sizeof(params)) {
		return ""
	}
	var p windows.RTL_USER_PROCESS_PARAMETERS
	at := params + unsafe.Offsetof(p.CurrentDirectory)
	if params == 0 || !read(at, unsafe.Pointer(&p.CurrentDirectory), unsafe.Sizeof(p.CurrentDirectory)) {
		return ""
	}
	path := make([]uint16, p.CurrentDirectory.DosPath.Length/2)
	if len(path) == 0 || !read(uintptr(unsafe.Pointer(p.CurrentDirectory.DosPath.Buffer)), unsafe.Pointer(&path[0]), uintptr(len(path)*2)) {
		return ""
	}
	return clean(windows.UTF16ToString(path))
}

// ---- 導入 ----
// ログインすると、窓を出さない mado-serve.exe が始まり、サーバーを動かし続ける。

const runKey, runName, launcher = `Software\Microsoft\Windows\CurrentVersion\Run`, "mado", "mado-serve.exe"

func stopServer() { _, _ = run("taskkill", "/F", "/T", "/IM", launcher) }

func installService(dir string) error {
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
		return err
	}
	bin := filepath.Join(filepath.FromSlash(dir), "bin", launcher)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue(runName, `"`+bin+`"`); err != nil {
		return err
	}
	stopServer()
	cmd := exec.Command(bin)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func removeService() error {
	stopServer()
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(runName); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

func whyDown(dir string) string {
	return `Get-Content "` + filepath.Join(filepath.FromSlash(dir), "data", "mado.log") + `" -Tail 20`
}

// userPath は、利用者の PATH から bin を外し、add なら末尾に足す。
func userPath(bin string, add bool) (changed bool, err error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer k.Close()
	old, kind, err := k.GetStringValue("Path")
	if err != nil && err != registry.ErrNotExist {
		return false, err
	}
	list := slices.DeleteFunc(strings.Split(old, ";"), func(p string) bool { return p == "" || strings.EqualFold(p, bin) })
	if add {
		list = append(list, bin)
	}
	next := strings.Join(list, ";")
	if next == strings.Trim(old, ";") {
		return false, nil
	}
	if kind == registry.SZ {
		err = k.SetStringValue("Path", next)
	} else {
		err = k.SetExpandStringValue("Path", next)
	}
	if err == nil { // 開いているエクスプローラーに、変わったことを伝える
		name, _ := windows.UTF16PtrFromString("Environment")
		const everyone, settingChange, abortIfHung = 0xffff, 0x1a, 2
		_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(everyone, settingChange, 0, uintptr(unsafe.Pointer(name)), abortIfHung, 2000, 0)
	}
	return true, err
}

func command(dir string) error {
	bin := filepath.Join(filepath.FromSlash(dir), "bin")
	changed, err := userPath(bin, true)
	if err == nil && changed {
		fmt.Print(tr(cliJa(), "- mado と打って使えるのは、次に開く端末からです\n"))
	}
	return err
}

func removeCommand(dir string) error {
	_, err := userPath(filepath.Join(filepath.FromSlash(dir), "bin"), false)
	return err
}

// prepareConsole は、古い端末でも、QRコードの色の指定が効くようにする。
func prepareConsole() {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) == nil {
		_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
}
