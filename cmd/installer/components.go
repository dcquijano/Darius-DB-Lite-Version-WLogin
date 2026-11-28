//go:build windows

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dariusdb/internal/core"
)

type engineOption struct {
	ID             string
	DisplayName    string
	DefaultSizeMB  int
	NeedsVCRedist  bool
	NeedsLocalDB   bool
	CatalogVersion string
	CatalogURL     string
	OfflinePath    string
	OfflineVersion string
	OfflineSizeMB  int
}

type offlineManifest struct {
	Version string `json:"version"`
	Created string `json:"created"`
	Prereqs map[string]struct {
		File string `json:"file"`
	} `json:"prereqs"`
	Engines map[string]struct {
		Version string `json:"version"`
		File    string `json:"file"`
	} `json:"engines"`
}

type offlineEnginePkg struct {
	Engine  string
	Version string
	ZipPath string
	SizeMB  int
}

type offlineBundle struct {
	Dir     string
	Prereqs map[string]string
	Engines map[string]offlineEnginePkg
}

func (b *offlineBundle) HasAny() bool {
	return b != nil && (len(b.Prereqs) > 0 || len(b.Engines) > 0)
}

var baseEngineSpecs = []engineOption{
	{ID: "mariadb", DisplayName: "MariaDB", DefaultSizeMB: 75},
	{ID: "mysql", DisplayName: "MySQL", DefaultSizeMB: 250, NeedsVCRedist: true},
	{ID: "postgresql", DisplayName: "PostgreSQL", DefaultSizeMB: 230},
	{ID: "mssql", DisplayName: "MS SQL CLI", DefaultSizeMB: 15, NeedsLocalDB: true},
	{ID: "redis", DisplayName: "Redis", DefaultSizeMB: 12},
	{ID: "apache", DisplayName: "Apache Web", DefaultSizeMB: 12, NeedsVCRedist: true},
	{ID: "php", DisplayName: "PHP", DefaultSizeMB: 32, NeedsVCRedist: true},
	{ID: "mailpit", DisplayName: "Mailpit", DefaultSizeMB: 10},
}

// discoverOfflineBundle searches explicitDir (if set) and sibling offline-packages/
// or packages/ directories next to the installer executable for offline prerequisites
// and engine archives.
func discoverOfflineBundle(explicitDir, exePath string) *offlineBundle {
	var candidates []string
	if clean := strings.TrimSpace(explicitDir); clean != "" {
		candidates = append(candidates, clean)
	}
	if exePath != "" {
		exeDir := filepath.Dir(exePath)
		parentDir := filepath.Dir(exeDir)
		candidates = append(candidates,
			filepath.Join(exeDir, "offline-packages"),
			filepath.Join(exeDir, "packages"),
			filepath.Join(parentDir, "dist", "offline-stage", "offline-packages"),
		)
	}

	for _, dir := range candidates {
		if b := scanOfflineBundleDir(dir); b.HasAny() {
			return b
		}
	}
	return &offlineBundle{
		Prereqs: map[string]string{},
		Engines: map[string]offlineEnginePkg{},
	}
}

func scanOfflineBundleDir(dir string) *offlineBundle {
	b := &offlineBundle{
		Dir:     dir,
		Prereqs: map[string]string{},
		Engines: map[string]offlineEnginePkg{},
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return b
	}

	// 1. Optional manifest.json mapping exact versions & file paths.
	if raw, err := os.ReadFile(filepath.Join(dir, "manifest.json")); err == nil {
		var mf offlineManifest
		if json.Unmarshal(raw, &mf) == nil {
			for k, p := range mf.Prereqs {
				if p.File == "" {
					continue
				}
				full := resolveBundlePath(dir, "prereqs", p.File)
				if fileExists(full) {
					b.Prereqs[normalizePrereqID(k)] = full
				}
			}
			for eng, e := range mf.Engines {
				if e.File == "" {
					continue
				}
				full := resolveBundlePath(dir, "engines", e.File)
				if fileExists(full) {
					id := strings.ToLower(strings.TrimSpace(eng))
					b.Engines[id] = offlineEnginePkg{
						Engine:  id,
						Version: strings.TrimSpace(e.Version),
						ZipPath: full,
						SizeMB:  fileSizeMB(full),
					}
				}
			}
		}
	}

	// 2. Fallback directory scan for prereqs/ and engines/ (works even without manifest.json).
	prereqDirs := []string{filepath.Join(dir, "prereqs"), dir}
	for _, pd := range prereqDirs {
		entries, err := os.ReadDir(pd)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			full := filepath.Join(pd, e.Name())
			switch {
			case strings.Contains(low, "webview2") && strings.HasSuffix(low, ".exe"):
				if b.Prereqs["webview2"] == "" {
					b.Prereqs["webview2"] = full
				}
			case (strings.Contains(low, "vc_redist") || strings.Contains(low, "vcredist")) && strings.HasSuffix(low, ".exe"):
				if b.Prereqs["vcredist"] == "" {
					b.Prereqs["vcredist"] = full
				}
			case strings.Contains(low, "localdb") && strings.HasSuffix(low, ".msi"):
				if b.Prereqs["localdb"] == "" {
					b.Prereqs["localdb"] = full
				}
			}
		}
	}

	engineDirs := []string{filepath.Join(dir, "engines"), dir}
	for _, ed := range engineDirs {
		entries, err := os.ReadDir(ed)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
				continue
			}
			low := strings.ToLower(e.Name())
			full := filepath.Join(ed, e.Name())
			for _, spec := range baseEngineSpecs {
				if _, already := b.Engines[spec.ID]; already {
					continue
				}
				if matchesEngineArchiveName(spec.ID, low) {
					b.Engines[spec.ID] = offlineEnginePkg{
						Engine:  spec.ID,
						Version: extractVersionFromZipName(spec.ID, e.Name()),
						ZipPath: full,
						SizeMB:  fileSizeMB(full),
					}
					break
				}
			}
		}
	}

	return b
}

func resolveBundlePath(bundleDir, subDir, rel string) string {
	clean := filepath.FromSlash(strings.TrimSpace(rel))
	if filepath.IsAbs(clean) {
		return clean
	}
	cand := filepath.Join(bundleDir, clean)
	if fileExists(cand) {
		return cand
	}
	return filepath.Join(bundleDir, subDir, filepath.Base(clean))
}

func matchesEngineArchiveName(engineID, lowerFileName string) bool {
	if strings.HasPrefix(lowerFileName, engineID+"-") || strings.HasPrefix(lowerFileName, engineID+"_") {
		return true
	}
	switch engineID {
	case "apache":
		return strings.HasPrefix(lowerFileName, "httpd-")
	case "mssql":
		return strings.HasPrefix(lowerFileName, "sqlcmd-")
	}
	return false
}

func extractVersionFromZipName(engineID, fileName string) string {
	base := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	low := strings.ToLower(base)
	for _, prefix := range []string{engineID + "-", engineID + "_", "httpd-", "sqlcmd-"} {
		if strings.HasPrefix(low, prefix) {
			rest := base[len(prefix):]
			// Trim common trailing suffixes like -winx64, -1-windows-x64-binaries, -Win32-vs18-x64
			for _, part := range strings.Split(rest, "-") {
				if len(part) > 0 && part[0] >= '0' && part[0] <= '9' && strings.Contains(part, ".") {
					return part
				}
			}
		}
	}
	return ""
}

func fileSizeMB(path string) int {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	mb := int((st.Size() + (1<<20 - 1)) / (1 << 20))
	if mb < 1 {
		return 1
	}
	return mb
}

func buildEngineOptions(bundle *offlineBundle) []engineOption {
	cat := core.LoadCatalog(nil)
	out := make([]engineOption, 0, len(baseEngineSpecs))
	for _, spec := range baseEngineSpecs {
		opt := spec
		if entries := cat[opt.ID]; len(entries) > 0 {
			opt.CatalogVersion = entries[0].Version
			opt.CatalogURL = entries[0].URL
		}
		if bundle != nil {
			if pkg, ok := bundle.Engines[opt.ID]; ok {
				opt.OfflinePath = pkg.ZipPath
				opt.OfflineVersion = pkg.Version
				if opt.OfflineVersion == "" {
					opt.OfflineVersion = opt.CatalogVersion
				}
				opt.OfflineSizeMB = pkg.SizeMB
			}
		}
		out = append(out, opt)
	}
	return out
}

func normalizePrereqID(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "webview2", "webview", "edge-webview2":
		return "webview2"
	case "vcredist", "vc++", "vc", "vcredist-x64":
		return "vcredist"
	case "localdb", "sqllocaldb", "mssql-localdb":
		return "localdb"
	default:
		return strings.ToLower(strings.TrimSpace(s))
	}
}

func normalizeEngineSelectionID(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "maria":
		return "mariadb"
	case "postgres", "pg":
		return "postgresql"
	case "sqlserver", "sqlcmd":
		return "mssql"
	case "httpd", "web":
		return "apache"
	case "mail", "smtp":
		return "mailpit"
	default:
		return strings.ToLower(strings.TrimSpace(s))
	}
}

func parseEngineListArg(raw string, bundle *offlineBundle) []string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" || raw == "none" || raw == "lite" {
		return nil
	}
	if raw == "all" {
		out := make([]string, 0, len(baseEngineSpecs))
		for _, s := range baseEngineSpecs {
			out = append(out, s.ID)
		}
		return out
	}
	if raw == "web" {
		return []string{"mariadb", "apache", "php"}
	}
	if raw == "offline" && bundle != nil {
		out := make([]string, 0, len(bundle.Engines))
		for _, s := range baseEngineSpecs {
			if _, ok := bundle.Engines[s.ID]; ok {
				out = append(out, s.ID)
			}
		}
		return out
	}
	seen := map[string]bool{}
	var out []string
	for _, tok := range strings.Split(raw, ",") {
		id := normalizeEngineSelectionID(tok)
		if id == "" || seen[id] {
			continue
		}
		for _, s := range baseEngineSpecs {
			if s.ID == id {
				seen[id] = true
				out = append(out, id)
				break
			}
		}
	}
	return out
}

func parsePrereqListArg(raw string) []string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" || raw == "none" {
		return nil
	}
	if raw == "all" {
		return []string{"webview2", "vcredist", "localdb"}
	}
	seen := map[string]bool{}
	var out []string
	for _, tok := range strings.Split(raw, ",") {
		id := normalizePrereqID(tok)
		if (id == "webview2" || id == "vcredist" || id == "localdb") && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// resolveRequiredPrereqs returns missing prerequisites needed for the chosen engines
// (plus WebView2 for the desktop GUI).
func resolveRequiredPrereqs(status core.PrereqStatus, selectedEngines []string) []string {
	need := map[string]bool{}
	if !status.WebView2 {
		need["webview2"] = true
	}
	engineSet := map[string]bool{}
	for _, id := range selectedEngines {
		engineSet[id] = true
	}
	for _, spec := range baseEngineSpecs {
		if !engineSet[spec.ID] {
			continue
		}
		if spec.NeedsVCRedist && !status.VCRedistX64 {
			need["vcredist"] = true
		}
		if spec.NeedsLocalDB && !status.SqlLocalDB {
			need["localdb"] = true
		}
	}
	var out []string
	for _, id := range []string{"webview2", "vcredist", "localdb"} {
		if need[id] {
			out = append(out, id)
		}
	}
	return out
}

type componentInstallResult struct {
	InstalledPrereqs []string
	InstalledEngines []string
	Warnings         []string
}

func installSelectedComponents(
	ctx context.Context,
	installDir string,
	selectedPrereqs []string,
	selectedEngines []string,
	bundle *offlineBundle,
	logStep func(pct int, msg string),
	tickProgress func(pct int, msg string),
) componentInstallResult {
	res := componentInstallResult{}
	totalTasks := len(selectedPrereqs) + len(selectedEngines)
	if totalTasks == 0 {
		return res
	}
	if ctx == nil {
		ctx = context.Background()
	}

	paths := core.NewPaths(installDir)
	_ = paths.Ensure()
	st := core.LoadSettings(installDir)
	mgr := core.NewManager(paths, st, nil)
	opts := buildEngineOptions(bundle)
	optByID := map[string]engineOption{}
	for _, o := range opts {
		optByID[o.ID] = o
	}

	const startPct = 46
	const spanPct = 44 // 46%..90%
	completed := 0
	pctFor := func(taskIdx int, frac float64) int {
		if frac < 0 {
			frac = 0
		}
		if frac > 1 {
			frac = 1
		}
		v := startPct + int((float64(taskIdx)+frac)/float64(totalTasks)*spanPct)
		if v > startPct+spanPct {
			v = startPct + spanPct
		}
		return v
	}

	// 1. Install selected missing prerequisites first (so MySQL/PHP/LocalDB work immediately).
	prereqLabels := map[string]string{
		"webview2": "Microsoft Edge WebView2 Runtime",
		"vcredist": "Visual C++ 2015–2022 Redistributable (x64)",
		"localdb":  "SQL Server 2022 Express LocalDB",
	}
	for _, kind := range selectedPrereqs {
		label := prereqLabels[kind]
		if label == "" {
			label = kind
		}
		localPath := ""
		if bundle != nil {
			localPath = bundle.Prereqs[kind]
		}
		srcNote := "downloading from Microsoft"
		if localPath != "" && fileExists(localPath) {
			srcNote = "offline package " + filepath.Base(localPath)
		}
		logStep(pctFor(completed, 0.05), fmt.Sprintf("Installing %s (%s)...", label, srcNote))

		taskIdx := completed
		err := core.InstallPrerequisiteSync(ctx, paths, kind, localPath, func(p core.Progress) {
			switch p.Phase {
			case "downloading":
				if p.Total > 0 {
					frac := float64(p.Received) / float64(p.Total)
					tickProgress(pctFor(taskIdx, frac*0.7), fmt.Sprintf("Downloading %s: %d%% (%d/%d MB)",
						label, int(frac*100), p.Received/(1024*1024), p.Total/(1024*1024)))
				}
			case "installing":
				tickProgress(pctFor(taskIdx, 0.8), "Running "+label+" installer...")
			}
		})
		if err != nil {
			warn := fmt.Sprintf("%s skipped (%v)", label, err)
			res.Warnings = append(res.Warnings, warn)
			logStep(pctFor(completed, 1.0), "Warning: "+warn)
		} else {
			res.InstalledPrereqs = append(res.InstalledPrereqs, label)
			mgr.OnInstalled(kind, label)
			logStep(pctFor(completed, 1.0), "Installed prerequisite: "+label)
		}
		completed++
	}

	// 2. Install selected database & web engines (offline zip if bundled, otherwise online download).
	for _, id := range selectedEngines {
		opt, ok := optByID[id]
		if !ok {
			completed++
			continue
		}
		ver := opt.CatalogVersion
		localZip := opt.OfflinePath
		if localZip != "" && fileExists(localZip) && opt.OfflineVersion != "" {
			ver = opt.OfflineVersion
		}
		srcNote := "downloading"
		if localZip != "" && fileExists(localZip) {
			srcNote = "offline " + filepath.Base(localZip)
		}
		logStep(pctFor(completed, 0.05), fmt.Sprintf("Installing %s %s (%s)...", opt.DisplayName, ver, srcNote))

		taskIdx := completed
		dl := core.NewDownloader(paths, func(p core.Progress) {
			switch p.Phase {
			case "downloading":
				if p.Total > 0 {
					frac := float64(p.Received) / float64(p.Total)
					tickProgress(pctFor(taskIdx, frac*0.65), fmt.Sprintf("Downloading %s %s: %d%% (%d/%d MB)",
						opt.DisplayName, ver, int(frac*100), p.Received/(1024*1024), p.Total/(1024*1024)))
				}
			case "extracting":
				if p.Total > 0 {
					frac := float64(p.Received) / float64(p.Total)
					base := 0.65
					if localZip != "" && fileExists(localZip) {
						base = 0.05
					}
					tickProgress(pctFor(taskIdx, base+frac*(0.95-base)), fmt.Sprintf("Extracting %s %s: %d%%",
						opt.DisplayName, ver, int(frac*100)))
				}
			}
		}, func(engine, name string) {
			mgr.OnInstalled(engine, name)
		})

		installedName, err := dl.InstallSync(ctx, opt.ID, ver, opt.CatalogURL, localZip)
		if err != nil {
			warn := fmt.Sprintf("%s %s skipped (%v)", opt.DisplayName, ver, err)
			res.Warnings = append(res.Warnings, warn)
			logStep(pctFor(completed, 1.0), "Warning: "+warn)
		} else {
			res.InstalledEngines = append(res.InstalledEngines, installedName)
			logStep(pctFor(completed, 1.0), "Installed engine: "+installedName)
		}
		completed++
	}

	return res
}
