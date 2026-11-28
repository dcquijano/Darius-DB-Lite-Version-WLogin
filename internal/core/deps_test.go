//go:build windows

package core

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckPrerequisitesIncludesWebView2AndSpecs(t *testing.T) {
	st := CheckPrerequisites(nil, "")
	if st.WebView2URL == "" || st.VCRedistURL == "" || st.SqlLocalDBURL == "" {
		t.Fatalf("expected non-empty prerequisite URLs, got %+v", st)
	}
	for _, kind := range []string{"webview2", "vcredist", "localdb"} {
		spec, err := lookupPrereqSpec(kind)
		if err != nil {
			t.Fatalf("lookupPrereqSpec(%q) failed: %v", kind, err)
		}
		if spec.dlURL == "" || spec.fileName == "" || spec.expectedMagic == "" {
			t.Fatalf("incomplete prereqSpec for %q: %+v", kind, spec)
		}
	}
	if _, err := lookupPrereqSpec("unknown-prereq"); err == nil {
		t.Fatal("expected error for unknown prerequisite kind")
	}
}

func TestInstallSyncOfflineZip(t *testing.T) {
	root := t.TempDir()
	paths := NewPaths(root)
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(root, "mariadb-13.1.2-winx64.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("mariadb-13.1.2-winx64/bin/mariadbd.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("stub")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	var doneEngine, doneName string
	dl := NewDownloader(paths, nil, func(engine, name string) {
		doneEngine, doneName = engine, name
	})
	name, err := dl.InstallSync(context.Background(), "mariadb", "13.1.2", "", zipPath)
	if err != nil {
		t.Fatalf("InstallSync offline zip failed: %v", err)
	}
	if name != "mariadb-13.1.2" || doneEngine != "mariadb" || doneName != "mariadb-13.1.2" {
		t.Fatalf("unexpected callback/result: name=%q done=(%q,%q)", name, doneEngine, doneName)
	}
	// Original offline zip must NOT be deleted
	if !fileExists(zipPath) {
		t.Fatal("expected local offline zip to be preserved after InstallSync")
	}
	// Calling InstallSync again for the same version should be a clean no-op
	name2, err := dl.InstallSync(context.Background(), "mariadb", "13.1.2", "", zipPath)
	if err != nil || name2 != "mariadb-13.1.2" {
		t.Fatalf("idempotent InstallSync failed: name=%q err=%v", name2, err)
	}
}
