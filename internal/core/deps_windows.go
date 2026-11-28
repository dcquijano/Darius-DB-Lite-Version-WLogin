//go:build windows

package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	WebView2BootstrapperURL   = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
	WebView2StandaloneX64URL  = "https://go.microsoft.com/fwlink/?linkid=2124701"
	WebView2DocsURL           = "https://developer.microsoft.com/en-us/microsoft-edge/webview2/"
	VCRedistX64URL            = "https://aka.ms/vs/17/release/vc_redist.x64.exe"
	VCRedistDocsURL           = "https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist"
	SqlLocalDB2022URL         = "https://download.microsoft.com/download/3/8/d/38de7036-2433-4207-8eae-06e247e17b25/SqlLocalDB.msi"
	SqlServerDownloadsURL     = "https://www.microsoft.com/en-us/sql-server/sql-server-downloads"
)

var vcRedistRequiredDLLs = []string{
	"VCRUNTIME140.dll",
	"VCRUNTIME140_1.dll",
	"MSVCP140.dll",
	"MSVCP140_ATOMIC_WAIT.dll",
}

// PrereqStatus describes Windows OS runtimes needed by the GUI and specific engines.
type PrereqStatus struct {
	WebView2          bool   `json:"webView2"`
	WebView2URL       string `json:"webView2Url"`
	WebView2DocsURL   string `json:"webView2DocsUrl"`
	VCRedistX64       bool   `json:"vcRedistX64"`
	VCRedistURL       string `json:"vcRedistUrl"`
	VCRedistDocsURL   string `json:"vcRedistDocsUrl"`
	SqlLocalDB        bool   `json:"sqlLocalDb"`
	SqlLocalDBURL     string `json:"sqlLocalDbUrl"`
	SqlLocalDBDocsURL string `json:"sqlLocalDbDocsUrl"`
}

// CheckPrerequisites reports availability of Windows runtimes required by the GUI, MySQL/PHP, and MS SQL Server.
func CheckPrerequisites(p *Paths, mysqlActiveVersion string) PrereqStatus {
	mysqlDir := ""
	if p != nil && mysqlActiveVersion != "" {
		if inst, ok := FindInstallation(p, "mysql", mysqlActiveVersion); ok {
			mysqlDir = inst.Dir
		}
	}
	return PrereqStatus{
		WebView2:          HasWebView2(),
		WebView2URL:       WebView2BootstrapperURL,
		WebView2DocsURL:   WebView2DocsURL,
		VCRedistX64:       HasVCRedistX64(mysqlDir),
		VCRedistURL:       VCRedistX64URL,
		VCRedistDocsURL:   VCRedistDocsURL,
		SqlLocalDB:        findSqlLocalDB() != "",
		SqlLocalDBURL:     SqlLocalDB2022URL,
		SqlLocalDBDocsURL: SqlServerDownloadsURL,
	}
}

// HasWebView2 checks whether the Microsoft Edge WebView2 Runtime is installed on Windows.
func HasWebView2() bool {
	const guid = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	checks := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + guid},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + guid},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + guid},
	}
	for _, c := range checks {
		k, err := registry.OpenKey(c.root, c.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		pv, _, err := k.GetStringValue("pv")
		k.Close()
		if err == nil && pv != "" && pv != "0.0.0.0" {
			return true
		}
	}
	return false
}

// HasVCRedistX64 checks whether the Visual C++ 2015-2022 (x64) runtime DLLs required by
// MySQL (mysqld.exe) are present in System32 or bundled inside mysqlInstDir/bin.
func HasVCRedistX64(mysqlInstDir string) bool {
	sysRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	sys32 := filepath.Join(sysRoot, "System32")
	if allFilesExist(sys32, vcRedistRequiredDLLs) {
		return true
	}
	if mysqlInstDir != "" && allFilesExist(filepath.Join(mysqlInstDir, "bin"), vcRedistRequiredDLLs) {
		return true
	}
	return false
}

func allFilesExist(dir string, names []string) bool {
	for _, n := range names {
		if !fileExists(filepath.Join(dir, n)) {
			return false
		}
	}
	return true
}

func formatMySQLMissingVCRedistError(detail string) error {
	base := "Visual C++ 2015–2022 Redistributable (x64) is missing on this PC — mysqld.exe requires VCRUNTIME140.dll & MSVCP140.dll (exit 0xc0000135). Click 'Auto-Install VC++ Runtime' below or download vc_redist.x64.exe."
	if strings.TrimSpace(detail) != "" {
		return fmt.Errorf("%s (%s)", base, strings.TrimSpace(detail))
	}
	return errors.New(base)
}

func isWindowsDLLNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "0xc0000135") || strings.Contains(low, "-1073741515")
}

type prereqSpec struct {
	kind          string
	verLabel      string
	dlURL         string
	fileName      string
	expectedMagic string
	friendlyName  string
}

func lookupPrereqSpec(kind string) (prereqSpec, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "webview2":
		return prereqSpec{
			kind:          "webview2",
			verLabel:      "WebView2 Runtime",
			dlURL:         WebView2BootstrapperURL,
			fileName:      "MicrosoftEdgeWebview2Setup.exe",
			expectedMagic: "MZ",
			friendlyName:  "Microsoft Edge WebView2 Runtime",
		}, nil
	case "vcredist", "vc++", "vc":
		return prereqSpec{
			kind:          "vcredist",
			verLabel:      "VC++ 2015-2022 x64",
			dlURL:         VCRedistX64URL,
			fileName:      "vc_redist.x64.exe",
			expectedMagic: "MZ",
			friendlyName:  "Visual C++ 2015–2022 Redistributable (x64)",
		}, nil
	case "localdb", "sqllocaldb", "mssql-localdb":
		return prereqSpec{
			kind:          "localdb",
			verLabel:      "SQL Server 2022 LocalDB",
			dlURL:         SqlLocalDB2022URL,
			fileName:      "SqlLocalDB.msi",
			expectedMagic: "MSI",
			friendlyName:  "SQL Server 2022 Express LocalDB",
		}, nil
	default:
		return prereqSpec{}, fmt.Errorf("unknown prerequisite: %s (expected webview2, vcredist, or localdb)", kind)
	}
}

// InstallPrerequisite downloads and launches the official Microsoft installer for
// kind ("webview2", "vcredist", or "localdb") asynchronously, reporting progress via Downloader.
func (d *Downloader) InstallPrerequisite(kind string) error {
	spec, err := lookupPrereqSpec(kind)
	if err != nil {
		return err
	}

	k := key(spec.kind, spec.verLabel)
	d.mu.Lock()
	if d.active[k] != nil {
		d.mu.Unlock()
		return fmt.Errorf("%s installation is already in progress", spec.friendlyName)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.active[k] = cancel
	d.mu.Unlock()

	go func() {
		defer func() {
			d.mu.Lock()
			delete(d.active, k)
			d.mu.Unlock()
		}()
		if err := d.installPrerequisiteWithLocal(ctx, spec, ""); err != nil {
			d.fail(ctx, spec.kind, spec.verLabel, err)
			return
		}
		if d.onDone != nil {
			d.onDone(spec.kind, spec.verLabel)
		}
	}()
	return nil
}

// InstallPrerequisiteSync installs kind ("webview2", "vcredist", or "localdb") synchronously.
// When localFilePath points to an existing file (e.g. inside an offline bundle), that installer
// is executed offline without touching the network.
func InstallPrerequisiteSync(ctx context.Context, p *Paths, kind, localFilePath string, emit func(Progress)) error {
	spec, err := lookupPrereqSpec(kind)
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	dl := NewDownloader(p, emit, nil)
	return dl.installPrerequisiteWithLocal(ctx, spec, localFilePath)
}

func (d *Downloader) installPrerequisiteWithLocal(ctx context.Context, spec prereqSpec, localFilePath string) error {
	installerPath := strings.TrimSpace(localFilePath)
	useLocal := installerPath != "" && fileExists(installerPath)
	if useLocal {
		if err := validateInstallerBinary(installerPath, spec.expectedMagic); err != nil {
			return fmt.Errorf("invalid local %s installer (%s): %w", spec.friendlyName, filepath.Base(installerPath), err)
		}
	} else {
		_ = os.MkdirAll(d.p.Tmp, 0o755)
		dest := filepath.Join(d.p.Tmp, spec.fileName)
		_ = os.Remove(dest)
		d.emit(Progress{Engine: spec.kind, Version: spec.verLabel, Phase: "downloading", Received: 0, Total: 0})
		if err := d.downloadPrerequisiteOnce(ctx, spec.kind, spec.verLabel, spec.dlURL, dest, spec.expectedMagic); err != nil {
			return err
		}
		defer os.Remove(dest)
		installerPath = dest
	}

	d.emit(Progress{Engine: spec.kind, Version: spec.verLabel, Phase: "installing", Received: 1, Total: 1, Message: "Installing " + spec.friendlyName + "..."})

	var instErr error
	switch spec.kind {
	case "webview2":
		instErr = runElevatedInstaller(ctx, installerPath, "/silent /install")
	case "vcredist":
		instErr = runElevatedInstaller(ctx, installerPath, "/install /passive /norestart")
	case "localdb":
		sysRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		msiexec := filepath.Join(sysRoot, "System32", "msiexec.exe")
		args := fmt.Sprintf(`/i "%s" /passive IACCEPTSQLLOCALDBLICENSETERMS=YES`, installerPath)
		instErr = runElevatedInstaller(ctx, msiexec, args)
	}
	if instErr != nil {
		return instErr
	}

	InvalidateSystemDetectCache()
	if spec.kind == "localdb" {
		if localDB := findSqlLocalDB(); localDB != "" {
			_ = runQuiet(ctx, nil, localDB, "create", mssqlInstance)
		}
	}

	d.emit(Progress{Engine: spec.kind, Version: spec.verLabel, Phase: "done", Message: spec.friendlyName + " installed"})
	return nil
}

func (d *Downloader) downloadPrerequisiteOnce(ctx context.Context, engine, version, url, dest, magic string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) DariusDB-Lite/0.1.6")
	resp, err := downloadHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download failed: %s", resp.Status)
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); strings.Contains(ct, "text/html") {
		return fmt.Errorf("remote host returned an HTML page instead of the installer binary")
	}

	part := dest + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	total := resp.ContentLength
	var received int64
	last := time.Time{}
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(part)
				return werr
			}
			received += int64(n)
			if time.Since(last) > 150*time.Millisecond {
				last = time.Now()
				d.emit(Progress{Engine: engine, Version: version, Phase: "downloading", Received: received, Total: total})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(part)
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(part)
		return err
	}
	if total > 0 && received != total {
		os.Remove(part)
		return fmt.Errorf("incomplete download (%d of %d bytes)", received, total)
	}
	if err := validateInstallerBinary(part, magic); err != nil {
		os.Remove(part)
		return err
	}
	return os.Rename(part, dest)
}

func validateInstallerBinary(path, magic string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hdr := make([]byte, 8)
	n, err := io.ReadFull(f, hdr[:4])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("failed to read downloaded installer: %w", err)
	}
	hdr = hdr[:n]
	switch magic {
	case "MZ":
		if len(hdr) < 2 || hdr[0] != 'M' || hdr[1] != 'Z' {
			return errors.New("downloaded vc_redist.x64.exe is not a valid Windows executable (missing MZ header)")
		}
	case "MSI":
		if len(hdr) < 4 || hdr[0] != 0xD0 || hdr[1] != 0xCF || hdr[2] != 0x11 || hdr[3] != 0xE0 {
			return errors.New("downloaded SqlLocalDB.msi is not a valid Windows Installer package")
		}
	}
	return nil
}

type shellExecuteInfoW struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     windows.Handle
}

var (
	shell32Sys        = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW = shell32Sys.NewProc("ShellExecuteExW")
)

// runElevatedInstaller launches an installer via ShellExecuteExW ("runas") so Windows
// shows a UAC elevation prompt when required, then waits for completion.
func runElevatedInstaller(ctx context.Context, filePath, args string) error {
	const (
		seeMaskNoCloseProcess = 0x00000040
		seeMaskNoConsole      = 0x00008000
		swShowNormal          = 1
		errCancelled          = 1223
	)
	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	filePtr, err := windows.UTF16PtrFromString(filePath)
	if err != nil {
		return err
	}
	var paramsPtr *uint16
	if args != "" {
		paramsPtr, err = windows.UTF16PtrFromString(args)
		if err != nil {
			return err
		}
	}
	dirPtr, _ := windows.UTF16PtrFromString(filepath.Dir(filePath))

	sei := shellExecuteInfoW{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		fMask:        seeMaskNoCloseProcess | seeMaskNoConsole,
		lpVerb:       verbPtr,
		lpFile:       filePtr,
		lpParameters: paramsPtr,
		lpDirectory:  dirPtr,
		nShow:        swShowNormal,
	}

	ok, _, callErr := procShellExecuteW.Call(uintptr(unsafe.Pointer(&sei)))
	if ok == 0 {
		if errno, isErrno := callErr.(syscall.Errno); isErrno && errno == errCancelled {
			return errors.New("installation cancelled at Windows UAC prompt")
		}
		return fmt.Errorf("failed to launch installer: %v", callErr)
	}
	if sei.hProcess == 0 {
		return nil
	}
	defer windows.CloseHandle(sei.hProcess)

	for {
		if ctx.Err() != nil {
			_ = windows.TerminateProcess(sei.hProcess, 1)
			return ctx.Err()
		}
		ev, werr := windows.WaitForSingleObject(sei.hProcess, 250)
		if ev == uint32(windows.WAIT_OBJECT_0) {
			break
		}
		if werr != nil && !errors.Is(werr, windows.WAIT_TIMEOUT) && ev != uint32(windows.WAIT_TIMEOUT) {
			return werr
		}
	}

	var code uint32
	if err := windows.GetExitCodeProcess(sei.hProcess, &code); err != nil {
		return err
	}
	// 0 = success, 3010 = success (reboot recommended), 1638 = newer version already installed
	if code == 0 || code == 3010 || code == 1638 {
		return nil
	}
	if code == 1602 || code == 1223 {
		return errors.New("installation was cancelled by the user")
	}
	return fmt.Errorf("installer exited with code %d", code)
}
