# Darius DB (Lite Version 0.1.6) — Installer & Setup Guide

Step-by-step instructions for installing, signing in, updating, repairing, uninstalling, and building **Darius DB (With Login)** from this `installer/` folder.

> **Repository:** [https://github.com/dcquijano/Darius-DB-Lite-Version-With-Login](https://github.com/dcquijano/Darius-DB-Lite-Version-With-Login) · **Releases:** [GitHub Releases](https://github.com/dcquijano/Darius-DB-Lite-Version-With-Login/releases)  
> **Back to Main Docs:** [`README.md`](../README.md) · **Full User Manual:** [`GUIDE.md`](../GUIDE.md)

---

## Option 1: Step-by-Step GUI Install (Recommended)

Use **`DariusDB-Setup-0.1.6.exe`** right inside this folder (no admin rights required):

1. **Double-click `DariusDB-Setup-0.1.6.exe`**.
   - *(If Windows SmartScreen appears on an unsigned open-source build, click **More info → Run anyway**.)*
   - *(If Darius DB is already installed, Setup offers automatic **Upgrade** or **Repair Mode** while keeping `data/`, `www/`, `backups/`, `etc/`, and `settings.json` untouched.)*
2. **Accept License & Choose Destination:** Accept the MIT License, keep the default **`C:\DariusDB`** folder (or click **Browse...** to choose another directory), and pick optional **Desktop shortcut** / **Start with Windows** checkboxes.
3. **Requirements & Database Components (Step 3 of 4):**
   - Setup automatically detects **Microsoft Edge WebView2**, **Visual C++ 2015–2022 Redistributable (x64)**, and **SQL Server 2022 Express LocalDB** upfront (showing **Installed ✓** or **Missing ⚠**).
   - Optionally check any database/web engines (**MariaDB, MySQL, PostgreSQL, MS SQL CLI, Redis, Apache, PHP, Mailpit**) and missing prerequisites to pre-install during Setup — or click **Lite Only (None)** for a fast install and download engines later in **Versions (`Alt+4`)**.
   - Checking **MySQL / Apache / PHP** automatically selects missing **VC++ x64**; checking **MS SQL CLI** automatically selects missing **SQL Server LocalDB**.
   - If an `offline-packages\` folder sits next to `DariusDB-Setup-0.1.6.exe`, Setup automatically detects it and installs selected components **100% offline**.
4. **Click Install:** Setup extracts `DariusDB.exe`, `DariusDB-Launcher.exe`, `DariusDB-Repair.exe`, `DariusDB-Updater.exe`, `DariusDB-Uninstall.exe`, `darius.exe`, docs, and folders (`www/`, `bin/`, `data/`, `etc/`, `logs/`, `tmp/`), installs any chosen runtimes/engines, creates Start Menu shortcuts, and adds `darius` & active DB tools to Windows `PATH`.
5. **Click Finish** to launch **Darius DB (Lite Version 0.1.6)** immediately.
6. **Sign In & Security (Login / Logout / Tray Restrictions):**
   - On launch, sign in on the **Login Gate** using default credentials **`dariusdb`** / **`admin`**.
   - Change them anytime in **Settings (`Alt+7`) → Login Credentials** *(stored locally as salted PBKDF2-SHA256 hashes in `settings.json`)*.
   - Click **🔒 Logout** (Dashboard header, sidebar footer, or System Tray) to lock the app. While locked, System Tray controls (**Start All / Stop All**, per-service toggles, **Built-in Terminal**, **Data Folder**, and **Quit**) and protected backend actions stay disabled until you sign in again.
7. **First-Run Inside Darius DB:**
   - Any engines you checked during Setup are already active and ready to start immediately!
   - Open **Versions** (`Alt+4`) anytime to download additional engines or import custom `.zip` archives.
   - Press **`F8`** (**Start All**) on **Dashboard** (`Alt+1`).
   - Open **Database** (`Alt+2`) to browse tables, run SQL with **`Tab`** autocomplete, pop out tabs, or **right-click any database → New Database Diagram**.

> **Silent CLI Install / Pre-Install Engines / Repair:**
> ```powershell
> # Lite install (fast, no engine downloads):
> .\DariusDB-Setup-0.1.6.exe --silent --dir="C:\DariusDB" --autostart
>
> # Silent install with chosen engines + missing prerequisites:
> .\DariusDB-Setup-0.1.6.exe --silent --dir="C:\DariusDB" --engines=mariadb,apache,php --install-prereqs
>
> # Silent offline lab install (uses sibling offline-packages\ folder):
> .\DariusDB-Setup-0.1.6.exe --silent --dir="C:\DariusDB" --engines=offline --install-prereqs
>
> # Silent repair:
> .\DariusDB-Setup-0.1.6.exe --silent --repair
> ```

---

## Option 1B: Build an All-in-One Offline Bundle (Air-Gapped PCs / Computer Labs)

For PCs with **no internet access**, use **`build-offline-bundle.ps1`** (or pass `-BuildOfflineBundle` to `build-all.ps1`) to package Darius DB together with pre-downloaded Windows runtimes (`WebView2 Standalone x64`, `vc_redist.x64.exe`, `SqlLocalDB.msi`) and database/web engine `.zip` archives:

```powershell
# Preview bundle contents & URLs without downloading:
powershell -ExecutionPolicy Bypass -File .\installer\build-offline-bundle.ps1 -Preset full -DryRun

# Build a Portable/USB Offline Bundle ZIP (dist\offline\DariusDB-0.1.6-offline-full-windows-amd64.zip):
powershell -ExecutionPolicy Bypass -File .\installer\build-offline-bundle.ps1 -Preset full

# Build a smaller Web Stack Offline Bundle (MariaDB + Apache + PHP + Mailpit + WebView2 + VC++):
powershell -ExecutionPolicy Bypass -File .\installer\build-offline-bundle.ps1 -Preset web

# Build BOTH the Offline ZIP AND a single-file Inno Setup Offline Installer (DariusDB-Offline-Setup-0.1.6.exe):
powershell -ExecutionPolicy Bypass -File .\installer\build-offline-bundle.ps1 -Preset full -BuildInnoSetup

# Or build Lite + Offline Bundle together in one command:
powershell -ExecutionPolicy Bypass -File .\installer\build-all.ps1 -BuildOfflineBundle -OfflinePreset full -BuildInnoSetup
```

Downloads are cached in `dist\offline-cache\` so subsequent rebuilds are fast. On an offline PC, extract the offline `.zip` (keeping `DariusDB-Setup-0.1.6.exe` and `offline-packages\` side by side) and double-click **`DariusDB-Setup-0.1.6.exe`**, or run **`DariusDB-Offline-Setup-0.1.6.exe`** (Inno Setup single-file package).

---

## Option 2: Install via PowerShell (`install.ps1`)

Run from the repository root or inside `installer\`:

```powershell
# Interactive install (asks install folder & Windows startup option)
powershell -ExecutionPolicy Bypass -File .\installer\install.ps1

# Silent install to C:\DariusDB with auto-start enabled
powershell -ExecutionPolicy Bypass -File .\installer\install.ps1 -InstallDir "C:\DariusDB" -Silent -AutoStart

# Force reinstall/overwrite over an existing C:\DariusDB install (keeps data/ and etc/)
powershell -ExecutionPolicy Bypass -File .\installer\install.ps1 -InstallDir "C:\DariusDB" -Force -Silent
```

*(Note: `install.ps1` copies executables from `installer\` or `..\build\bin\`; run `build-all.ps1` first if `DariusDB.exe` hasn't been built yet.)*

---

## Upgrading, Repairing & Uninstalling

### Update Existing Install (`DariusDB-Updater.exe` / `update.ps1`)
Upgrades binaries in-place while preserving `data/`, `www/`, `backups/`, `etc/`, and `settings.json`:
```powershell
# Launch native GUI Updater
.\DariusDB-Updater.exe

# Or silent CLI update using local DariusDB-Setup-*.exe or GitHub Releases
powershell -ExecutionPolicy Bypass -File .\installer\update.ps1 -Silent
```

### Repair System (`DariusDB-Repair.exe` / `repair.ps1`)
Fixes missing folders, corrupted `settings.json`, engine configs (`etc/*`), stale PID locks, blocked ports, UI/SQL caches, Windows `PATH`, and `bin\php\*\php.ini` ↔ `etc\php\php.ini` hardlinks:
```powershell
# Launch native Repair All GUI Wizard
.\DariusDB-Repair.exe

# Or run CLI repair
powershell -ExecutionPolicy Bypass -File .\installer\repair.ps1 -Silent
```

### Uninstall (`DariusDB-Uninstall.exe` / `uninstall.ps1`)
```powershell
# Launch 3-step native Uninstaller (asks whether to KEEP or remove data/, etc/, settings.json)
.\DariusDB-Uninstall.exe

# Silent uninstall keeping database files safe
powershell -ExecutionPolicy Bypass -File .\installer\uninstall.ps1 -Silent
```

---

## What Each File in `installer/` Does

| File / Folder | Purpose |
|---|---|
| `DariusDB-Setup-0.1.6.exe` | **Main all-in-one Windows Setup Wizard** (double-click to install, upgrade, or repair) |
| `DariusDB-Launcher.exe` | Verifies WebView2 runtime, sets `DARIUSDB_HOME`, supports `--minimized`, `--terminal`, `--start-all`, `--stop-all` |
| `DariusDB-Updater.exe` | Standalone GUI & CLI updater (checks GitHub `version.json` / Releases / local setup) |
| `DariusDB-Repair.exe` | Standalone full-system diagnostics & self-healing Repair All wizard |
| `DariusDB-Uninstall.exe` | Standalone 3-step Uninstall & Repair wizard |
| `install.ps1` | PowerShell script installer (uses built binaries in `installer\` or `..\build\bin\`) |
| `update.ps1` | PowerShell wrapper for in-place upgrades via `DariusDB-Updater.exe` or local/GitHub Setup |
| `repair.ps1` | PowerShell wrapper for `DariusDB-Repair.exe` / `darius.exe repair` |
| `uninstall.ps1` | PowerShell wrapper for `DariusDB-Uninstall.exe` |
| `build-all.ps1` | Runs Go tests, builds all 6 `.exe` binaries, portable `.zip` (`..\dist\`), `DariusDB-Setup-0.1.6.exe`, and optional offline bundle (`-BuildOfflineBundle`) |
| `build-offline-bundle.ps1` | Downloads & caches Windows runtimes + engine `.zip`s to build an offline USB/ZIP pack and optional single-file Inno Setup offline installer |
| `generate-version.ps1` | Auto-generates `..\version.json` changelog & build metadata from `git log` |
| `DariusDB.iss` | Inno Setup 6 script supporting both Lite builds and All-in-One Offline Bundle builds (`/DOfflineBundle`) |
| `bin/` | Pre-staged helper/resource folder used during packaging |
