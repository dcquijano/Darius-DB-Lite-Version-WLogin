//go:build windows

package main

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"dariusdb/internal/core"
)

func writeTestZip(t *testing.T, zipPath string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverOfflineBundleAndInstallOfflineEngine(t *testing.T) {
	tmp := t.TempDir()
	bundleDir := filepath.Join(tmp, "offline-packages")
	if err := os.MkdirAll(filepath.Join(bundleDir, "prereqs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bundleDir, "engines"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Fake prereq files & valid minimal MariaDB + Redis zips
	if err := os.WriteFile(filepath.Join(bundleDir, "prereqs", "vc_redist.x64.exe"), []byte("MZstub"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "prereqs", "SqlLocalDB.msi"), []byte{0xD0, 0xCF, 0x11, 0xE0}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "prereqs", "MicrosoftEdgeWebView2RuntimeInstallerX64.exe"), []byte("MZstub"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestZip(t, filepath.Join(bundleDir, "engines", "mariadb-13.1.2-winx64.zip"), map[string]string{
		"mariadb-13.1.2-winx64/bin/mariadbd.exe": "stub",
	})
	writeTestZip(t, filepath.Join(bundleDir, "engines", "redis-8.10.3.zip"), map[string]string{
		"redis-8.10.3/redis-server.exe": "stub",
	})

	fakeExe := filepath.Join(tmp, "DariusDB-Setup-0.1.6.exe")
	b := discoverOfflineBundle("", fakeExe)
	if !b.HasAny() {
		t.Fatal("expected offline bundle to be discovered next to setup exe")
	}
	if b.Prereqs["vcredist"] == "" || b.Prereqs["localdb"] == "" || b.Prereqs["webview2"] == "" {
		t.Fatalf("expected all 3 prereqs discovered, got %+v", b.Prereqs)
	}
	if b.Engines["mariadb"].Version != "13.1.2" {
		t.Fatalf("expected mariadb 13.1.2, got %+v", b.Engines["mariadb"])
	}
	if b.Engines["redis"].Version != "8.10.3" {
		t.Fatalf("expected redis 8.10.3, got %+v", b.Engines["redis"])
	}

	// Install selected engines offline into a clean destination folder
	installDir := filepath.Join(tmp, "DariusDB")
	res := installSelectedComponents(
		context.Background(),
		installDir,
		nil,
		[]string{"mariadb", "redis"},
		b,
		func(int, string) {},
		func(int, string) {},
	)
	if len(res.Warnings) > 0 {
		t.Fatalf("unexpected warnings during offline engine install: %v", res.Warnings)
	}
	wantInstalled := []string{"mariadb-13.1.2", "redis-8.10.3"}
	if !reflect.DeepEqual(res.InstalledEngines, wantInstalled) {
		t.Fatalf("InstalledEngines = %v, want %v", res.InstalledEngines, wantInstalled)
	}
	if !fileExists(filepath.Join(installDir, "bin", "mariadb", "mariadb-13.1.2", "bin", "mariadbd.exe")) {
		t.Fatal("expected mariadbd.exe to be extracted into bin/mariadb/mariadb-13.1.2")
	}
	if !fileExists(filepath.Join(installDir, "bin", "redis", "redis-8.10.3", "redis-server.exe")) {
		t.Fatal("expected redis-server.exe to be extracted into bin/redis/redis-8.10.3")
	}
}

func TestParseArgsAndRequiredPrereqs(t *testing.T) {
	b := &offlineBundle{
		Engines: map[string]offlineEnginePkg{
			"mariadb": {Engine: "mariadb", Version: "13.1.2"},
			"redis":   {Engine: "redis", Version: "8.10.3"},
		},
	}

	if got := parseEngineListArg("maria,pg,redis", b); !reflect.DeepEqual(got, []string{"mariadb", "postgresql", "redis"}) {
		t.Fatalf("parseEngineListArg got %v", got)
	}
	if got := parseEngineListArg("web", b); !reflect.DeepEqual(got, []string{"mariadb", "apache", "php"}) {
		t.Fatalf("parseEngineListArg(web) got %v", got)
	}
	if got := parseEngineListArg("offline", b); !reflect.DeepEqual(got, []string{"mariadb", "redis"}) {
		t.Fatalf("parseEngineListArg(offline) got %v", got)
	}
	if got := parseEngineListArg("lite", b); len(got) != 0 {
		t.Fatalf("parseEngineListArg(lite) expected empty, got %v", got)
	}

	pr := core.PrereqStatus{WebView2: false, VCRedistX64: false, SqlLocalDB: false}
	if got := resolveRequiredPrereqs(pr, []string{"mariadb"}); !reflect.DeepEqual(got, []string{"webview2"}) {
		t.Fatalf("mariadb should only need webview2, got %v", got)
	}
	if got := resolveRequiredPrereqs(pr, []string{"mysql", "mssql"}); !reflect.DeepEqual(got, []string{"webview2", "vcredist", "localdb"}) {
		t.Fatalf("mysql+mssql should require all 3 missing prereqs, got %v", got)
	}
	prAllOK := core.PrereqStatus{WebView2: true, VCRedistX64: true, SqlLocalDB: true}
	if got := resolveRequiredPrereqs(prAllOK, []string{"mysql", "mssql", "php"}); len(got) != 0 {
		t.Fatalf("expected no prereqs when all already installed, got %v", got)
	}
}
