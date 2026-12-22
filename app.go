package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"dariusdb/internal/core"
	"dariusdb/internal/tray"
)

const (
	AppName         = "Darius DB (Lite Version 0.1.6)"
	AppVersion      = "0.1.6"
	AppAuthor       = "Darius Cumpio"
	AppBuiltBy      = "Darius Cumpio"
	AppCreated      = "November 19, 2026"
	AppYear         = 2026
	AppLicense      = "MIT"
	AppRepo         = "https://github.com/dcquijano/Darius-DB-Lite-Version-With-Login"
	AppInstallerURL = "https://github.com/dcquijano/Darius-DB-Lite-Version-With-Login/releases"
)

type AppInfo struct {
	Name         string     `json:"name"`
	Version      string     `json:"version"`
	Author       string     `json:"author"`
	BuiltBy      string     `json:"builtBy"`
	Created      string     `json:"created"`
	Year         int        `json:"year"`
	License      string     `json:"license"`
	Repo         string     `json:"repo"`
	InstallerURL string     `json:"installerUrl"`
	Root         string     `json:"root"`
	Paths        core.Paths `json:"paths"`
}

type ConfigFileResult struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Exists  bool   `json:"exists"`
	Hint    string `json:"hint,omitempty"`
}

type App struct {
	ctx      context.Context
	paths    *core.Paths
	settings *core.SettingsStore
	mgr      *core.Manager
	dl       *core.Downloader
	term     *core.Terminal
	sched    *core.Scheduler
	tr       *tray.Tray

	mu               sync.Mutex
	quitting         bool
	forceShow        bool
	justUpdated      bool
	skipAdopt        bool
	authenticated    bool
	failedLogins     int
	loginLockedUntil time.Time

	syncMu     sync.Mutex
	syncCancel context.CancelFunc
	syncActive bool
}

func NewApp(paths *core.Paths, st *core.SettingsStore) *App {
	return NewAppWithOptions(paths, st, false)
}

func NewAppWithOptions(paths *core.Paths, st *core.SettingsStore, skipAdopt bool) *App {
	a := &App{
		paths:     paths,
		settings:  st,
		skipAdopt: skipAdopt,
	}
	a.mgr = core.NewManagerWithOptions(paths, st, a.emitStatus, skipAdopt)
	a.dl = core.NewDownloader(paths, a.emitProgress, func(engine, name string) {
		a.mgr.OnInstalled(engine, name)
	})
	a.term = core.NewTerminal(paths, st, a.mgr, nil)
	a.sched = core.NewScheduler(paths, st, a.mgr, func() {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "schedules-updated", a.Schedules())
		}
	}, func(prog core.CloudSyncProgress) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "cloud-sync-progress", prog)
		}
	})
	a.sched.SetScheduleProgressCallback(func(prog core.ScheduleRunProgress) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "schedule-run-progress", prog)
		}
	})
	a.sched.SetSyncLogCallback(func(entry core.SyncLogEntry) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "sync-log-updated", entry)
		}
	})
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	go core.ApplyWindowIconFromPNG(AppName, tray.DefaultIconPNG)

	tr, err := tray.Start(tray.Config{
		Tag:       core.InstanceTag(a.paths.Root),
		Tooltip:   AppName,
		IconPNG:   tray.DefaultIconPNG,
		OnShow:    a.ShowWindow,
		BuildMenu: a.buildTrayMenu,
	})
	if err == nil {
		a.tr = tr
		go func() {
			tr.SetTooltip(a.trayTooltip())
		}()
	}

	if a.sched != nil {
		a.sched.Start()
	}

	if a.settings.Get().AutoStartServices && !a.skipAdopt && !a.justUpdated {
		go func() { _ = a.mgr.StartAutoRun() }()
	}
}

func (a *App) domReady(ctx context.Context) {
	if a.forceShow || a.justUpdated {
		runtime.WindowUnminimise(ctx)
		runtime.WindowShow(ctx)
		go core.ForceShowWindow(AppName)
	}
	if a.justUpdated {
		runtime.EventsEmit(ctx, "app-updated", core.CLIAppBuild)
	}
}

func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	a.mu.Lock()
	q := a.quitting
	a.mu.Unlock()
	if !q && a.settings.Get().CloseToTray && a.tr != nil {
		runtime.WindowHide(ctx)
		return true
	}
	return false
}

func (a *App) shutdown(ctx context.Context) {
	if a.sched != nil {
		a.sched.Stop()
	}
	if a.settings.Get().StopOnExit {
		_ = a.mgr.StopAll()
	}
	if a.tr != nil {
		a.tr.Close()
	}
}

func (a *App) emitStatus() {
	if a.mgr == nil {
		return
	}
	st := a.mgr.Status()
	if a.tr != nil {
		a.tr.SetTooltip(a.trayTooltipFrom(st))
	}
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "status", st)
	}
}

func (a *App) emitProgress(p core.Progress) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "download", p)
	}
}

func (a *App) trayTooltip() string {
	return a.trayTooltipFrom(a.mgr.Status())
}

func (a *App) trayTooltipFrom(st []core.ServiceStatus) string {
	if !a.isAuthenticated() {
		return "Darius DB (Lite Version 0.1.6) — Locked (Sign in required)"
	}
	var running []string
	for _, s := range st {
		if s.State == core.StateRunning {
			running = append(running, s.Name)
		}
	}
	if len(running) == 0 {
		return "Darius DB (Lite Version 0.1.6) — All services stopped"
	}
	return fmt.Sprintf("Darius DB (Lite Version 0.1.6) — Running: %s", strings.Join(running, ", "))
}

func (a *App) buildTrayMenu() []tray.MenuItem {
	authed := a.isAuthenticated()
	st := a.mgr.Status()
	openLabel := "Open Darius DB (Lite Version 0.1.6)"
	if !authed {
		openLabel = "Sign In to Darius DB (Lite Version 0.1.6)..."
	}
	items := []tray.MenuItem{
		{Label: openLabel, Default: true, Action: a.ShowWindow},
		{Separator: true},
	}
	if !authed {
		items = append(items,
			tray.MenuItem{Label: "🔒 Locked — Login && password required", Disabled: true},
			tray.MenuItem{Separator: true},
		)
	}
	items = append(items,
		tray.MenuItem{
			Label:    "Start All",
			Disabled: !authed,
			Action: func() {
				if !a.isAuthenticated() {
					a.ShowWindow()
					return
				}
				_ = a.mgr.StartAll()
			},
		},
		tray.MenuItem{
			Label:    "Stop All",
			Disabled: !authed,
			Action: func() {
				if !a.isAuthenticated() {
					a.ShowWindow()
					return
				}
				_ = a.mgr.StopAll()
			},
		},
		tray.MenuItem{Separator: true},
	)
	for _, s := range st {
		s := s
		switch s.State {
		case core.StateNotInstalled:
			items = append(items, tray.MenuItem{
				Label:    fmt.Sprintf("○ %s (not installed)", s.Name),
				Disabled: true,
			})
		case core.StateRunning:
			items = append(items, tray.MenuItem{
				Label:    fmt.Sprintf("● %s (:%d) — Stop", s.Name, s.Port),
				Disabled: !authed,
				Action: func() {
					if !a.isAuthenticated() {
						a.ShowWindow()
						return
					}
					_ = a.mgr.Stop(s.Engine)
				},
			})
		case core.StateStarting, core.StateStopping:
			items = append(items, tray.MenuItem{
				Label:    fmt.Sprintf("◐ %s — %s...", s.Name, s.State),
				Disabled: true,
			})
		default:
			items = append(items, tray.MenuItem{
				Label:    fmt.Sprintf("○ %s (:%d) — Start", s.Name, s.Port),
				Disabled: !authed,
				Action: func() {
					if !a.isAuthenticated() {
						a.ShowWindow()
						return
					}
					_ = a.mgr.Start(s.Engine)
				},
			})
		}
	}
	items = append(items,
		tray.MenuItem{Separator: true},
		tray.MenuItem{
			Label:    "Open Built-in Terminal",
			Disabled: !authed,
			Action: func() {
				if !a.isAuthenticated() {
					a.ShowWindow()
					return
				}
				a.ShowWindow()
				if a.ctx != nil {
					runtime.EventsEmit(a.ctx, "navigate", "terminal")
				}
			},
		},
		tray.MenuItem{
			Label:    "Open Data Folder",
			Disabled: !authed,
			Action: func() {
				if !a.isAuthenticated() {
					a.ShowWindow()
					return
				}
				_ = a.OpenFolder("data")
			},
		},
		tray.MenuItem{Separator: true},
	)
	if authed {
		items = append(items, tray.MenuItem{
			Label: "Logout (Lock Darius DB)",
			Action: func() {
				_ = a.Logout()
			},
		})
	}
	items = append(items, tray.MenuItem{
		Label:    "Quit Darius DB (Lite Version 0.1.6)",
		Disabled: !authed,
		Action: func() {
			if !a.isAuthenticated() {
				a.ShowWindow()
				return
			}
			a.QuitApp()
		},
	})
	return items
}

// ---------------------------------------------------------------- Window & Info

func (a *App) Info() AppInfo {
	return AppInfo{
		Name:         AppName,
		Version:      AppVersion,
		Author:       AppAuthor,
		BuiltBy:      AppBuiltBy,
		Created:      AppCreated,
		Year:         AppYear,
		License:      AppLicense,
		Repo:         AppRepo,
		InstallerURL: AppInstallerURL,
		Root:         a.paths.Root,
		Paths:        *a.paths,
	}
}

func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
}

func (a *App) HideToTray() {
	if a.ctx != nil && a.tr != nil {
		runtime.WindowHide(a.ctx)
	}
}

func (a *App) QuitApp() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// ---------------------------------------------------------------- Services

func (a *App) Status() []core.ServiceStatus { return a.mgr.Status() }
func (a *App) Start(engine string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.mgr.Start(engine)
}
func (a *App) Stop(engine string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.mgr.Stop(engine)
}
func (a *App) Restart(engine string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.mgr.Restart(engine)
}
func (a *App) StartAll() error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.mgr.StartAll()
}
func (a *App) StopAll() error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.mgr.StopAll()
}
func (a *App) SetActive(engine, name string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.mgr.SetActive(engine, name)
}
func (a *App) Uninstall(engine, name string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.mgr.Uninstall(engine, name)
}

// ---------------------------------------------------------------- Catalog & Downloads

func (a *App) Catalog() core.Catalog { return core.LoadCatalog(a.paths) }

func (a *App) RefreshCatalog() (core.Catalog, error) {
	s := a.settings.Get()
	return core.RefreshCatalogWithToken(a.paths, s.CatalogURL, s.GitHubToken)
}

func (a *App) AddCatalogEntry(engine, version, url, note string) (core.Catalog, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return core.AddCustomCatalogEntry(a.paths, engine, version, url, note)
}

func (a *App) Install(engine, version, url string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.dl.Install(engine, version, url)
}

func (a *App) InstallFromZip(engine string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", errors.New("window not ready")
	}
	eng, err := core.GetEngine(engine)
	if err != nil {
		return "", err
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select " + eng.Name() + " portable ZIP archive",
		Filters: []runtime.FileFilter{
			{DisplayName: "ZIP Archives (*.zip)", Pattern: "*.zip"},
		},
	})
	if err != nil || path == "" {
		return "", err
	}
	return a.dl.InstallZip(engine, path)
}

func (a *App) CancelInstall(engine, version string) { a.dl.Cancel(engine, version) }
func (a *App) ActiveDownloads() []string            { return a.dl.Active() }

func (a *App) CheckPrerequisites() core.PrereqStatus {
	return core.CheckPrerequisites(a.paths, a.settings.Engine("mysql").Version)
}

func (a *App) InstallPrerequisite(kind string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.dl.InstallPrerequisite(kind)
}

// ---------------------------------------------------------------- Config & Logs

func (a *App) configPathFor(engine string) (string, error) {
	eng, err := core.GetEngine(engine)
	if err != nil {
		return "", err
	}
	if err := core.EnsureConfig(a.paths, engine); err != nil {
		return "", err
	}
	es := a.settings.Engine(engine)
	inst, ok := core.FindInstallation(a.paths, engine, es.Version)
	if !ok {
		// For MariaDB / MySQL / Redis, config file doesn't depend on installation
		if engine != "postgresql" {
			return eng.ConfigFile(a.paths, core.Installation{}), nil
		}
		return "", fmt.Errorf("%s is not installed yet", eng.Name())
	}
	return eng.ConfigFile(a.paths, inst), nil
}

func (a *App) ReadConfig(engine string) (*ConfigFileResult, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	path, err := a.configPathFor(engine)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &ConfigFileResult{
			Path:   path,
			Exists: false,
			Hint:   "PostgreSQL creates postgresql.conf inside its data folder on first start. Start PostgreSQL once to edit it.",
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return &ConfigFileResult{
		Path:    path,
		Content: strings.ReplaceAll(string(b), "\r\n", "\n"),
		Exists:  true,
	}, nil
}

func (a *App) SaveConfig(engine, content string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	path, err := a.configPathFor(engine)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\n", "\r\n")
	if err := os.WriteFile(path, []byte(normalized), 0o644); err != nil {
		return err
	}
	if engine == "php" {
		_, _ = core.SyncManagedPHPIni(a.paths)
	}
	return nil
}

func (a *App) OpenConfigExternal(engine string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	path, err := a.configPathFor(engine)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("config file does not exist yet: %s", path)
	}
	return core.OpenInNotepad(path)
}

func (a *App) ReadLog(engine string) string {
	if !a.isAuthenticated() {
		return ""
	}
	return a.mgr.ReadLog(engine, 64*1024)
}
func (a *App) ClearLog(engine string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.mgr.ClearLog(engine)
}

// ---------------------------------------------------------------- Built-in Terminal

func (a *App) TerminalState() core.TerminalState {
	if !a.isAuthenticated() {
		return core.TerminalState{}
	}
	return a.term.State()
}
func (a *App) TerminalBanner() string {
	if !a.isAuthenticated() {
		return ""
	}
	return a.term.Banner()
}
func (a *App) TerminalSetMode(mode string) (*core.TerminalExecResult, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return a.term.SetMode(mode)
}
func (a *App) TerminalExec(line string) (*core.TerminalExecResult, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return a.term.Exec(line)
}
func (a *App) TerminalCancel() { a.term.Cancel() }

// ---------------------------------------------------------------- Folders, Terminal & Helpers

func (a *App) OpenFolder(kind string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	switch kind {
	case "root":
		return core.OpenFolder(a.paths.Root)
	case "www":
		return core.OpenFolder(a.paths.Www)
	case "data":
		return core.OpenFolder(a.paths.Data)
	case "bin":
		return core.OpenFolder(a.paths.Bin)
	case "etc":
		return core.OpenFolder(a.paths.Etc)
	case "logs":
		return core.OpenFolder(a.paths.Logs)
	case "backups":
		_ = os.MkdirAll(a.paths.Backups, 0o755)
		return core.OpenFolder(a.paths.Backups)
	default:
		if strings.HasPrefix(kind, "data:") {
			id := strings.TrimPrefix(kind, "data:")
			eng, err := core.GetEngine(id)
			if err != nil {
				return err
			}
			if inst, ok := core.FindInstallation(a.paths, id, a.settings.Engine(id).Version); ok {
				return core.OpenFolder(eng.DataDir(a.paths, inst))
			}
			return core.OpenFolder(a.paths.Data)
		}
		return fmt.Errorf("unknown folder %q", kind)
	}
}

// OpenPath opens Windows Explorer pointing at a file (selected) or folder.
func (a *App) OpenPath(path string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return core.RevealPath(path)
}

func (a *App) OpenTerminal() error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	s := a.settings.Get()
	env := map[string]string{
		"DARIUSDB_HOME": a.paths.Root,
	}
	banner := []string{
		"Darius DB Terminal (portable database tools are in PATH)",
	}

	if pg := s.Engines["postgresql"]; pg != nil {
		env["PGHOST"] = "127.0.0.1"
		env["PGPORT"] = strconv.Itoa(pg.Port)
		if pg.User != "" {
			env["PGUSER"] = pg.User
		}
	}
	if m := s.Engines["mariadb"]; m != nil && m.Version != "" {
		env["MYSQL_HOST"] = "127.0.0.1"
		env["MYSQL_TCP_PORT"] = strconv.Itoa(m.Port)
	} else if m := s.Engines["mysql"]; m != nil && m.Version != "" {
		env["MYSQL_HOST"] = "127.0.0.1"
		env["MYSQL_TCP_PORT"] = strconv.Itoa(m.Port)
	}

	for _, st := range a.mgr.Status() {
		if st.Active == "" {
			continue
		}
		cli := ""
		switch st.Engine {
		case "apache":
			cli = fmt.Sprintf("http://localhost:%d/  (www/)", st.Port)
		case "php":
			cli = fmt.Sprintf("php -v  |  http://localhost:%d/", st.Port)
		case "mariadb":
			cli = fmt.Sprintf("mariadb -u %s -P %d", fallback(s.Engines["mariadb"].User, "root"), st.Port)
		case "mysql":
			cli = fmt.Sprintf("mysql -u %s -P %d", fallback(s.Engines["mysql"].User, "root"), st.Port)
		case "postgresql":
			cli = fmt.Sprintf("psql -U %s -p %d", fallback(s.Engines["postgresql"].User, "postgres"), st.Port)
		case "mssql":
			cli = "sqlcmd -S (localdb)\\MSSQLLocalDB -E"
		case "redis":
			cli = fmt.Sprintf("redis-cli -p %d", st.Port)
		case "mailpit":
			cli = fmt.Sprintf("http://localhost:%d/  (SMTP :1025)", st.Port)
		}
		banner = append(banner, fmt.Sprintf("  %-11s %-18s port %-5d  (%s)", st.Name, st.Active, st.Port, cli))
	}
	if len(banner) == 1 {
		banner = append(banner, "  No engines installed yet. Install one from the Versions tab.")
	}
	return core.OpenTerminal(a.paths.Root, a.mgr.ClientPaths(), env, banner)
}

func (a *App) resolveTarget(engine string) (string, core.EngineSettings, *core.CloudConnection) {
	if strings.HasPrefix(engine, "cloud:") {
		id := strings.TrimPrefix(engine, "cloud:")
		for _, cc := range a.settings.Get().CloudConnections {
			if cc.ID == id {
				nc := cc.Normalized()
				return nc.Engine, nc.ToEngineSettings(), &nc
			}
		}
	}
	return engine, a.settings.Engine(engine), nil
}

func (a *App) resolveTargetStrict(engine string) (string, core.EngineSettings, *core.CloudConnection, error) {
	if strings.HasPrefix(engine, "cloud:") {
		id := strings.TrimPrefix(engine, "cloud:")
		for _, cc := range a.settings.Get().CloudConnections {
			if cc.ID == id {
				nc := cc.Normalized()
				return nc.Engine, nc.ToEngineSettings(), &nc, nil
			}
		}
		return "", core.EngineSettings{}, nil, fmt.Errorf("cloud profile %q not found — select a Cloud connection or switch to a Local engine", id)
	}
	return engine, a.settings.Engine(engine), nil, nil
}

func (a *App) ConnectionString(engine, dbName string) string {
	if !a.isAuthenticated() {
		return ""
	}
	realEng, es, cloud := a.resolveTarget(engine)
	if cloud != nil {
		if uri, err := core.IDESnippet(realEng, es, fallback(dbName, cloud.Database)); err == nil && uri != "" {
			if raw, rerr := a.rawCloudURI(realEng, es, fallback(dbName, cloud.Database)); rerr == nil {
				return raw
			}
		}
	}
	switch realEng {
	case "apache", "php":
		return fmt.Sprintf("http://localhost:%d/", es.Port)
	case "mailpit":
		return fmt.Sprintf("smtp://127.0.0.1:1025 (Web Inbox: http://localhost:%d/)", es.Port)
	case "mariadb", "mysql":
		host := fallback(strings.TrimSpace(es.Host), "127.0.0.1")
		auth := url.User(es.User).String()
		if es.Password != "" {
			auth = url.UserPassword(es.User, es.Password).String()
		}
		return fmt.Sprintf("mysql://%s@%s:%d/%s", auth, host, es.Port, dbName)
	case "postgresql":
		host := fallback(strings.TrimSpace(es.Host), "127.0.0.1")
		auth := url.User(es.User).String()
		if es.Password != "" {
			auth = url.UserPassword(es.User, es.Password).String()
		}
		if dbName == "" {
			dbName = fallback(es.DefaultDB, "postgres")
		}
		return fmt.Sprintf("postgresql://%s@%s:%d/%s", auth, host, es.Port, dbName)
	case "mssql":
		if dbName == "" {
			dbName = fallback(es.DefaultDB, "master")
		}
		if cloud != nil && cloud.Host != "" {
			srv := cloud.Host
			if es.Port > 0 {
				srv = fmt.Sprintf("%s,%d", cloud.Host, es.Port)
			}
			return fmt.Sprintf("Server=%s;Database=%s;User Id=%s;Password=%s;Encrypt=True;TrustServerCertificate=True;", srv, dbName, es.User, es.Password)
		}
		srv := core.MSSQLServerName()
		return fmt.Sprintf("Server=%s;Database=%s;Trusted_Connection=True;TrustServerCertificate=True;", srv, dbName)
	case "redis":
		host := fallback(strings.TrimSpace(es.Host), "127.0.0.1")
		if es.Password != "" {
			return fmt.Sprintf("redis://:%s@%s:%d/0", url.QueryEscape(es.Password), host, es.Port)
		}
		return fmt.Sprintf("redis://%s:%d/0", host, es.Port)
	default:
		return ""
	}
}

func (a *App) rawCloudURI(realEng string, es core.EngineSettings, dbName string) (string, error) {
	// Used internally to pick clean URI formatting for cloud targets
	return a.ConnectionStringDirect(realEng, es, dbName), nil
}

func (a *App) ConnectionStringDirect(realEng string, es core.EngineSettings, dbName string) string {
	if !a.isAuthenticated() {
		return ""
	}
	host := fallback(strings.TrimSpace(es.Host), "127.0.0.1")
	switch realEng {
	case "mariadb", "mysql":
		auth := url.User(es.User).String()
		if es.Password != "" {
			auth = url.UserPassword(es.User, es.Password).String()
		}
		return fmt.Sprintf("mysql://%s@%s:%d/%s", auth, host, es.Port, dbName)
	case "postgresql":
		auth := url.User(es.User).String()
		if es.Password != "" {
			auth = url.UserPassword(es.User, es.Password).String()
		}
		if dbName == "" {
			dbName = fallback(es.DefaultDB, "postgres")
		}
		q := ""
		if es.SSLMode != "" && es.SSLMode != "none" && es.SSLMode != "disable" {
			q = "?sslmode=" + url.QueryEscape(es.SSLMode)
		}
		return fmt.Sprintf("postgresql://%s@%s:%d/%s%s", auth, host, es.Port, dbName, q)
	case "mssql":
		if dbName == "" {
			dbName = fallback(es.DefaultDB, "master")
		}
		srv := host
		if es.Port > 0 {
			srv = fmt.Sprintf("%s,%d", host, es.Port)
		}
		return fmt.Sprintf("Server=%s;Database=%s;User Id=%s;Password=%s;Encrypt=True;TrustServerCertificate=True;", srv, dbName, es.User, es.Password)
	case "redis":
		scheme := "redis"
		if es.SSLMode == "require" || es.SSLMode == "skip-verify" {
			scheme = "rediss"
		}
		if es.Password != "" {
			return fmt.Sprintf("%s://:%s@%s:%d/0", scheme, url.QueryEscape(es.Password), host, es.Port)
		}
		return fmt.Sprintf("%s://%s:%d/0", scheme, host, es.Port)
	default:
		return ""
	}
}

func (a *App) IDESnippet(engine, dbName string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	realEng, es, cloud := a.resolveTarget(engine)
	if cloud != nil && dbName == "" {
		dbName = cloud.Database
	}
	return core.IDESnippet(realEng, es, dbName)
}

func (a *App) RegisterCLIInPath() error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	dirs := append([]string{a.paths.Root}, a.mgr.ClientPaths()...)
	return core.UpdateUserPath(dirs, true)
}

func fallback(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// ---------------------------------------------------------------- Auth & Credentials

func (a *App) isAuthenticated() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.authenticated
}

func (a *App) requireAuth() error {
	if !a.isAuthenticated() {
		return errors.New("authentication required — please sign in first")
	}
	return nil
}

func (a *App) refreshTrayTooltip() {
	if a.tr != nil && a.mgr != nil {
		go a.tr.SetTooltip(a.trayTooltip())
	}
}

func (a *App) authStatusLocked() core.AuthStatus {
	cur := a.settings.Get()
	return core.AuthStatus{
		Authenticated: a.authenticated,
		Username:      core.EffectiveAuthUsername(cur.Auth),
		IsDefault:     core.IsDefaultAuthCredentials(cur.Auth),
	}
}

func (a *App) GetAuthStatus() core.AuthStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.authStatusLocked()
}

const (
	loginMaxFailuresBeforeLock = 5
	loginBaseLockDuration      = 15 * time.Second
	loginMaxLockDuration       = 5 * time.Minute
	minCustomPasswordLen       = 8
)

func (a *App) Login(username, password string) (core.AuthStatus, error) {
	a.mu.Lock()
	if now := time.Now(); now.Before(a.loginLockedUntil) {
		wait := int(time.Until(a.loginLockedUntil).Seconds()) + 1
		a.mu.Unlock()
		return core.AuthStatus{}, fmt.Errorf("too many failed sign-in attempts — try again in %ds", wait)
	}
	a.mu.Unlock()

	u := strings.TrimSpace(username)
	if u == "" || password == "" {
		return core.AuthStatus{}, errors.New("username and password are required")
	}
	cur := a.settings.Get()
	if !core.VerifyCredentials(cur.Auth, u, password) {
		a.mu.Lock()
		a.failedLogins++
		fails := a.failedLogins
		if fails >= loginMaxFailuresBeforeLock {
			shift := fails - loginMaxFailuresBeforeLock
			if shift > 5 {
				shift = 5
			}
			lockDur := loginBaseLockDuration * time.Duration(1<<shift)
			if lockDur > loginMaxLockDuration {
				lockDur = loginMaxLockDuration
			}
			a.loginLockedUntil = time.Now().Add(lockDur)
		}
		a.mu.Unlock()
		if fails >= loginMaxFailuresBeforeLock {
			return core.AuthStatus{}, errors.New("invalid username or password — account temporarily locked due to repeated failures")
		}
		return core.AuthStatus{}, errors.New("invalid username or password")
	}
	a.mu.Lock()
	a.failedLogins = 0
	a.loginLockedUntil = time.Time{}
	a.authenticated = true
	st := a.authStatusLocked()
	a.mu.Unlock()
	a.refreshTrayTooltip()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "auth-changed", st)
	}
	return st, nil
}

func (a *App) Logout() core.AuthStatus {
	a.mu.Lock()
	a.authenticated = false
	st := a.authStatusLocked()
	a.mu.Unlock()
	a.refreshTrayTooltip()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "auth-changed", st)
	}
	return st
}

func (a *App) UpdateCredentials(currentPassword, newUsername, newPassword string) (core.AuthStatus, error) {
	a.mu.Lock()
	authed := a.authenticated
	a.mu.Unlock()
	if !authed {
		return core.AuthStatus{}, errors.New("please sign in first")
	}
	cur := a.settings.Get()
	curUser := core.EffectiveAuthUsername(cur.Auth)
	if !core.VerifyCredentials(cur.Auth, curUser, currentPassword) {
		return core.AuthStatus{}, errors.New("current password is incorrect")
	}
	newUser := strings.TrimSpace(newUsername)
	if newUser == "" {
		return core.AuthStatus{}, errors.New("username cannot be empty")
	}
	if len(newUser) > 64 {
		return core.AuthStatus{}, errors.New("username must be 64 characters or fewer")
	}
	if newPassword == "" && strings.EqualFold(newUser, curUser) {
		return core.AuthStatus{}, errors.New("enter a new username or new password")
	}
	var hash string
	if newPassword != "" {
		if len(newPassword) < minCustomPasswordLen {
			return core.AuthStatus{}, fmt.Errorf("new password must be at least %d characters", minCustomPasswordLen)
		}
		var err error
		hash, err = core.HashAuthPassword(newPassword)
		if err != nil {
			return core.AuthStatus{}, err
		}
	} else if cur.Auth != nil && strings.TrimSpace(cur.Auth.PasswordHash) != "" {
		hash = cur.Auth.PasswordHash
	} else {
		var err error
		hash, err = core.HashAuthPassword(core.DefaultAuthPassword)
		if err != nil {
			return core.AuthStatus{}, err
		}
	}
	if err := a.settings.Update(func(s *core.Settings) {
		s.Auth = &core.AuthSettings{
			Username:     newUser,
			PasswordHash: hash,
		}
	}); err != nil {
		return core.AuthStatus{}, err
	}
	a.mu.Lock()
	st := a.authStatusLocked()
	a.mu.Unlock()
	return st, nil
}

// ResetCredentialsToDefault resets the login username and password back to the
// built-in defaults (dariusdb / admin) by clearing custom AuthSettings in settings.json.
// Databases, websites, backups, and engine configs remain untouched, and the app stays
// locked until the user signs in again. When unauthenticated, an interactive native OS
// confirmation dialog is required so WebView scripts cannot silently reset credentials.
func (a *App) ResetCredentialsToDefault() (core.AuthStatus, error) {
	if !a.isAuthenticated() {
		if a.ctx == nil {
			return core.AuthStatus{}, errors.New("authentication required — interactive confirmation unavailable")
		}
		choice, err := runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{
			Type:          runtime.QuestionDialog,
			Title:         "Confirm Login Reset — Darius DB",
			Message:       "Reset Darius DB login credentials back to default (dariusdb / admin)?\n\nYour databases, websites, backups, and configs will remain untouched.",
			Buttons:       []string{"Yes", "No"},
			DefaultButton: "No",
			CancelButton:  "No",
		})
		if err != nil {
			return core.AuthStatus{}, fmt.Errorf("confirmation dialog failed: %w", err)
		}
		if !strings.EqualFold(strings.TrimSpace(choice), "Yes") && !strings.EqualFold(strings.TrimSpace(choice), "Ok") {
			return core.AuthStatus{}, errors.New("login reset cancelled")
		}
	}
	if err := a.settings.Update(func(s *core.Settings) {
		s.Auth = nil
	}); err != nil {
		return core.AuthStatus{}, err
	}
	a.mu.Lock()
	a.authenticated = false
	a.failedLogins = 0
	a.loginLockedUntil = time.Time{}
	st := a.authStatusLocked()
	a.mu.Unlock()
	a.refreshTrayTooltip()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "auth-changed", st)
	}
	return st, nil
}

// ---------------------------------------------------------------- Settings

type AppearanceSettings struct {
	Theme   string `json:"theme"`
	Density string `json:"density"`
}

// GetAppearance returns only non-sensitive UI theme/density preferences so the
// Login Gate can paint accurately before sign-in without exposing settings or secrets.
func (a *App) GetAppearance() AppearanceSettings {
	s := a.settings.Get()
	density := s.Density
	if density != "compact" {
		density = "comfortable"
	}
	return AppearanceSettings{
		Theme:   fallback(s.Theme, "system"),
		Density: density,
	}
}

func redactSettingsForWebView(s core.Settings) core.Settings {
	// Never expose password hashes or the saved GitHub PAT to the frontend WebView.
	s.Auth = nil
	s.GitHubToken = ""
	return s
}

func (a *App) GetSettings() core.Settings {
	s := a.settings.Get()
	if !a.isAuthenticated() {
		return core.Settings{
			Theme:   s.Theme,
			Density: s.Density,
		}
	}
	return redactSettingsForWebView(s)
}

func (a *App) SaveSettings(s core.Settings) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	for id, es := range s.Engines {
		if es.Port < 1 || es.Port > 65535 {
			return fmt.Errorf("invalid port for %s: %d (must be 1–65535)", id, es.Port)
		}
	}
	prev := a.settings.Get()
	// Preserve active version selections, auth credentials, and saved cloud/schedule entries
	for id, es := range s.Engines {
		if es.Version == "" && prev.Engines[id] != nil {
			es.Version = prev.Engines[id].Version
		}
	}
	s.Auth = prev.Auth
	if strings.TrimSpace(s.GitHubToken) == "" {
		s.GitHubToken = prev.GitHubToken
	}
	if s.CloudConnections == nil {
		s.CloudConnections = prev.CloudConnections
	}
	if s.Schedules == nil {
		s.Schedules = prev.Schedules
	}
	if err := a.settings.Replace(s); err != nil {
		return err
	}
	if s.RunOnBoot != prev.RunOnBoot {
		if err := core.SetRunOnBoot(s.RunOnBoot); err != nil {
			return fmt.Errorf("settings saved, but failed to update Windows startup: %v", err)
		}
	}
	a.emitStatus()
	return nil
}

// SetAutoRunConfig updates whether Darius DB auto-starts enabled services on launch
// and which individual engines are included in Auto Run & Start All.
func (a *App) SetAutoRunConfig(autoStartServices bool, enabledEngines map[string]bool) (core.Settings, error) {
	if err := a.requireAuth(); err != nil {
		return core.Settings{}, err
	}
	err := a.settings.Update(func(s *core.Settings) {
		s.AutoStartServices = autoStartServices
		for id, on := range enabledEngines {
			if es := s.Engines[id]; es != nil {
				es.Enabled = on
			}
		}
		if ap := s.Engines["apache"]; ap != nil {
			if ph := s.Engines["php"]; ph != nil {
				ph.Enabled = ap.Enabled
			}
		}
	})
	if err != nil {
		return core.Settings{}, err
	}
	a.emitStatus()
	return redactSettingsForWebView(a.settings.Get()), nil
}

// ---------------------------------------------------------------- Database Browser (Local & Cloud)

func (a *App) ListDatabases(engine string) ([]string, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return nil, err
	}
	return core.ListDatabases(realEng, es)
}

func (a *App) ListTables(engine, dbName string) ([]core.TableInfo, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return nil, err
	}
	return core.ListTables(realEng, es, dbName)
}

func (a *App) RunQuery(engine, dbName, query string) (*core.QueryResult, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return nil, err
	}
	return core.RunQuery(realEng, es, dbName, query)
}

func (a *App) RunQueryAll(engine, dbName, query string) (*core.QueryResult, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return nil, err
	}
	return core.RunQueryAll(realEng, es, dbName, query)
}

func (a *App) DescribeTable(engine, dbName, tableName string) ([]core.ColumnInfo, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return nil, err
	}
	return core.DescribeTable(realEng, es, dbName, tableName)
}

func (a *App) GetTableDetails(engine, dbName, tableName string) (*core.TableDetails, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return nil, err
	}
	return core.GetTableDetails(realEng, es, dbName, tableName)
}

func (a *App) GetDatabaseDiagram(engine, dbName string) (*core.DatabaseDiagramData, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return nil, err
	}
	return core.GetDatabaseDiagram(realEng, es, dbName)
}

func (a *App) InsertRow(engine, dbName, tableName string, values map[string]core.RowValue) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return err
	}
	return core.InsertRow(realEng, es, dbName, tableName, values)
}

func (a *App) UpdateRow(engine, dbName, tableName string, keys, updates map[string]core.RowValue, hasPK bool) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return err
	}
	return core.UpdateRow(realEng, es, dbName, tableName, keys, updates, hasPK)
}

func (a *App) DeleteRow(engine, dbName, tableName string, keys map[string]core.RowValue, hasPK bool) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return err
	}
	return core.DeleteRow(realEng, es, dbName, tableName, keys, hasPK)
}

func (a *App) CreateTable(engine, dbName, tableName string, cols []core.CreateTableColumn) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return err
	}
	return core.CreateTable(realEng, es, dbName, tableName, cols)
}

func (a *App) DropTable(engine, dbName, tableName string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return err
	}
	return core.DropTable(realEng, es, dbName, tableName)
}

func (a *App) CreateDatabase(engine, name, user, password string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return err
	}
	return core.CreateDatabase(realEng, es, name, user, password)
}

func (a *App) DropDatabase(engine, name string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return err
	}
	return core.DropDatabase(realEng, es, name)
}

type RestoreFileChoice struct {
	Path        string `json:"path"`
	SuggestedDB string `json:"suggestedDb"`
}

func (a *App) PickRestoreFile(engine string) (*RestoreFileChoice, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	if a.ctx == nil {
		return nil, errors.New("window not ready")
	}
	filters := []runtime.FileFilter{
		{DisplayName: "Database Imports & Backups (*.sql;*.zip;*.csv;*.bak;*.backup;*.dump)", Pattern: "*.sql;*.zip;*.csv;*.bak;*.backup;*.dump"},
		{DisplayName: "Full Backup Archive (*.zip)", Pattern: "*.zip"},
		{DisplayName: "SQL Script (*.sql)", Pattern: "*.sql"},
		{DisplayName: "CSV Data File (*.csv)", Pattern: "*.csv"},
		{DisplayName: "MS SQL Server Backup (*.bak)", Pattern: "*.bak"},
		{DisplayName: "All Files (*.*)", Pattern: "*.*"},
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "Select .sql, .csv, or .bak File to Import / Restore",
		Filters: filters,
	})
	if err != nil || path == "" {
		return nil, err
	}
	return &RestoreFileChoice{
		Path:        path,
		SuggestedDB: core.DeriveDBNameFromFile(path),
	}, nil
}

type ImportResult struct {
	Database string `json:"database"`
	Table    string `json:"table,omitempty"`
	Rows     int    `json:"rows,omitempty"`
	Message  string `json:"message"`
}

func (a *App) RestoreDatabase(engine, filePath, targetDB string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return "", err
	}
	return core.RestoreDatabase(a.paths, realEng, es, filePath, targetDB)
}

func (a *App) ImportDatabaseFile(engine, filePath, targetDB, targetTable string) (*ImportResult, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filePath)))
	if ext == ".csv" {
		dbName, count, err := core.ImportCSV(realEng, es, filePath, targetDB, targetTable)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(targetTable) == "" {
			targetTable = core.DeriveDBNameFromFile(filePath)
		}
		return &ImportResult{
			Database: dbName,
			Table:    targetTable,
			Rows:     count,
			Message:  fmt.Sprintf("Imported %d CSV row(s) into %s.%s", count, dbName, targetTable),
		}, nil
	}
	dbName, err := core.RestoreDatabase(a.paths, realEng, es, filePath, targetDB)
	if err != nil {
		return nil, err
	}
	return &ImportResult{
		Database: dbName,
		Message:  fmt.Sprintf("Successfully imported %q into database %q", filepath.Base(filePath), dbName),
	}, nil
}

func (a *App) BackupDatabaseDialog(engine, dbName, format string) (string, error) {
	return a.ExportDatabaseDialog(engine, dbName, nil, format, true, true)
}

func (a *App) ExportDatabaseDialog(engine, dbName string, tables []string, format string, includeSchema, includeData bool) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", errors.New("window not ready")
	}
	if strings.TrimSpace(dbName) == "" {
		return "", errors.New("select a database to export first")
	}
	ext := strings.ToLower(strings.TrimPrefix(format, "."))
	if ext == "" {
		if engine == "mssql" && len(tables) == 0 {
			ext = "bak"
		} else {
			ext = "sql"
		}
	}
	suffix := ""
	if len(tables) == 1 {
		suffix = "_" + strings.ReplaceAll(tables[0], ".", "_")
	} else if len(tables) > 1 {
		suffix = fmt.Sprintf("_%dtables", len(tables))
	}
	defaultName := fmt.Sprintf("%s%s_%s.%s", dbName, suffix, time.Now().Format("20060102"), ext)
	var filters []runtime.FileFilter
	switch ext {
	case "zip":
		filters = []runtime.FileFilter{
			{DisplayName: "Full Database Backup Archive (*.zip)", Pattern: "*.zip"},
			{DisplayName: "SQL Script (*.sql)", Pattern: "*.sql"},
		}
	case "csv":
		filters = []runtime.FileFilter{
			{DisplayName: "CSV Spreadsheet (*.csv)", Pattern: "*.csv"},
			{DisplayName: "SQL Script (*.sql)", Pattern: "*.sql"},
		}
	case "bak":
		filters = []runtime.FileFilter{
			{DisplayName: "MS SQL Server Backup (*.bak)", Pattern: "*.bak"},
			{DisplayName: "Full Database Backup Archive (*.zip)", Pattern: "*.zip"},
			{DisplayName: "SQL Script (*.sql)", Pattern: "*.sql"},
		}
	default:
		filters = []runtime.FileFilter{
			{DisplayName: "SQL Script (*.sql)", Pattern: "*.sql"},
			{DisplayName: "Full Database Backup Archive (*.zip)", Pattern: "*.zip"},
			{DisplayName: "CSV Spreadsheet (*.csv)", Pattern: "*.csv"},
			{DisplayName: "MS SQL Server Backup (*.bak)", Pattern: "*.bak"},
		}
	}
	outPath, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           fmt.Sprintf("Export %s (%s)", dbName, engine),
		DefaultFilename: defaultName,
		Filters:         filters,
	})
	if err != nil || outPath == "" {
		return "", err
	}
	actualExt := strings.ToLower(strings.TrimPrefix(filepath.Ext(outPath), "."))
	exportFmt := ext
	if actualExt == "zip" || actualExt == "csv" || actualExt == "bak" || actualExt == "sql" {
		exportFmt = actualExt
	}
	realEng, es, _, err := a.resolveTargetStrict(engine)
	if err != nil {
		return "", err
	}
	emit := func(prog core.BackupProgress) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "backup-progress", prog)
		}
	}
	if err := core.ExportDatabaseSelectionWithProgress(a.paths, realEng, es, dbName, tables, exportFmt, includeSchema, includeData, outPath, emit); err != nil {
		return "", err
	}
	return outPath, nil
}

// SaveDiagramFileDialog prompts the user with a native Save As dialog for an ER database diagram
// (PNG, JPEG, WebP, SVG, HTML, or Mermaid) and writes the decoded payload to disk.
func (a *App) SaveDiagramFileDialog(defaultFilename, format, contentBase64 string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", errors.New("app context not ready")
	}
	ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), "."))
	filtersByExt := map[string]runtime.FileFilter{
		"png":  {DisplayName: "PNG Image (*.png)", Pattern: "*.png"},
		"jpg":  {DisplayName: "JPEG Image (*.jpg;*.jpeg)", Pattern: "*.jpg;*.jpeg"},
		"jpeg": {DisplayName: "JPEG Image (*.jpeg;*.jpg)", Pattern: "*.jpeg;*.jpg"},
		"webp": {DisplayName: "WebP Image (*.webp)", Pattern: "*.webp"},
		"svg":  {DisplayName: "SVG Vector Graphic (*.svg)", Pattern: "*.svg"},
		"html": {DisplayName: "Standalone HTML Diagram (*.html)", Pattern: "*.html"},
		"mmd":  {DisplayName: "Mermaid Diagram (*.mmd)", Pattern: "*.mmd"},
	}
	var filters []runtime.FileFilter
	if f, ok := filtersByExt[ext]; ok {
		filters = append(filters, f)
	}
	filters = append(filters, runtime.FileFilter{DisplayName: "All Files (*.*)", Pattern: "*.*"})

	outPath, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Export Database Diagram",
		DefaultFilename: defaultFilename,
		Filters:         filters,
	})
	if err != nil || outPath == "" {
		return "", err
	}

	rawB64 := strings.TrimSpace(contentBase64)
	if _, after, hasPrefix := strings.Cut(rawB64, "base64,"); hasPrefix {
		rawB64 = after
	}
	data, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		return "", fmt.Errorf("invalid diagram payload: %w", err)
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

// ---------------------------------------------------------------- Cloud Database Profiles & Sync

func (a *App) CloudProfiles() []core.CloudConnection {
	if !a.isAuthenticated() {
		return []core.CloudConnection{}
	}
	list := a.settings.Get().CloudConnections
	if list == nil {
		return []core.CloudConnection{}
	}
	return list
}

func (a *App) SaveCloudProfile(conn core.CloudConnection) ([]core.CloudConnection, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	nc := conn.Normalized()
	if nc.Host == "" {
		return nil, errors.New("host / server address is required")
	}
	err := a.settings.Update(func(s *core.Settings) {
		for i, cur := range s.CloudConnections {
			if cur.ID == nc.ID {
				if nc.LastConnected == "" {
					nc.LastConnected = cur.LastConnected
					nc.LastLatencyMs = cur.LastLatencyMs
				}
				s.CloudConnections[i] = nc
				return
			}
		}
		s.CloudConnections = append(s.CloudConnections, nc)
	})
	if err != nil {
		return nil, err
	}
	core.CloseSQLPools(nc.Engine, "")
	return a.CloudProfiles(), nil
}

func (a *App) DeleteCloudProfile(id string) ([]core.CloudConnection, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	err := a.settings.Update(func(s *core.Settings) {
		kept := make([]core.CloudConnection, 0, len(s.CloudConnections))
		for _, cur := range s.CloudConnections {
			if cur.ID != id {
				kept = append(kept, cur)
			}
		}
		s.CloudConnections = kept
	})
	if err != nil {
		return nil, err
	}
	return a.CloudProfiles(), nil
}

func (a *App) ParseCloudURI(rawURI string) (*core.CloudConnection, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return core.ParseCloudURI(rawURI)
}

func (a *App) TestCloudProfile(conn core.CloudConnection) (*core.CloudTestResult, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	res, err := core.TestCloudConnectionWithProgress(conn, func(p core.CloudSyncProgress) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "cloud-test-progress", p)
		}
	})
	if err == nil && res != nil && res.OK && conn.ID != "" {
		_ = a.settings.Update(func(s *core.Settings) {
			for i, cur := range s.CloudConnections {
				if cur.ID == conn.ID {
					s.CloudConnections[i].LastConnected = time.Now().Format("2006-01-02 15:04")
					s.CloudConnections[i].LastLatencyMs = res.LatencyMs
				}
			}
		})
	}
	return res, err
}

func (a *App) CancelCloudSync() bool {
	if !a.isAuthenticated() {
		return false
	}
	a.syncMu.Lock()
	cancel := a.syncCancel
	active := a.syncActive
	a.syncMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return active
}

func (a *App) CloudSyncDatabase(srcTarget, srcDB, dstTarget, dstDB string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	syncCtx, cancel := context.WithCancel(baseCtx)
	a.syncMu.Lock()
	if a.syncCancel != nil {
		a.syncCancel()
	}
	a.syncCancel = cancel
	a.syncActive = true
	a.syncMu.Unlock()
	defer func() {
		cancel()
		a.syncMu.Lock()
		a.syncCancel = nil
		a.syncActive = false
		a.syncMu.Unlock()
	}()

	srcEng, srcEs, _ := a.resolveTarget(srcTarget)
	dstEng, dstEs, _ := a.resolveTarget(dstTarget)
	startedAt := time.Now()
	direction := "push"
	if strings.HasPrefix(srcTarget, "cloud:") {
		direction = "pull"
	}
	srcLabel := fmt.Sprintf("%s/%s", srcTarget, srcDB)
	dstLabel := fmt.Sprintf("%s/%s", dstTarget, dstDB)
	logSyncModal := func(status, detail string, durMs int64) {
		entry := core.AppendSyncLog(a.paths, core.SyncLogEntry{
			Name:       fmt.Sprintf("%s → %s", srcDB, dstDB),
			Trigger:    "sync-modal",
			Action:     "sync",
			Direction:  direction,
			Source:     srcLabel,
			Target:     dstLabel,
			Status:     status,
			DurationMs: durMs,
			Detail:     detail,
		})
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "sync-log-updated", entry)
		}
	}
	logSyncModal("started", fmt.Sprintf("Started manual %s sync via Local ↔ Cloud Sync dialog", direction), 0)

	emit := func(prog core.CloudSyncProgress) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "cloud-sync-progress", prog)
		}
	}
	if !strings.HasPrefix(srcTarget, "cloud:") {
		emit(core.CloudSyncProgress{Percent: 3, State: "running", Stage: "Checking local service...", Detail: fmt.Sprintf("Ensuring local %s is running...", strings.ToUpper(srcEng))})
		var rErr error
		srcEng, srcEs, rErr = core.EnsureLocalEngineReady(a.paths, a.settings, a.mgr, srcEng, srcEs)
		if syncCtx.Err() != nil {
			emit(core.CloudSyncProgress{Percent: 3, State: "cancelled", Stage: "Sync Cancelled", Detail: "Database sync was cancelled by user."})
			logSyncModal("cancelled", "Database sync was cancelled by user", time.Since(startedAt).Milliseconds())
			return "", core.ErrSyncCancelled
		}
		if rErr != nil {
			logSyncModal("error", rErr.Error(), time.Since(startedAt).Milliseconds())
			return "", rErr
		}
	}
	if !strings.HasPrefix(dstTarget, "cloud:") {
		emit(core.CloudSyncProgress{Percent: 4, State: "running", Stage: "Checking local service...", Detail: fmt.Sprintf("Ensuring local %s is running...", strings.ToUpper(dstEng))})
		var rErr error
		dstEng, dstEs, rErr = core.EnsureLocalEngineReady(a.paths, a.settings, a.mgr, dstEng, dstEs)
		if syncCtx.Err() != nil {
			emit(core.CloudSyncProgress{Percent: 4, State: "cancelled", Stage: "Sync Cancelled", Detail: "Database sync was cancelled by user."})
			logSyncModal("cancelled", "Database sync was cancelled by user", time.Since(startedAt).Milliseconds())
			return "", core.ErrSyncCancelled
		}
		if rErr != nil {
			logSyncModal("error", rErr.Error(), time.Since(startedAt).Milliseconds())
			return "", rErr
		}
	}
	msg, err := core.CloudSyncDatabaseWithContext(syncCtx, a.paths, srcEng, srcEs, srcDB, dstEng, dstEs, dstDB, emit)
	durMs := time.Since(startedAt).Milliseconds()
	if err != nil {
		if errors.Is(err, core.ErrSyncCancelled) {
			logSyncModal("cancelled", "Database sync was cancelled by user", durMs)
		} else {
			logSyncModal("error", err.Error(), durMs)
		}
		return "", err
	}
	logSyncModal("ok", msg, durMs)
	return msg, nil
}

// ---------------------------------------------------------------- Daily Auto-Sync & 2:00 AM Auto-Backup (1-Week Purge)

func (a *App) Schedules() []core.BackupSyncSchedule {
	if !a.isAuthenticated() {
		return []core.BackupSyncSchedule{}
	}
	list := a.settings.Get().Schedules
	if list == nil {
		return []core.BackupSyncSchedule{}
	}
	out := make([]core.BackupSyncSchedule, len(list))
	for i, s := range list {
		out[i] = s.Normalized()
	}
	return out
}

func (a *App) SaveSchedule(sched core.BackupSyncSchedule) ([]core.BackupSyncSchedule, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	ns := sched.Normalized()
	if !ns.AutoSync && !ns.AutoBackup {
		return nil, errors.New("enable at least Auto-Sync or Auto-Backup")
	}
	if ns.AutoSync && ns.CloudID == "" {
		return nil, errors.New("select a Cloud Profile for Daily Auto-Sync")
	}
	now := time.Now()
	err := a.settings.Update(func(s *core.Settings) {
		for i, cur := range s.Schedules {
			if cur.ID == ns.ID {
				if ns.CreatedAt == "" {
					ns.CreatedAt = cur.CreatedAt
				}
				if ns.LastSyncAt == "" {
					ns.LastSyncAt = cur.LastSyncAt
					ns.LastSyncDate = cur.LastSyncDate
					ns.LastSyncStatus = cur.LastSyncStatus
				}
				if ns.LastBackupAt == "" {
					ns.LastBackupAt = cur.LastBackupAt
					ns.LastBackupDate = cur.LastBackupDate
					ns.LastBackupStatus = cur.LastBackupStatus
					ns.LastPurgedCount = cur.LastPurgedCount
				}
				// Re-arm today's schedule slot if the user changed SyncTime/BackupTime to an upcoming time today
				ns.LastSyncDate = core.ResetScheduleDateForEditedTime(now, cur.SyncTime, ns.SyncTime, ns.LastSyncDate, cur.AutoSync && cur.Enabled, ns.AutoSync && ns.Enabled)
				ns.LastBackupDate = core.ResetScheduleDateForEditedTime(now, cur.BackupTime, ns.BackupTime, ns.LastBackupDate, cur.AutoBackup && cur.Enabled, ns.AutoBackup && ns.Enabled)
				s.Schedules[i] = ns
				return
			}
		}
		s.Schedules = append(s.Schedules, ns)
	})
	if err != nil {
		return nil, err
	}
	return a.Schedules(), nil
}

func (a *App) DeleteSchedule(id string) ([]core.BackupSyncSchedule, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	err := a.settings.Update(func(s *core.Settings) {
		out := s.Schedules[:0]
		for _, cur := range s.Schedules {
			if cur.ID != id {
				out = append(out, cur)
			}
		}
		s.Schedules = out
	})
	if err != nil {
		return nil, err
	}
	return a.Schedules(), nil
}

// ClearScheduleStatus clears LastSync or LastBackup display status fields for a schedule.
func (a *App) ClearScheduleStatus(id, mode string) ([]core.BackupSyncSchedule, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("schedule id is required")
	}
	var opErr error
	found := false
	err := a.settings.Update(func(s *core.Settings) {
		for i := range s.Schedules {
			if s.Schedules[i].ID == id {
				found = true
				opErr = core.ClearScheduleStatusFields(&s.Schedules[i], mode)
				return
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("schedule %q not found", id)
	}
	if opErr != nil {
		return nil, opErr
	}
	return a.Schedules(), nil
}

func (a *App) RunScheduleNow(id, mode string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	if a.sched == nil {
		return "", errors.New("scheduler not initialized")
	}
	return a.sched.RunScheduleNow(id, mode)
}

func (a *App) CancelScheduleRun(id string) bool {
	if !a.isAuthenticated() || a.sched == nil {
		return false
	}
	return a.sched.CancelScheduleRun(id)
}

func (a *App) CancelScheduleRunMode(id, mode string) bool {
	if !a.isAuthenticated() || a.sched == nil {
		return false
	}
	return a.sched.CancelScheduleRunMode(id, mode)
}

func (a *App) ScheduleSnapshots(id string) ([]core.BackupSnapshotInfo, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	for _, s := range a.Schedules() {
		if s.ID == id {
			return core.ListSnapshots(a.paths, s, time.Now())
		}
	}
	return []core.BackupSnapshotInfo{}, nil
}

func (a *App) PurgeScheduleSnapshots(id string) (int, error) {
	if err := a.requireAuth(); err != nil {
		return 0, err
	}
	total := 0
	for _, s := range a.Schedules() {
		if id == "" || s.ID == id {
			n, _, err := core.PurgeScheduleAllDirs(a.paths, s, time.Now())
			if err != nil && id != "" {
				return total, err
			}
			total += n
		}
	}
	return total, nil
}

func (a *App) OpenScheduleFolder(id string) error {
	return a.OpenScheduleTargetFolder(id, "")
}

func (a *App) OpenScheduleTargetFolder(id, mode string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	for _, s := range a.Schedules() {
		if s.ID == id {
			dir := core.ScheduleBackupDir(a.paths, s)
			if mode == "sync" && s.SyncDirection == "pull_folder" {
				dir = core.ScheduleSyncDir(a.paths, s)
			} else if mode == "" && s.SyncDirection == "pull_folder" && (strings.TrimSpace(s.SyncFolder) != "" || !s.AutoBackup) {
				dir = core.ScheduleSyncDir(a.paths, s)
			}
			_ = os.MkdirAll(dir, 0o755)
			return core.OpenFolder(dir)
		}
	}
	_ = os.MkdirAll(a.paths.Backups, 0o755)
	return core.OpenFolder(a.paths.Backups)
}

func (a *App) BrowseFolderDialog(title, defaultDir string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", errors.New("window not ready")
	}
	if strings.TrimSpace(title) == "" {
		title = "Select Destination Folder"
	}
	opts := runtime.OpenDialogOptions{Title: title}
	if d := strings.TrimSpace(defaultDir); d != "" {
		opts.DefaultDirectory = d
	} else if a.paths != nil && a.paths.Backups != "" {
		_ = os.MkdirAll(a.paths.Backups, 0o755)
		opts.DefaultDirectory = a.paths.Backups
	}
	return runtime.OpenDirectoryDialog(a.ctx, opts)
}

func (a *App) WindowsTaskStatus() map[string]interface{} {
	if !a.isAuthenticated() {
		return map[string]interface{}{"registered": false, "detail": "locked"}
	}
	reg, detail := core.IsWindowsScheduleTaskRegistered()
	return map[string]interface{}{
		"registered": reg,
		"detail":     detail,
	}
}

func (a *App) SetWindowsTask(timeHHMM string, enable bool) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return core.RegisterWindowsScheduleTask(a.paths, timeHHMM, enable)
}

func (a *App) SyncLogs(scheduleID string, limit int) ([]core.SyncLogEntry, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return core.ReadSyncLogs(a.paths, scheduleID, limit)
}

func (a *App) ClearSyncLogs() error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return core.ClearSyncLogs(a.paths)
}

func (a *App) OpenSyncLogFile() error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	_ = os.MkdirAll(a.paths.Logs, 0o755)
	logPath := filepath.Join(a.paths.Logs, "scheduler.log")
	if _, err := os.Stat(logPath); os.IsNotExist(err) {
		_ = os.WriteFile(logPath, []byte("# Darius DB Sync & Scheduler Trace Log\r\n"), 0o644)
	}
	return core.OpenInNotepad(logPath)
}

func (a *App) CloudRedisDatabases(target string) ([]core.RedisDB, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	_, es, _ := a.resolveTarget(target)
	return core.RedisDatabases(es)
}

func (a *App) CloudRedisScan(target string, db int, pattern, cursor string) (*core.RedisScanResult, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	_, es, _ := a.resolveTarget(target)
	return core.RedisScan(es, db, pattern, cursor)
}

func (a *App) CloudRedisGet(target string, db int, key string) (*core.RedisValue, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	_, es, _ := a.resolveTarget(target)
	return core.RedisGet(es, db, key)
}

func (a *App) CloudRedisCommand(target string, db int, line string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	_, es, _ := a.resolveTarget(target)
	return core.RedisCommand(es, db, line)
}

func (a *App) CloudRedisDelete(target string, db int, key string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	_, es, _ := a.resolveTarget(target)
	return core.RedisDelete(es, db, key)
}

func (a *App) RedisDatabases() ([]core.RedisDB, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return core.RedisDatabases(a.settings.Engine("redis"))
}

func (a *App) RedisScan(db int, pattern, cursor string) (*core.RedisScanResult, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return core.RedisScan(a.settings.Engine("redis"), db, pattern, cursor)
}

func (a *App) RedisGet(db int, key string) (*core.RedisValue, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return core.RedisGet(a.settings.Engine("redis"), db, key)
}

func (a *App) RedisCommand(db int, line string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	return core.RedisCommand(a.settings.Engine("redis"), db, line)
}

func (a *App) RedisDelete(db int, key string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return core.RedisDelete(a.settings.Engine("redis"), db, key)
}

func (a *App) Repair(target string, resetConfigs bool) (*core.RepairReport, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return a.mgr.Repair(target, resetConfigs)
}

func (a *App) RepairSystem(opts core.RepairOptions) (*core.RepairReport, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return a.mgr.RepairWithOptions(opts)
}

func (a *App) DeployWebsiteDialog() (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", errors.New("window not ready")
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Website .zip Archive or index.html to Host in www/",
		Filters: []runtime.FileFilter{
			{DisplayName: "Website Package (*.zip;*.html;*.htm)", Pattern: "*.zip;*.html;*.htm"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil || path == "" {
		return "", err
	}
	siteName, _, err := core.DeployWebsitePath(a.paths.Www, path, "")
	if err != nil {
		return "", err
	}
	port := a.settings.Engine("apache").Port
	if port <= 0 {
		port = 8080
	}
	return fmt.Sprintf("http://localhost:%d/%s/", port, siteName), nil
}

// ---------------------------------------------------------------- System Version Updater

func (a *App) CheckSystemUpdate() (*core.SystemUpdateInfo, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return core.CheckSystemUpdate(AppVersion, a.settings.Get().GitHubToken)
}

func (a *App) SyncFromGitHub() (*core.SystemUpdateInfo, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return core.SyncFromGitHub(a.paths, AppVersion, a.settings.Get().GitHubToken)
}

func (a *App) SaveGitHubToken(token string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return a.settings.Update(func(s *core.Settings) {
		s.GitHubToken = strings.TrimSpace(token)
	})
}

func (a *App) HasGitHubToken() bool {
	if !a.isAuthenticated() {
		return false
	}
	return strings.TrimSpace(a.settings.Get().GitHubToken) != ""
}

func (a *App) LaunchUpdaterTool() error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return core.LaunchStandaloneUpdater(a.paths)
}

func (a *App) ApplySystemUpdateAuto(primaryURL, fallbackURL string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	_ = a.settings.Update(func(s *core.Settings) { s.AutoStartServices = false })
	_ = a.mgr.StopAll()
	msg, err := core.ApplySystemUpdateWithFallback(a.paths, primaryURL, fallbackURL, a.settings.Get().GitHubToken)
	if err != nil {
		return "", err
	}
	go func() {
		time.Sleep(250 * time.Millisecond)
		a.QuitApp()
	}()
	return msg, nil
}

func (a *App) ApplySystemUpdateFromURL(downloadURL string) (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	_ = a.settings.Update(func(s *core.Settings) { s.AutoStartServices = false })
	_ = a.mgr.StopAll()
	msg, err := core.ApplySystemUpdateFromURL(a.paths, downloadURL, a.settings.Get().GitHubToken)
	if err != nil {
		return "", err
	}
	go func() {
		time.Sleep(250 * time.Millisecond)
		a.QuitApp()
	}()
	return msg, nil
}

func (a *App) ApplySystemUpdateFromFileDialog() (string, error) {
	if err := a.requireAuth(); err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", errors.New("window not ready")
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select DariusDB-Setup-*.exe Installer or DariusDB-*-portable.zip to Update System",
		Filters: []runtime.FileFilter{
			{DisplayName: "Darius DB System Update (*.exe;*.zip)", Pattern: "*.exe;*.zip"},
		},
	})
	if err != nil || path == "" {
		return "", err
	}
	_ = a.settings.Update(func(s *core.Settings) { s.AutoStartServices = false })
	_ = a.mgr.StopAll()
	msg, err := core.ApplySystemUpdateFromFile(a.paths, path)
	if err != nil {
		return "", err
	}
	go func() {
		time.Sleep(250 * time.Millisecond)
		a.QuitApp()
	}()
	return msg, nil
}
