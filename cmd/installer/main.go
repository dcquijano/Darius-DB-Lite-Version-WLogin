//go:build windows

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"dariusdb/internal/core"
	"dariusdb/internal/tray"
	"dariusdb/internal/winui"
)

const (
	appShortName = "Darius DB"
	appFullTitle = "Darius DB (Lite Version 0.1.6)"
	appVersion   = "0.1.6"
	appAuthor    = "Darius Cumpio"
	defaultDir   = winui.DefaultInstallDir
	uninstallKey = winui.UninstallRegKey
	runKey       = winui.RunRegKey
	trailerMagic = "DARIUS01"

	mitLicenseText = "MIT License\r\n\r\n" +
		"Copyright (c) 2026 Darius Cumpio\r\n\r\n" +
		"Permission is hereby granted, free of charge, to any person obtaining a copy " +
		"of this software and associated documentation files (the \"Software\"), to deal " +
		"in the Software without restriction, including without limitation the rights " +
		"to use, copy, modify, merge, publish, distribute, sublicense, and/or sell " +
		"copies of the Software, and to permit persons to whom the Software is " +
		"furnished to do so, subject to the following conditions:\r\n\r\n" +
		"The above copyright notice and this permission notice shall be included in all " +
		"copies or substantial portions of the Software.\r\n\r\n" +
		"THE SOFTWARE IS PROVIDED \"AS IS\", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR " +
		"IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, " +
		"FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT."
)

func main() {
	// 1. Prevent launching multiple instances of the Setup Wizard simultaneously
	mutexName, _ := windows.UTF16PtrFromString("Local\\DariusDBSetupWizardMutex")
	hMutex, err := windows.CreateMutex(nil, false, mutexName)
	if err == windows.ERROR_ALREADY_EXISTS {
		if hMutex != 0 {
			windows.CloseHandle(hMutex)
		}
		winui.MessageBox(
			appFullTitle+" Setup",
			"The Darius DB Setup Wizard is already running.",
			winui.MBOK|winui.MBIconInfo,
		)
		return
	}
	if hMutex != 0 {
		defer windows.CloseHandle(hMutex)
	}

	installDir := defaultDir
	silent := false
	forceUpdate := false
	repairMode := false
	resetConfigs := false
	fixPorts := true
	autoStart := false
	noDesktop := false
	offlineDirArg := ""
	enginesArg := ""
	prereqsArg := ""
	installPrereqsFlag := false

	for _, a := range os.Args[1:] {
		low := strings.ToLower(a)
		switch {
		case low == "--silent" || low == "/s" || low == "/verysilent":
			silent = true
		case low == "--force" || low == "--update":
			forceUpdate = true
		case low == "--repair" || low == "/repair":
			repairMode = true
		case low == "--reset-config" || low == "--reset":
			resetConfigs = true
		case low == "--no-fix-ports":
			fixPorts = false
		case low == "--fix-ports":
			fixPorts = true
		case low == "--autostart":
			autoStart = true
		case low == "--no-desktop":
			noDesktop = true
		case low == "--install-prereqs":
			installPrereqsFlag = true
		case strings.HasPrefix(low, "--dir="):
			installDir = strings.Trim(a[6:], `"`)
		case strings.HasPrefix(low, "--offline-dir="):
			offlineDirArg = strings.Trim(a[14:], `"`)
		case strings.HasPrefix(low, "--engines="):
			enginesArg = strings.Trim(a[10:], `"`)
		case strings.HasPrefix(low, "--prereqs="):
			prereqsArg = strings.Trim(a[10:], `"`)
		}
	}

	selfExe, _ := os.Executable()
	bundle := discoverOfflineBundle(offlineDirArg, selfExe)
	wiz.bundle = bundle
	wiz.engineOpts = buildEngineOptions(bundle)

	// 2. Check if Darius DB is already installed on this computer to prevent double installation (or offer 1-click upgrade!)
	if !forceUpdate {
		if existingDir := detectExistingInstallation(installDir); existingDir != "" {
			installedVer := detectInstalledVersion(existingDir)
			isUpgrade := installedVer != "" && installedVer != appVersion
			if silent {
				if !repairMode && !isUpgrade {
					fmt.Fprintf(os.Stderr, "Darius DB is already installed in %s. Uninstall first or pass --repair / --force.\n", existingDir)
					os.Exit(1)
				}
				installDir = existingDir
			} else if repairMode {
				wiz.repairMode = true
				wiz.finalDir = existingDir
			} else if isUpgrade {
				ans := winui.MessageBox(
					fmt.Sprintf("%s Setup — Upgrade from v%s", appFullTitle, installedVer),
					fmt.Sprintf(
						"Darius DB (Lite Version %s) is currently installed at:\n%s\n\n"+
							"A newer installer (%s) is ready!\n\n"+
							"• Click YES to UPGRADE in-place to v%s (updates DariusDB.exe, Launcher, Uninstaller, Updater & CLI while keeping all your databases in data/ and websites in www/ untouched)\n"+
							"• Click NO to open the existing Darius DB application now\n"+
							"• Click CANCEL to exit Setup",
						installedVer, existingDir, appFullTitle, appVersion,
					),
					winui.MBYesNoCancel|winui.MBIconInfo,
				)
				if ans == winui.IDYES {
					wiz.repairMode = true
					wiz.finalDir = existingDir
				} else {
					if ans == winui.IDNO {
						launcher := filepath.Join(existingDir, "DariusDB-Launcher.exe")
						if !fileExists(launcher) {
							launcher = filepath.Join(existingDir, "DariusDB.exe")
						}
						cmd := exec.Command(launcher)
						cmd.Dir = existingDir
						_ = cmd.Start()
					}
					return
				}
			} else {
				ans := winui.MessageBox(
					appFullTitle+" Setup — Already Installed (Repair or Launch)",
					fmt.Sprintf(
						"%s is already installed on your computer!\n\nInstalled location:\n%s\n\nDouble installation into a second folder is disabled.\n\n"+
							"• Click YES to REPAIR the existing installation at %s (restores missing/corrupted binaries, fixes configs, stale locks, shortcuts & PATH while keeping all your databases in data/)\n"+
							"• Click NO to open the installed Darius DB application now\n"+
							"• Click CANCEL to exit Setup",
						appFullTitle, existingDir, existingDir,
					),
					winui.MBYesNoCancel|winui.MBIconInfo,
				)
				if ans == winui.IDYES {
					wiz.repairMode = true
					wiz.finalDir = existingDir
				} else {
					if ans == winui.IDNO {
						launcher := filepath.Join(existingDir, "DariusDB-Launcher.exe")
						if !fileExists(launcher) {
							launcher = filepath.Join(existingDir, "DariusDB.exe")
						}
						cmd := exec.Command(launcher)
						cmd.Dir = existingDir
						_ = cmd.Start()
					}
					return
				}
			}
		}
	}

	if silent {
		selectedEngines := parseEngineListArg(enginesArg, bundle)
		selectedPrereqs := parsePrereqListArg(prereqsArg)
		if installPrereqsFlag && len(selectedPrereqs) == 0 {
			selectedPrereqs = resolveRequiredPrereqs(core.CheckPrerequisites(nil, ""), selectedEngines)
		}
		opts := installOptions{
			dir:          installDir,
			desktop:      !noDesktop,
			startMenu:    true,
			addToPath:    true,
			autoStart:    autoStart,
			repair:       repairMode,
			fixPorts:     fixPorts,
			resetConfigs: resetConfigs,
			prereqs:      selectedPrereqs,
			engines:      selectedEngines,
			bundle:       bundle,
		}
		if _, err := performInstall(context.Background(), opts, nil, nil); err != nil {
			fmt.Fprintln(os.Stderr, "Setup error:", err)
			os.Exit(1)
		}
		return
	}

	wiz.fixPorts = fixPorts
	wiz.resetConfigs = resetConfigs
	runWizardGUI()
}

type installOptions struct {
	dir          string
	desktop      bool
	startMenu    bool
	addToPath    bool
	autoStart    bool
	repair       bool
	fixPorts     bool
	resetConfigs bool
	prereqs      []string
	engines      []string
	bundle       *offlineBundle
}

// ---------------------------------------------------------------- Win32 Wizard GUI

const (
	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsVisible     = 0x10000000
	wsChild       = 0x40000000
	wsTabStop     = 0x00010000
	wsBorder      = 0x00800000
	wsVScroll     = 0x00200000

	wsExClientEdge = 0x00000200

	ssIcon       = 0x00000003
	ssEtchedHorz = 0x00000010

	bsPushButton   = 0x00000000
	bsDefPushBtn   = 0x00000001
	bsAutoCheckBox = 0x00000003

	esMultiline   = 0x0004
	esAutoVScroll = 0x0040
	esAutoHScroll = 0x0080
	esReadOnly    = 0x0800

	wmCreate       = 0x0001
	wmDestroy      = 0x0002
	wmClose        = 0x0010
	wmSetFont      = 0x0030
	wmSetIcon      = 0x0080
	wmCommand      = 0x0111
	wmCtlColorStat = 0x0138
	wmUser         = 0x0400
	wmInstStep     = wmUser + 10
	wmInstDone     = wmUser + 11
	wmInstTick     = wmUser + 12

	bmGetCheck = 0x00F0
	bmSetCheck = 0x00F1
	bstChecked = 1

	stmSetIcon = 0x0170

	pbmSetRange32 = wmUser + 6
	pbmSetPos     = wmUser + 2

	emSetSel      = 0x00B1
	emReplaceSel  = 0x00C2
	emScrollCaret = 0x00B7

	swHide = 0
	swShow = 5

	colorBtnFace = 15

	idBtnBack     = 101
	idBtnNext     = 102
	idBtnCancel   = 103
	idChkAccept   = 201
	idEditDir     = 301
	idBtnBrowse   = 302
	idChkDesktop  = 303
	idChkStartMnu = 304
	idChkPath     = 305
	idChkBoot     = 306
	idChkFixPorts = 307
	idChkResetCfg = 308

	idBtnRecheck        = 401
	idChkPrereqWebView2 = 402
	idChkPrereqVCRedist = 403
	idChkPrereqLocalDB  = 404
	idChkEngineBase     = 410 // 410..417
	idBtnPresetLite     = 420
	idBtnPresetWeb      = 421
	idBtnPresetAll      = 422
	idBtnPresetOffline  = 423

	idChkLaunch = 501
	idChkGuide  = 502
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")

	procGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
	procInitCommonControlsEx = comctl32.NewProc("InitCommonControlsEx")
	procRegisterClassExW     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW      = user32.NewProc("CreateWindowExW")
	procDefWindowProcW       = user32.NewProc("DefWindowProcW")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procShowWindow           = user32.NewProc("ShowWindow")
	procEnableWindow         = user32.NewProc("EnableWindow")
	procSetWindowTextW       = user32.NewProc("SetWindowTextW")
	procGetWindowTextW       = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW = user32.NewProc("GetWindowTextLengthW")
	procSendMessageW         = user32.NewProc("SendMessageW")
	procPostMessageW         = user32.NewProc("PostMessageW")
	procGetMessageW          = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procGetSystemMetrics     = user32.NewProc("GetSystemMetrics")
	procCreateIconFromResEx  = user32.NewProc("CreateIconFromResourceEx")
	procCreateFontW          = gdi32.NewProc("CreateFontW")
	procSetBkMode            = gdi32.NewProc("SetBkMode")
	procGetSysColorBrush     = user32.NewProc("GetSysColorBrush")
)

type initCommonControlsEx struct {
	dwSize uint32
	dwICC  uint32
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     syscall.Handle
	hIcon         syscall.Handle
	hCursor       syscall.Handle
	hbrBackground syscall.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       syscall.Handle
}

type point struct{ x, y int32 }

type msg struct {
	hWnd    syscall.Handle
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type wizardState struct {
	hwnd         syscall.Handle
	hInst        syscall.Handle
	hIcon48      syscall.Handle
	hIconSm      syscall.Handle
	fontTitle    syscall.Handle
	fontBold     syscall.Handle
	fontUI       syscall.Handle
	fontMono     syscall.Handle
	page         int // 1..5
	installing   bool
	repairMode   bool
	fixPorts     bool
	resetConfigs bool
	finalDir     string

	bundle        *offlineBundle
	engineOpts    []engineOption
	prereqStatus  core.PrereqStatus
	p3Initialized bool

	// Header
	lblTitle    syscall.Handle
	lblSubtitle syscall.Handle

	// Page 1: Welcome & License
	p1Intro  syscall.Handle
	p1LicBox syscall.Handle
	p1Accept syscall.Handle

	// Page 2: Destination & Options
	p2LblDir      syscall.Handle
	p2EditDir     syscall.Handle
	p2BtnBrw      syscall.Handle
	p2LblOpt      syscall.Handle
	p2ChkDesk     syscall.Handle
	p2ChkMenu     syscall.Handle
	p2ChkPath     syscall.Handle
	p2ChkBoot     syscall.Handle
	p2ChkFixPorts syscall.Handle
	p2ChkResetCfg syscall.Handle

	// Page 3: System Requirements & Database Components
	p3Banner        syscall.Handle
	p3LblPrereq     syscall.Handle
	p3BtnRecheck    syscall.Handle
	p3ChkWebView2   syscall.Handle
	p3ChkVCRedist   syscall.Handle
	p3ChkLocalDB    syscall.Handle
	p3Divider       syscall.Handle
	p3LblEngines    syscall.Handle
	p3EngineChecks  []syscall.Handle
	p3BtnLite       syscall.Handle
	p3BtnWeb        syscall.Handle
	p3BtnAll        syscall.Handle
	p3BtnOffline    syscall.Handle
	p3SummaryLabel  syscall.Handle

	// Page 4: Installing Progress
	p4Status   syscall.Handle
	p4Progress syscall.Handle
	p4LogBox   syscall.Handle

	// Page 5: Finish
	p5DoneTitle syscall.Handle
	p5Summary   syscall.Handle
	p5ChkLaunch syscall.Handle
	p5ChkGuide  syscall.Handle

	// Bottom buttons
	btnBack   syscall.Handle
	btnNext   syscall.Handle
	btnCancel syscall.Handle

	mu         sync.Mutex
	stepMsg    string
	stepPct    int
	tickMsg    string
	tickPct    int
	errText    string
	compResult componentInstallResult
}

var wiz = &wizardState{finalDir: defaultDir}

func u16(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

func makeIcon(size uintptr) syscall.Handle {
	if len(tray.DefaultIconPNG) == 0 {
		return 0
	}
	h, _, _ := procCreateIconFromResEx.Call(
		uintptr(unsafe.Pointer(&tray.DefaultIconPNG[0])),
		uintptr(len(tray.DefaultIconPNG)),
		1,
		0x00030000,
		size, size,
		0,
	)
	return syscall.Handle(h)
}

func makeFont(height int32, weight int32, face string) syscall.Handle {
	h, _, _ := procCreateFontW.Call(
		uintptr(uint32(height)), 0, 0, 0,
		uintptr(weight),
		0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(u16(face))),
	)
	return syscall.Handle(h)
}

func createCtrl(exStyle uint32, class, text string, style uint32, x, y, w, h int, parent syscall.Handle, id uintptr, font syscall.Handle) syscall.Handle {
	hwnd, _, _ := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(u16(class))),
		uintptr(unsafe.Pointer(u16(text))),
		uintptr(wsChild|style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		uintptr(parent),
		id,
		uintptr(wiz.hInst),
		0,
	)
	handle := syscall.Handle(hwnd)
	if font != 0 && handle != 0 {
		procSendMessageW.Call(uintptr(handle), wmSetFont, uintptr(font), 1)
	}
	return handle
}

func showCtrl(h syscall.Handle, vis bool) {
	if h == 0 {
		return
	}
	if vis {
		procShowWindow.Call(uintptr(h), swShow)
	} else {
		procShowWindow.Call(uintptr(h), swHide)
	}
}

func setText(h syscall.Handle, s string) {
	if h == 0 {
		return
	}
	procSetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(u16(s))))
}

func getText(h syscall.Handle) string {
	if h == 0 {
		return ""
	}
	n, _, _ := procGetWindowTextLengthW.Call(uintptr(h))
	buf := make([]uint16, n+2)
	procGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), n+1)
	return windows.UTF16ToString(buf)
}

func isChecked(h syscall.Handle) bool {
	if h == 0 {
		return false
	}
	r, _, _ := procSendMessageW.Call(uintptr(h), bmGetCheck, 0, 0)
	return r == bstChecked
}

func setChecked(h syscall.Handle, checked bool) {
	if h == 0 {
		return
	}
	v := uintptr(0)
	if checked {
		v = bstChecked
	}
	procSendMessageW.Call(uintptr(h), bmSetCheck, v, 0)
}

func runWizardGUI() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	icc := initCommonControlsEx{
		dwSize: uint32(unsafe.Sizeof(initCommonControlsEx{})),
		dwICC:  0x00000020 | 0x00004000, // ICC_PROGRESS_CLASS | ICC_STANDARD_CLASSES
	}
	procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	hInst, _, _ := procGetModuleHandleW.Call(0)
	wiz.hInst = syscall.Handle(hInst)
	wiz.hIcon48 = makeIcon(48)
	wiz.hIconSm = makeIcon(32)
	wiz.fontTitle = makeFont(-18, 700, "Segoe UI")
	wiz.fontBold = makeFont(-13, 600, "Segoe UI")
	wiz.fontUI = makeFont(-13, 400, "Segoe UI")
	wiz.fontMono = makeFont(-12, 400, "Consolas")

	clsName := u16("DariusDBSetupWizard")
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(wizardWndProc),
		hInstance:     wiz.hInst,
		hIcon:         wiz.hIcon48,
		hIconSm:       wiz.hIconSm,
		hbrBackground: syscall.Handle(colorBtnFace + 1),
		lpszClassName: clsName,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	const winW, winH = 620, 510
	scrW, _, _ := procGetSystemMetrics.Call(0)
	scrH, _, _ := procGetSystemMetrics.Call(1)
	posX := (int(scrW) - winW) / 2
	posY := (int(scrH) - winH) / 2

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(u16(appFullTitle+" Setup Wizard"))),
		wsOverlapped|wsCaption|wsSysMenu|wsMinimizeBox|wsVisible,
		uintptr(posX), uintptr(posY), winW, winH,
		0, 0, uintptr(wiz.hInst), 0,
	)
	wiz.hwnd = syscall.Handle(hwnd)
	procSendMessageW.Call(hwnd, wmSetIcon, 1, uintptr(wiz.hIcon48))
	procSendMessageW.Call(hwnd, wmSetIcon, 0, uintptr(wiz.hIconSm))

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func buildWizardControls(hwnd syscall.Handle) {
	// Top banner icon + title + subtitle
	icoCtrl := createCtrl(0, "STATIC", "", wsVisible|ssIcon, 18, 12, 48, 48, hwnd, 0, 0)
	if wiz.hIcon48 != 0 {
		procSendMessageW.Call(uintptr(icoCtrl), stmSetIcon, uintptr(wiz.hIcon48), 0)
	}
	wiz.lblTitle = createCtrl(0, "STATIC", appFullTitle+" Setup", wsVisible, 78, 14, 510, 24, hwnd, 0, wiz.fontTitle)
	wiz.lblSubtitle = createCtrl(0, "STATIC", "Created by Darius Cumpio · MIT Open Source", wsVisible, 78, 40, 510, 20, hwnd, 0, wiz.fontUI)
	createCtrl(0, "STATIC", "", wsVisible|ssEtchedHorz, 0, 70, 620, 2, hwnd, 0, 0)

	// ---- Page 1: Welcome & License ----
	wiz.p1Intro = createCtrl(0, "STATIC",
		"Welcome to the Darius DB (Lite Version 0.1.6) Setup Wizard.\r\n"+
			"Manage MariaDB, MySQL, PostgreSQL, MS SQL Server, Redis, Apache, PHP & Mailpit with built-in Terminal and CLI.",
		0, 22, 84, 566, 38, hwnd, 0, wiz.fontUI)
	wiz.p1LicBox = createCtrl(wsExClientEdge, "EDIT", mitLicenseText,
		wsBorder|wsVScroll|esMultiline|esAutoVScroll|esReadOnly,
		22, 130, 566, 232, hwnd, 0, wiz.fontMono)
	wiz.p1Accept = createCtrl(0, "BUTTON", "I accept the terms in the MIT License Agreement",
		wsTabStop|bsAutoCheckBox, 22, 372, 500, 24, hwnd, idChkAccept, wiz.fontBold)
	setChecked(wiz.p1Accept, true)

	// ---- Page 2: Destination & Options ----
	dirLabel := "Destination Folder (where Darius DB will be installed):"
	if wiz.repairMode {
		dirLabel = "Existing Installation Folder (locked for Repair — double install disabled):"
	}
	wiz.p2LblDir = createCtrl(0, "STATIC", dirLabel,
		0, 22, 88, 560, 20, hwnd, 0, wiz.fontBold)
	wiz.p2EditDir = createCtrl(wsExClientEdge, "EDIT", wiz.finalDir,
		wsTabStop|wsBorder|esAutoHScroll, 22, 112, 458, 26, hwnd, idEditDir, wiz.fontUI)
	wiz.p2BtnBrw = createCtrl(0, "BUTTON", "Browse...",
		wsTabStop|bsPushButton, 488, 111, 100, 28, hwnd, idBtnBrowse, wiz.fontUI)
	if wiz.repairMode {
		procEnableWindow.Call(uintptr(wiz.p2EditDir), 0)
		procEnableWindow.Call(uintptr(wiz.p2BtnBrw), 0)
	}

	wiz.p2LblOpt = createCtrl(0, "STATIC", "Shortcuts & Developer Integration:",
		0, 22, 152, 560, 20, hwnd, 0, wiz.fontBold)
	wiz.p2ChkDesk = createCtrl(0, "BUTTON", "Create / Repair Desktop shortcut",
		wsTabStop|bsAutoCheckBox, 26, 178, 550, 22, hwnd, idChkDesktop, wiz.fontUI)
	wiz.p2ChkMenu = createCtrl(0, "BUTTON", "Create / Repair Start Menu shortcuts (Darius DB, Terminal, Repair All, Uninstall)",
		wsTabStop|bsAutoCheckBox, 26, 204, 550, 22, hwnd, idChkStartMnu, wiz.fontUI)
	wiz.p2ChkPath = createCtrl(0, "BUTTON", "Add 'darius' CLI & DB tools to Windows PATH (Visual Studio & VS Code)",
		wsTabStop|bsAutoCheckBox, 26, 230, 550, 22, hwnd, idChkPath, wiz.fontUI)
	wiz.p2ChkBoot = createCtrl(0, "BUTTON", "Start Darius DB automatically when Windows signs in (minimized to tray)",
		wsTabStop|bsAutoCheckBox, 26, 256, 550, 22, hwnd, idChkBoot, wiz.fontUI)
	wiz.p2ChkFixPorts = createCtrl(0, "BUTTON", "Repair All: Auto-reassign ports blocked by external programs & run deep LocalDB fix",
		wsTabStop|bsAutoCheckBox, 26, 286, 555, 22, hwnd, idChkFixPorts, wiz.fontUI)
	wiz.p2ChkResetCfg = createCtrl(0, "BUTTON", "Reset engine configuration files (etc/*) to clean defaults (backs up to .bak)",
		wsTabStop|bsAutoCheckBox, 26, 312, 555, 22, hwnd, idChkResetCfg, wiz.fontUI)
	setChecked(wiz.p2ChkDesk, true)
	setChecked(wiz.p2ChkMenu, true)
	setChecked(wiz.p2ChkPath, true)
	setChecked(wiz.p2ChkFixPorts, wiz.fixPorts)
	setChecked(wiz.p2ChkResetCfg, wiz.resetConfigs)

	// ---- Page 3: System Requirements & Database Components ----
	wiz.p3Banner = createCtrl(0, "STATIC", "",
		0, 22, 80, 566, 20, hwnd, 0, wiz.fontUI)
	wiz.p3LblPrereq = createCtrl(0, "STATIC", "System Requirements (Detected on this PC):",
		0, 22, 106, 450, 20, hwnd, 0, wiz.fontBold)
	wiz.p3BtnRecheck = createCtrl(0, "BUTTON", "Re-check",
		wsTabStop|bsPushButton, 488, 102, 100, 24, hwnd, idBtnRecheck, wiz.fontUI)

	wiz.p3ChkWebView2 = createCtrl(0, "BUTTON", "Microsoft Edge WebView2 Runtime — checking...",
		wsTabStop|bsAutoCheckBox, 26, 130, 562, 21, hwnd, idChkPrereqWebView2, wiz.fontUI)
	wiz.p3ChkVCRedist = createCtrl(0, "BUTTON", "Visual C++ 2015–2022 Redistributable (x64) — checking...",
		wsTabStop|bsAutoCheckBox, 26, 154, 562, 21, hwnd, idChkPrereqVCRedist, wiz.fontUI)
	wiz.p3ChkLocalDB = createCtrl(0, "BUTTON", "SQL Server 2022 Express LocalDB — checking...",
		wsTabStop|bsAutoCheckBox, 26, 178, 562, 21, hwnd, idChkPrereqLocalDB, wiz.fontUI)

	wiz.p3Divider = createCtrl(0, "STATIC", "", ssEtchedHorz, 22, 206, 566, 2, hwnd, 0, 0)
	wiz.p3LblEngines = createCtrl(0, "STATIC", "Database & Web Engines to Pre-Install (Optional — uncheck all for fast Lite install):",
		0, 22, 214, 566, 20, hwnd, 0, wiz.fontBold)

	wiz.p3EngineChecks = make([]syscall.Handle, len(wiz.engineOpts))
	for i, opt := range wiz.engineOpts {
		col := i / 4
		row := i % 4
		x := 26 + col*284
		y := 240 + row*26
		h := createCtrl(0, "BUTTON", formatEngineCheckLabel(opt),
			wsTabStop|bsAutoCheckBox, x, y, 278, 22, hwnd, uintptr(idChkEngineBase+i), wiz.fontUI)
		wiz.p3EngineChecks[i] = h
	}

	wiz.p3BtnLite = createCtrl(0, "BUTTON", "Lite Only (None)",
		wsTabStop|bsPushButton, 22, 350, 132, 25, hwnd, idBtnPresetLite, wiz.fontUI)
	wiz.p3BtnWeb = createCtrl(0, "BUTTON", "Web + MariaDB",
		wsTabStop|bsPushButton, 162, 350, 132, 25, hwnd, idBtnPresetWeb, wiz.fontUI)
	wiz.p3BtnAll = createCtrl(0, "BUTTON", "Select All",
		wsTabStop|bsPushButton, 302, 350, 108, 25, hwnd, idBtnPresetAll, wiz.fontUI)
	wiz.p3BtnOffline = createCtrl(0, "BUTTON", "Offline Bundle",
		wsTabStop|bsPushButton, 418, 350, 132, 25, hwnd, idBtnPresetOffline, wiz.fontUI)
	wiz.p3SummaryLabel = createCtrl(0, "STATIC", "",
		0, 22, 384, 566, 22, hwnd, 0, wiz.fontBold)

	// ---- Page 4: Installing... ----
	wiz.p4Status = createCtrl(0, "STATIC", "Preparing installation...",
		0, 22, 86, 566, 22, hwnd, 0, wiz.fontBold)
	wiz.p4Progress = createCtrl(0, "msctls_progress32", "",
		0, 22, 112, 566, 24, hwnd, 0, 0)
	procSendMessageW.Call(uintptr(wiz.p4Progress), pbmSetRange32, 0, 100)
	wiz.p4LogBox = createCtrl(wsExClientEdge, "EDIT", "",
		wsBorder|wsVScroll|esMultiline|esAutoVScroll|esReadOnly,
		22, 146, 566, 256, hwnd, 0, wiz.fontMono)

	// ---- Page 5: Completed ----
	doneHeadline := "Darius DB (Lite Version 0.1.6) has been installed!"
	if wiz.repairMode {
		doneHeadline = "Darius DB (Lite Version 0.1.6) has been repaired!"
	}
	wiz.p5DoneTitle = createCtrl(0, "STATIC", doneHeadline,
		0, 22, 90, 566, 26, hwnd, 0, wiz.fontTitle)
	wiz.p5Summary = createCtrl(0, "STATIC", "",
		0, 22, 124, 566, 158, hwnd, 0, wiz.fontUI)
	wiz.p5ChkLaunch = createCtrl(0, "BUTTON", "Launch Darius DB (Lite Version 0.1.6) now",
		wsTabStop|bsAutoCheckBox, 26, 294, 520, 24, hwnd, idChkLaunch, wiz.fontBold)
	wiz.p5ChkGuide = createCtrl(0, "BUTTON", "Open Step-by-Step User Guide (GUIDE.md)",
		wsTabStop|bsAutoCheckBox, 26, 324, 520, 24, hwnd, idChkGuide, wiz.fontUI)
	setChecked(wiz.p5ChkLaunch, true)

	// Bottom divider & navigation buttons
	createCtrl(0, "STATIC", "", wsVisible|ssEtchedHorz, 0, 414, 620, 2, hwnd, 0, 0)
	wiz.btnBack = createCtrl(0, "BUTTON", "< Back", wsVisible|wsTabStop|bsPushButton, 294, 428, 92, 30, hwnd, idBtnBack, wiz.fontUI)
	wiz.btnNext = createCtrl(0, "BUTTON", "Next >", wsVisible|wsTabStop|bsDefPushBtn, 394, 428, 96, 30, hwnd, idBtnNext, wiz.fontBold)
	wiz.btnCancel = createCtrl(0, "BUTTON", "Cancel", wsVisible|wsTabStop|bsPushButton, 498, 428, 92, 30, hwnd, idBtnCancel, wiz.fontUI)

	refreshRequirementsPage(true)

	if wiz.repairMode {
		setText(wiz.lblTitle, appFullTitle+" Repair")
		showWizardPage(2)
	} else {
		showWizardPage(1)
	}
}

func formatEngineCheckLabel(opt engineOption) string {
	ver := opt.CatalogVersion
	if opt.OfflinePath != "" && opt.OfflineVersion != "" {
		ver = opt.OfflineVersion
	}
	if opt.OfflinePath != "" {
		return fmt.Sprintf("%s %s [Offline %d MB]", opt.DisplayName, ver, opt.OfflineSizeMB)
	}
	if ver != "" {
		return fmt.Sprintf("%s %s (~%d MB)", opt.DisplayName, ver, opt.DefaultSizeMB)
	}
	return fmt.Sprintf("%s (~%d MB)", opt.DisplayName, opt.DefaultSizeMB)
}

func refreshRequirementsPage(applyDefaults bool) {
	core.InvalidateSystemDetectCache()
	pr := core.CheckPrerequisites(nil, "")
	wiz.prereqStatus = pr

	if wiz.bundle != nil && wiz.bundle.HasAny() {
		setText(wiz.p3Banner, fmt.Sprintf("Offline bundle detected (%d engine(s), %d runtime(s)) — installs with zero internet!",
			len(wiz.bundle.Engines), len(wiz.bundle.Prereqs)))
	} else {
		setText(wiz.p3Banner, "Online mode — select engines to download during setup, or uncheck all for a fast Lite install.")
	}

	configurePrereqCheck := func(h syscall.Handle, installed bool, name, usedBy string, offlineFile string, approxMB int, defaultCheckIfMissing bool) {
		if installed {
			setText(h, fmt.Sprintf("%s — Installed ✓", name))
			setChecked(h, false)
			procEnableWindow.Call(uintptr(h), 0)
			return
		}
		procEnableWindow.Call(uintptr(h), 1)
		if offlineFile != "" {
			setText(h, fmt.Sprintf("%s — Missing ⚠ [Offline Ready — %s]", name, usedBy))
		} else {
			setText(h, fmt.Sprintf("%s — Missing ⚠ (~%d MB download — %s)", name, approxMB, usedBy))
		}
		if applyDefaults {
			setChecked(h, defaultCheckIfMissing)
		}
	}

	wvOffline := ""
	vcOffline := ""
	ldbOffline := ""
	if wiz.bundle != nil {
		wvOffline = wiz.bundle.Prereqs["webview2"]
		vcOffline = wiz.bundle.Prereqs["vcredist"]
		ldbOffline = wiz.bundle.Prereqs["localdb"]
	}

	configurePrereqCheck(wiz.p3ChkWebView2, pr.WebView2, "Microsoft Edge WebView2 Runtime", "Required for GUI", wvOffline, 2, true)
	configurePrereqCheck(wiz.p3ChkVCRedist, pr.VCRedistX64, "Visual C++ 2015–2022 Redistributable (x64)", "For MySQL / Apache / PHP", vcOffline, 25, vcOffline != "")
	configurePrereqCheck(wiz.p3ChkLocalDB, pr.SqlLocalDB, "SQL Server 2022 Express LocalDB", "For local MS SQL Server", ldbOffline, 55, ldbOffline != "")

	if applyDefaults && !wiz.p3Initialized {
		wiz.p3Initialized = true
		if wiz.bundle != nil && len(wiz.bundle.Engines) > 0 {
			for i, opt := range wiz.engineOpts {
				setChecked(wiz.p3EngineChecks[i], opt.OfflinePath != "")
			}
			syncPrereqCouplingFromEngines()
		}
	}
	updateSelectionSummary()
}

func syncPrereqCouplingFromEngines() {
	needVC := false
	needLocalDB := false
	for i, opt := range wiz.engineOpts {
		if !isChecked(wiz.p3EngineChecks[i]) {
			continue
		}
		if opt.NeedsVCRedist {
			needVC = true
		}
		if opt.NeedsLocalDB {
			needLocalDB = true
		}
	}
	if needVC && !wiz.prereqStatus.VCRedistX64 {
		setChecked(wiz.p3ChkVCRedist, true)
	}
	if needLocalDB && !wiz.prereqStatus.SqlLocalDB {
		setChecked(wiz.p3ChkLocalDB, true)
	}
}

func applyComponentPreset(preset string) {
	webSet := map[string]bool{"mariadb": true, "apache": true, "php": true}
	for i, opt := range wiz.engineOpts {
		switch preset {
		case "lite":
			setChecked(wiz.p3EngineChecks[i], false)
		case "web":
			setChecked(wiz.p3EngineChecks[i], webSet[opt.ID])
		case "all":
			setChecked(wiz.p3EngineChecks[i], true)
		case "offline":
			setChecked(wiz.p3EngineChecks[i], opt.OfflinePath != "")
		}
	}
	if preset == "lite" {
		if !wiz.prereqStatus.VCRedistX64 {
			setChecked(wiz.p3ChkVCRedist, false)
		}
		if !wiz.prereqStatus.SqlLocalDB {
			setChecked(wiz.p3ChkLocalDB, false)
		}
	} else {
		syncPrereqCouplingFromEngines()
	}
	updateSelectionSummary()
}

func collectSelectedPrereqsAndEngines() ([]string, []string) {
	var prereqs []string
	if !wiz.prereqStatus.WebView2 && isChecked(wiz.p3ChkWebView2) {
		prereqs = append(prereqs, "webview2")
	}
	if !wiz.prereqStatus.VCRedistX64 && isChecked(wiz.p3ChkVCRedist) {
		prereqs = append(prereqs, "vcredist")
	}
	if !wiz.prereqStatus.SqlLocalDB && isChecked(wiz.p3ChkLocalDB) {
		prereqs = append(prereqs, "localdb")
	}
	var engines []string
	for i, opt := range wiz.engineOpts {
		if isChecked(wiz.p3EngineChecks[i]) {
			engines = append(engines, opt.ID)
		}
	}
	return prereqs, engines
}

func updateSelectionSummary() {
	prereqs, engines := collectSelectedPrereqsAndEngines()
	if len(prereqs) == 0 && len(engines) == 0 {
		setText(wiz.p3SummaryLabel, "Mode: Fast Lite Install (no extra downloads — install engines anytime in Versions)")
		return
	}
	onlineMB := 0
	offlineCount := 0
	for _, id := range engines {
		for _, opt := range wiz.engineOpts {
			if opt.ID == id {
				if opt.OfflinePath != "" {
					offlineCount++
				} else {
					onlineMB += opt.DefaultSizeMB
				}
				break
			}
		}
	}
	for _, pr := range prereqs {
		if wiz.bundle != nil && wiz.bundle.Prereqs[pr] != "" {
			offlineCount++
			continue
		}
		switch pr {
		case "webview2":
			onlineMB += 2
		case "vcredist":
			onlineMB += 25
		case "localdb":
			onlineMB += 55
		}
	}
	if onlineMB == 0 && offlineCount > 0 {
		setText(wiz.p3SummaryLabel, fmt.Sprintf("Mode: Offline Install — %d engine(s), %d runtime(s) ready from local bundle (0 MB download)",
			len(engines), len(prereqs)))
	} else {
		setText(wiz.p3SummaryLabel, fmt.Sprintf("Selected: %d engine(s), %d runtime(s) — ~%d MB online download during setup",
			len(engines), len(prereqs), onlineMB))
	}
}

func showWizardPage(page int) {
	wiz.page = page

	// Page 1 controls
	for _, h := range []syscall.Handle{wiz.p1Intro, wiz.p1LicBox, wiz.p1Accept} {
		showCtrl(h, page == 1)
	}
	// Page 2 controls
	for _, h := range []syscall.Handle{wiz.p2LblDir, wiz.p2EditDir, wiz.p2BtnBrw, wiz.p2LblOpt, wiz.p2ChkDesk, wiz.p2ChkMenu, wiz.p2ChkPath, wiz.p2ChkBoot} {
		showCtrl(h, page == 2)
	}
	showCtrl(wiz.p2ChkFixPorts, page == 2 && wiz.repairMode)
	showCtrl(wiz.p2ChkResetCfg, page == 2 && wiz.repairMode)

	// Page 3 controls
	for _, h := range []syscall.Handle{
		wiz.p3Banner, wiz.p3LblPrereq, wiz.p3BtnRecheck,
		wiz.p3ChkWebView2, wiz.p3ChkVCRedist, wiz.p3ChkLocalDB,
		wiz.p3Divider, wiz.p3LblEngines,
		wiz.p3BtnLite, wiz.p3BtnWeb, wiz.p3BtnAll, wiz.p3SummaryLabel,
	} {
		showCtrl(h, page == 3)
	}
	for _, h := range wiz.p3EngineChecks {
		showCtrl(h, page == 3)
	}
	showCtrl(wiz.p3BtnOffline, page == 3 && wiz.bundle != nil && len(wiz.bundle.Engines) > 0)

	// Page 4 controls
	for _, h := range []syscall.Handle{wiz.p4Status, wiz.p4Progress, wiz.p4LogBox} {
		showCtrl(h, page == 4)
	}
	// Page 5 controls
	for _, h := range []syscall.Handle{wiz.p5DoneTitle, wiz.p5Summary, wiz.p5ChkLaunch, wiz.p5ChkGuide} {
		showCtrl(h, page == 5)
	}

	switch page {
	case 1:
		setText(wiz.lblSubtitle, "Step 1 of 4 — Welcome & MIT License Agreement")
		procEnableWindow.Call(uintptr(wiz.btnBack), 0)
		setText(wiz.btnNext, "Next >")
		if isChecked(wiz.p1Accept) {
			procEnableWindow.Call(uintptr(wiz.btnNext), 1)
		} else {
			procEnableWindow.Call(uintptr(wiz.btnNext), 0)
		}
	case 2:
		if wiz.repairMode {
			setText(wiz.lblSubtitle, "Maintenance Mode — Repair All Darius DB Components")
			procEnableWindow.Call(uintptr(wiz.btnBack), 0)
			procEnableWindow.Call(uintptr(wiz.btnNext), 1)
			setText(wiz.btnNext, "Repair All")
		} else {
			setText(wiz.lblSubtitle, "Step 2 of 4 — Choose Install Location & Options")
			procEnableWindow.Call(uintptr(wiz.btnBack), 1)
			procEnableWindow.Call(uintptr(wiz.btnNext), 1)
			setText(wiz.btnNext, "Next >")
		}
	case 3:
		setText(wiz.lblSubtitle, "Step 3 of 4 — System Requirements & Database Components")
		procEnableWindow.Call(uintptr(wiz.btnBack), 1)
		procEnableWindow.Call(uintptr(wiz.btnNext), 1)
		setText(wiz.btnNext, "Install")
		refreshRequirementsPage(false)
	case 4:
		if wiz.repairMode {
			setText(wiz.lblSubtitle, "Repairing Darius DB (Lite Version 0.1.6)...")
			setText(wiz.btnNext, "Repairing...")
		} else {
			setText(wiz.lblSubtitle, "Step 4 of 4 — Installing Darius DB & Selected Components...")
			setText(wiz.btnNext, "Installing...")
		}
		procEnableWindow.Call(uintptr(wiz.btnBack), 0)
		procEnableWindow.Call(uintptr(wiz.btnNext), 0)
		procEnableWindow.Call(uintptr(wiz.btnCancel), 0)
	case 5:
		setText(wiz.lblSubtitle, "Setup Completed — Ready to Use")
		wiz.mu.Lock()
		cr := wiz.compResult
		wiz.mu.Unlock()
		var sb strings.Builder
		fmt.Fprintf(&sb, "Installed Folder:   %s\r\n", wiz.finalDir)
		fmt.Fprintf(&sb, "Created By:         %s (November 19, 2026)\r\n", appAuthor)
		fmt.Fprintf(&sb, "Developer CLI:      'darius' command ready for Visual Studio & VS Code\r\n")
		if len(cr.InstalledPrereqs) > 0 {
			fmt.Fprintf(&sb, "Runtimes Installed: %s\r\n", strings.Join(cr.InstalledPrereqs, ", "))
		}
		if len(cr.InstalledEngines) > 0 {
			fmt.Fprintf(&sb, "Engines Ready:      %s\r\n", strings.Join(cr.InstalledEngines, ", "))
		} else if !wiz.repairMode {
			fmt.Fprintf(&sb, "Database Engines:   Lite mode — open Versions (Alt+4) anytime to download engines\r\n")
		}
		if len(cr.Warnings) > 0 {
			fmt.Fprintf(&sb, "Note (%d skipped):   You can retry skipped components anytime in Versions (Alt+4)\r\n", len(cr.Warnings))
		}
		fmt.Fprintf(&sb, "Repair / Uninstall: Windows Settings > Apps > Installed Apps")
		setText(wiz.p5Summary, sb.String())
		showCtrl(wiz.btnBack, false)
		showCtrl(wiz.btnCancel, false)
		procEnableWindow.Call(uintptr(wiz.btnNext), 1)
		setText(wiz.btnNext, "Finish")
	}
}

func appendLogLine(line string) {
	cur := getText(wiz.p4LogBox)
	if cur != "" {
		cur += "\r\n"
	}
	cur += line
	setText(wiz.p4LogBox, cur)
	n := len(cur)
	procSendMessageW.Call(uintptr(wiz.p4LogBox), emSetSel, uintptr(n), uintptr(n))
	procSendMessageW.Call(uintptr(wiz.p4LogBox), emScrollCaret, 0, 0)
}

func validateInstallDirChoice() (string, bool) {
	dir := strings.TrimSpace(getText(wiz.p2EditDir))
	if dir == "" {
		dir = defaultDir
	}
	if !wiz.repairMode && fileExists(filepath.Join(dir, "DariusDB.exe")) {
		winui.MessageBox(
			appFullTitle+" Setup — Already Installed",
			fmt.Sprintf(
				"Darius DB is already installed in:\n%s\n\nPlease use Repair mode or uninstall the existing installation first to avoid double installing.",
				dir,
			),
			winui.MBOK|winui.MBIconWarning,
		)
		return "", false
	}
	return dir, true
}

func startAsyncInstall() {
	dir, ok := validateInstallDirChoice()
	if !ok {
		return
	}
	wiz.finalDir = dir

	var prereqs, engines []string
	if !wiz.repairMode {
		prereqs, engines = collectSelectedPrereqsAndEngines()
	}

	opts := installOptions{
		dir:          dir,
		desktop:      isChecked(wiz.p2ChkDesk),
		startMenu:    isChecked(wiz.p2ChkMenu),
		addToPath:    isChecked(wiz.p2ChkPath),
		autoStart:    isChecked(wiz.p2ChkBoot),
		repair:       wiz.repairMode,
		fixPorts:     isChecked(wiz.p2ChkFixPorts),
		resetConfigs: isChecked(wiz.p2ChkResetCfg),
		prereqs:      prereqs,
		engines:      engines,
		bundle:       wiz.bundle,
	}

	showWizardPage(4)
	wiz.installing = true

	go func() {
		report := func(pct int, status string) {
			wiz.mu.Lock()
			wiz.stepPct = pct
			wiz.stepMsg = status
			wiz.mu.Unlock()
			procPostMessageW.Call(uintptr(wiz.hwnd), wmInstStep, uintptr(pct), 0)
			time.Sleep(100 * time.Millisecond)
		}
		tick := func(pct int, status string) {
			wiz.mu.Lock()
			wiz.tickPct = pct
			wiz.tickMsg = status
			wiz.mu.Unlock()
			procPostMessageW.Call(uintptr(wiz.hwnd), wmInstTick, uintptr(pct), 0)
		}

		compRes, err := performInstall(context.Background(), opts, report, tick)
		wiz.mu.Lock()
		wiz.compResult = compRes
		if err != nil {
			wiz.errText = err.Error()
		}
		wiz.mu.Unlock()
		procPostMessageW.Call(uintptr(wiz.hwnd), wmInstDone, 0, 0)
	}()
}

func wizardWndProc(hwnd syscall.Handle, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wmCreate:
		buildWizardControls(hwnd)
		return 0

	case wmCtlColorStat:
		procSetBkMode.Call(wParam, 1) // TRANSPARENT
		br, _, _ := procGetSysColorBrush.Call(colorBtnFace)
		return br

	case wmCommand:
		id := int(wParam & 0xFFFF)
		switch {
		case id == idChkAccept:
			if wiz.page == 1 {
				if isChecked(wiz.p1Accept) {
					procEnableWindow.Call(uintptr(wiz.btnNext), 1)
				} else {
					procEnableWindow.Call(uintptr(wiz.btnNext), 0)
				}
			}
		case id == idBtnBrowse:
			picked := winui.BrowseForFolder("Select destination folder for " + appFullTitle)
			if picked != "" {
				if !strings.EqualFold(filepath.Base(picked), "DariusDB") {
					picked = filepath.Join(picked, "DariusDB")
				}
				setText(wiz.p2EditDir, picked)
			}
		case id == idBtnRecheck:
			refreshRequirementsPage(false)
		case id == idBtnPresetLite:
			applyComponentPreset("lite")
		case id == idBtnPresetWeb:
			applyComponentPreset("web")
		case id == idBtnPresetAll:
			applyComponentPreset("all")
		case id == idBtnPresetOffline:
			applyComponentPreset("offline")
		case id == idChkPrereqWebView2 || id == idChkPrereqVCRedist || id == idChkPrereqLocalDB:
			updateSelectionSummary()
		case id >= idChkEngineBase && id < idChkEngineBase+len(wiz.engineOpts):
			syncPrereqCouplingFromEngines()
			updateSelectionSummary()
		case id == idBtnBack:
			switch wiz.page {
			case 2:
				showWizardPage(1)
			case 3:
				showWizardPage(2)
			}
		case id == idBtnNext:
			switch wiz.page {
			case 1:
				showWizardPage(2)
			case 2:
				if wiz.repairMode {
					startAsyncInstall()
				} else if _, ok := validateInstallDirChoice(); ok {
					showWizardPage(3)
				}
			case 3:
				startAsyncInstall()
			case 5:
				finishAndExit()
			}
		case id == idBtnCancel:
			if !wiz.installing {
				procDestroyWindow.Call(uintptr(hwnd))
			}
		}
		return 0

	case wmInstStep:
		wiz.mu.Lock()
		msgText := wiz.stepMsg
		pct := wiz.stepPct
		wiz.mu.Unlock()
		setText(wiz.p4Status, fmt.Sprintf("%s (%d%%)", msgText, pct))
		procSendMessageW.Call(uintptr(wiz.p4Progress), pbmSetPos, uintptr(pct), 0)
		prefix := "✓ "
		if strings.HasPrefix(msgText, "Warning:") {
			prefix = "⚠ "
		}
		appendLogLine(prefix + msgText)
		return 0

	case wmInstTick:
		wiz.mu.Lock()
		msgText := wiz.tickMsg
		pct := wiz.tickPct
		wiz.mu.Unlock()
		setText(wiz.p4Status, fmt.Sprintf("%s (%d%%)", msgText, pct))
		procSendMessageW.Call(uintptr(wiz.p4Progress), pbmSetPos, uintptr(pct), 0)
		return 0

	case wmInstDone:
		wiz.installing = false
		wiz.mu.Lock()
		errText := wiz.errText
		wiz.mu.Unlock()
		if errText != "" {
			winui.MessageBox(appFullTitle+" Setup", "Installation failed:\n\n"+errText, winui.MBOK|winui.MBIconError)
			procEnableWindow.Call(uintptr(wiz.btnCancel), 1)
			return 0
		}
		showWizardPage(5)
		return 0

	case wmClose:
		if !wiz.installing {
			procDestroyWindow.Call(uintptr(hwnd))
		}
		return 0

	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(message), wParam, lParam)
	return ret
}

func finishAndExit() {
	if isChecked(wiz.p5ChkGuide) {
		guide := filepath.Join(wiz.finalDir, "GUIDE.md")
		if fileExists(guide) {
			_ = exec.Command("notepad.exe", guide).Start()
		}
	}
	if isChecked(wiz.p5ChkLaunch) {
		launcher := filepath.Join(wiz.finalDir, "DariusDB-Launcher.exe")
		if !fileExists(launcher) {
			launcher = filepath.Join(wiz.finalDir, "DariusDB.exe")
		}
		cmd := exec.Command(launcher)
		cmd.Dir = wiz.finalDir
		_ = cmd.Start()
	}
	procDestroyWindow.Call(uintptr(wiz.hwnd))
}

// ---------------------------------------------------------------- Installation Engine

func performInstall(ctx context.Context, opts installOptions, report func(pct int, msg string), tick func(pct int, msg string)) (componentInstallResult, error) {
	var compRes componentInstallResult
	hasExtras := len(opts.prereqs) > 0 || len(opts.engines) > 0

	step := func(pct int, msg string) {
		if report != nil {
			report(pct, msg)
		}
	}
	onTick := func(pct int, msg string) {
		if tick != nil {
			tick(pct, msg)
		}
	}
	scaleCore := func(p int) int {
		if !hasExtras {
			return p
		}
		// Compress core extract range (8..76) into (5..44) when components follow.
		return 5 + (p * 39 / 76)
	}

	step(scaleCore(8), "Creating destination folder "+opts.dir)
	if err := os.MkdirAll(opts.dir, 0o755); err != nil {
		return compRes, fmt.Errorf("cannot create folder %s: %w", opts.dir, err)
	}

	step(scaleCore(16), "Stopping any running Darius DB processes")
	winui.StopDariusProcesses(opts.dir, uint32(os.Getpid()))

	extractStep := func(p int, msg string) { step(scaleCore(p), msg) }
	extracted, err := extractEmbeddedZip(opts.dir, extractStep)
	if err != nil {
		return compRes, err
	}
	if !extracted {
		if err := copyFromLocalBuild(opts.dir, extractStep); err != nil {
			return compRes, err
		}
	}

	step(scaleCore(76), "Verifying portable directories (www, bin, data, etc, logs, backups, tmp)")
	for _, sub := range []string{"www", "bin", "data", "etc", "logs", "backups", "tmp"} {
		if err := os.MkdirAll(filepath.Join(opts.dir, sub), 0o755); err != nil {
			return compRes, err
		}
	}

	if hasExtras {
		compRes = installSelectedComponents(ctx, opts.dir, opts.prereqs, opts.engines, opts.bundle, step, onTick)
	}

	cliExe := filepath.Join(opts.dir, "darius.exe")
	if fileExists(cliExe) {
		pct := 81
		if hasExtras {
			pct = 92
		}
		step(pct, "Running Repair All diagnostics (configs, settings, ports, caches, LocalDB & stale locks)")
		repairArgs := []string{"repair", "all", "--clean-cache"}
		if opts.fixPorts {
			repairArgs = append(repairArgs, "--fix-ports")
		}
		if opts.resetConfigs {
			repairArgs = append(repairArgs, "--reset-config")
		}
		repCmd := exec.Command(cliExe, repairArgs...)
		repCmd.Dir = opts.dir
		repCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		_ = repCmd.Run()
	}

	if opts.startMenu || opts.desktop {
		pct := 86
		if hasExtras {
			pct = 94
		}
		step(pct, "Creating / repairing Start Menu and Desktop shortcuts")
		winui.CreateStandardShortcuts(opts.dir, appShortName, appFullTitle, opts.startMenu, opts.desktop)
	}

	regPct := 92
	if hasExtras {
		regPct = 96
	}
	step(regPct, "Registering in Windows Installed Apps (Add/Remove Programs)")
	winui.RegisterUninstallEntry(opts.dir, appFullTitle, appVersion, appAuthor)
	configureAutoStart(opts.dir, opts.autoStart)

	if opts.addToPath {
		step(98, "Adding 'darius' CLI & active DB tools to Windows User PATH")
		_ = winui.EnsureDirsInUserPath(opts.dir)
		if fileExists(cliExe) && len(compRes.InstalledEngines) > 0 {
			pathCmd := exec.Command(cliExe, "path", "--add")
			pathCmd.Dir = opts.dir
			pathCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
			_ = pathCmd.Run()
		}
	}

	if opts.repair {
		step(100, "Repair complete!")
	} else if len(compRes.Warnings) > 0 {
		step(100, fmt.Sprintf("Installation complete (%d optional component(s) skipped)!", len(compRes.Warnings)))
	} else {
		step(100, "Installation complete!")
	}
	return compRes, nil
}

func extractEmbeddedZip(installDir string, step func(int, string)) (bool, error) {
	var zr *zip.Reader
	var err error
	if data := embeddedPayloadBytes(); len(data) > 0 {
		zr, err = zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return false, fmt.Errorf("cannot read installer payload: %w", err)
		}
	} else {
		selfExe, e := os.Executable()
		if e != nil {
			return false, nil
		}
		f, e := os.Open(selfExe)
		if e != nil {
			return false, nil
		}
		defer f.Close()

		st, e := f.Stat()
		if e != nil || st.Size() < 32 {
			return false, nil
		}
		var trailer [16]byte
		if _, e := f.ReadAt(trailer[:], st.Size()-16); e != nil {
			return false, nil
		}
		if string(trailer[8:16]) != trailerMagic {
			return false, nil
		}
		zipSize := int64(binary.LittleEndian.Uint64(trailer[0:8]))
		zipOffset := st.Size() - 16 - zipSize
		if zipSize <= 0 || zipOffset < 0 {
			return false, fmt.Errorf("corrupt installer payload")
		}
		zr, err = zip.NewReader(io.NewSectionReader(f, zipOffset, zipSize), zipSize)
		if err != nil {
			return false, fmt.Errorf("cannot read installer payload: %w", err)
		}
	}

	allowed := map[string]bool{
		"DariusDB.exe":           true,
		"DariusDB-Launcher.exe":  true,
		"DariusDB-Repair.exe":    true,
		"DariusDB-Uninstall.exe": true,
		"DariusDB-Updater.exe":   true,
		"darius.exe":             true,
		"LICENSE":                true,
		"README.md":              true,
		"GUIDE.md":               true,
	}
	pct := 25
	for _, zf := range zr.File {
		base := filepath.Base(zf.Name)
		if !allowed[base] {
			continue
		}
		if pct < 70 {
			pct += 6
		}
		step(pct, "Extracting "+base)
		rc, err := zf.Open()
		if err != nil {
			return false, err
		}
		dest := filepath.Join(installDir, base)
		_ = os.Remove(dest + ".old")
		out, err := os.Create(dest)
		if err != nil {
			// If executable was briefly locked, move it aside to .old and retry
			_ = os.Rename(dest, dest+".old")
			out, err = os.Create(dest)
			if err != nil {
				rc.Close()
				return false, err
			}
		}
		_, cerr := io.Copy(out, rc)
		rc.Close()
		out.Close()
		if cerr != nil {
			return false, cerr
		}
	}
	return true, nil
}

func copyFromLocalBuild(installDir string, step func(int, string)) error {
	selfExe, _ := os.Executable()
	selfDir := filepath.Dir(selfExe)
	repoRoot := filepath.Dir(selfDir)

	findFile := func(name string) string {
		for _, c := range []string{
			filepath.Join(selfDir, name),
			filepath.Join(repoRoot, "build", "bin", name),
			filepath.Join(repoRoot, name),
		} {
			if fileExists(c) {
				return c
			}
		}
		return ""
	}

	if findFile("DariusDB.exe") == "" {
		return fmt.Errorf("DariusDB.exe was not found next to the installer or in build\\bin\\")
	}
	pct := 25
	for _, name := range winui.CoreProgramFiles {
		src := findFile(name)
		if src == "" {
			continue
		}
		if pct < 70 {
			pct += 6
		}
		step(pct, "Installing "+name)
		if err := copyFile(src, filepath.Join(installDir, name)); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	if strings.EqualFold(filepath.Clean(src), filepath.Clean(dst)) {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func configureAutoStart(installDir string, enable bool) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if !enable {
		_ = k.DeleteValue("DariusDB")
		return
	}
	mainExe := filepath.Join(installDir, "DariusDB.exe")
	_ = k.SetStringValue("DariusDB", fmt.Sprintf(`"%s" --minimized`, mainExe))
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// detectExistingInstallation returns the existing install directory if Darius DB
// is already installed (via HKCU Uninstall registry key or target installDir).
func detectExistingInstallation(targetDir string) string {
	if k, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE); err == nil {
		loc, _, err := k.GetStringValue("InstallLocation")
		k.Close()
		if err == nil && loc != "" && fileExists(filepath.Join(loc, "DariusDB.exe")) {
			return loc
		}
	}
	if targetDir != "" && fileExists(filepath.Join(targetDir, "DariusDB.exe")) {
		return targetDir
	}
	if fileExists(filepath.Join(defaultDir, "DariusDB.exe")) {
		return defaultDir
	}
	return ""
}

func detectInstalledVersion(installDir string) string {
	if k, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE); err == nil {
		loc, _, _ := k.GetStringValue("InstallLocation")
		ver, _, errV := k.GetStringValue("DisplayVersion")
		k.Close()
		if errV == nil && strings.TrimSpace(ver) != "" {
			if loc == "" || strings.EqualFold(filepath.Clean(loc), filepath.Clean(installDir)) {
				return strings.TrimPrefix(strings.TrimSpace(ver), "v")
			}
		}
	}
	return ""
}
