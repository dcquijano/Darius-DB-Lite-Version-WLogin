# Darius DB (Lite Version 0.1.6) — System Examples & Screenshots

Visual showcase of **Darius DB (Lite Version 0.1.6) — With Login** in action on Windows.

- **Repository:** [https://github.com/dcquijano/Darius-DB-Lite-Version-With-Login](https://github.com/dcquijano/Darius-DB-Lite-Version-With-Login)
- **Official Releases & Installer:** [https://github.com/dcquijano/Darius-DB-Lite-Version-With-Login/releases](https://github.com/dcquijano/Darius-DB-Lite-Version-With-Login/releases)

---

## 1. Login Gate, Logout & Locked System Tray Restrictions

Protect your local & cloud stack behind a native **Login Gate** (`dariusdb` / `admin` default, customizable in **Settings → Login Credentials** with salted **PBKDF2-SHA256** password hashing). Sign out anytime via the **Dashboard header (`🔒 Logout`)**, **sidebar footer**, or **System Tray** — locking all System Tray actions (**Start All / Stop All**, per-service toggles, **Built-in Terminal**, **Data Folder**, and **Quit**) and rejecting unauthenticated backend actions until signed in again.

### Login Credential Gate (`dariusdb` / `admin`)
![Darius DB Login Credential Gate](login-gate.jpg)

### Locked System Tray Menu (All Controls Disabled Until Sign-In)
![Locked System Tray Menu](tray-locked.png)

---

## 2. Unified Services Dashboard & PHP / Apache / DB Stack

Manage **Apache 2.4 (`2.4.71`)**, **PHP (`8.1` – `8.6`)**, **MariaDB (`13.1.2` / `12.3.4` / `11.8.10` / `11.4.14`)**, **MySQL (`26.10.0` / `9.7.4` / `8.4.13` / `8.0.46`)**, **PostgreSQL (`19.0` – `14.25`)**, **MS SQL Server 2025**, **Redis (`8.10.3`)**, and **Mailpit (`1.34.0`)** with one-click toggle switches, **Logout** lock buttons, Auto-Run service presets, quick config/log/data shortcuts, live GitHub update announcements, and the **Unified Full-Stack Diagram**.

![Darius DB Services Dashboard](dashboard-overview.jpg)

### Auto-Run Toggle Bar & Per-Service Auto Selection
![Auto-Run Service Toggle Bar](dashboard-auto-run.png)

### Self-Healing Repair & Diagnostics
![Repair Darius DB Modal](repair-diagnostics.jpg)

---

## 3. Database Manager & Fast SQL Browser

Browse databases and tables across **MariaDB**, **MySQL**, **PostgreSQL**, **MS SQL Server** (local & Cloud), and **Redis** with live database/table counts, resizable & collapsible split panes, stretchable result columns, fast non-blocking loading, inline filtering, and full table/row actions.

![Darius DB Database Manager and SQL Browser](database-manager.jpg)

### SSMS-Style Right-Click Menu (`New Database Diagram`, `New Query`, `Create Table`, `Refresh`)
![Right-Click Database Context Menu](database-context-menu.jpg)

### Interactive ER Database Diagram & Export Dropdown (`.png`, `.jpg`, `.webp`, `.svg`, `.html`, `.mmd`)
![Interactive ER Database Diagram and Export Dropdown](database-diagram-export.jpg)

### Chrome-Style Tear-Off Floating Query Windows (`↗` / `↩ Put Back` / `✕ Close All`)
![Tear-Off Floating Query Windows](database-floating-tabs.jpg)

### SQL Editor Tab Autocomplete & Smart Suggestions
![SQL Editor Tab Autocomplete](database-sql-autocomplete.jpg)

---

## 4. Row CRUD (Show, Edit & Create)

### Show Row Details (with Field Copy & Copy JSON)
![Show Row Details](database-show-row.png)

### Edit Row
![Edit Row](database-edit-row.png)

### Create New Row
![Create New Row](database-create-row.png)

---

## 5. Database Export, Full `.zip` Backup & Import / Restore

### Export (Entire Database, Single Table, or Selected Tables as `.sql`, `.zip`, or `.csv`)
![Database Export Modal](database-export.png)

### Full Database `.zip` Backup (SQL Dump + Table CSVs + `manifest.json`)
![Full Database ZIP Backup](database-backup-zip.jpg)

### Import (`.sql`, `.csv`, `.bak`, `.backup`)
![Database Import Modal](database-import.jpg)

### Restore `.bak` Backup or Import `.sql` / `.csv` (MS SQL Server)
![Restore MS SQL .bak Backup Modal](database-restore-bak.jpg)

---

## 6. Cloud Databases, Provider Presets & 2:00 AM Auto-Sync / Backup

Connect and manage **cPanel / Plesk / Hostinger (MySQL)**, **MonsterASP.NET / SmarterASP (MS SQL)**, **Supabase / Neon (PostgreSQL)**, **Aiven / TiDB / PlanetScale**, **AWS RDS / Azure SQL**, and **Redis Cloud**, complete with URI/ADO.NET quick-parse, live Local ↔ Cloud sync, and daily **2:00 AM Auto-Sync & `.zip` Auto-Backup** with 7-day retention purge.

### Cloud Databases & Auto-Sync Scheduler
![Cloud Databases and Scheduler](cloud-databases.jpg)

### Add Cloud Database (Quick URI / ADO.NET Auto-Fill)
![Add Cloud Database Modal](cloud-add-database.jpg)

### New Daily Auto-Sync Schedule
![New Daily Auto-Sync Schedule](cloud-auto-sync-schedule.png)

### New Daily Auto-Backup & Purge Schedule (with Purge Date Guide)
![New Daily Auto-Backup and Purge Schedule Modal](cloud-daily-auto-backup.jpg)

### Sync & Auto-Schedule Trace Logs (`scheduler.log`)
![Sync and Auto-Schedule Trace Logs](cloud-sync-trace-logs.jpg)

### Windows Task Scheduler (2:00 AM Auto-Wake)
![Registered Daily 2:00 AM Windows Task Scheduler Job](cloud-win-2am-task.png)

### Snapshot Purge (`> 7 Days`) & `backups/` Snapshot Folder
![Purge Snapshots Notification](cloud-purge-snapshots.png)

![Backups Snapshot Folder](cloud-backups-folder.png)

---

## 7. Portable Engine Versions, Config & Logs, and Built-in Terminal

### Portable Versions Manager (Apache, PHP, MariaDB, MySQL, PostgreSQL, MS SQL, Redis, Mailpit)
![Portable Engine Versions Manager](versions-manager.png)

### Config & Service Log Editor
![Config and Logs Editor](config-logs.png)

### Built-in Multi-Mode Terminal (Shell, MariaDB, MySQL, PostgreSQL, MS SQL, Redis CLI)
![Built-in Multi-Mode Terminal](terminal.png)

---

## 8. Settings (Ports, Login Credentials, Theme, Density & Windows Integration)

Configure ports, database credentials, **Login Credentials** (username & salted PBKDF2-SHA256 password), Dark/Light theme, Comfortable/Compact density, Start All selection, close-to-tray behavior, and auto-start options saved cleanly to `settings.json`.

![Darius DB Settings](settings.jpg)

---

## 9. Live GitHub System Version Updater

Check online against `dcquijano/Darius-DB-Lite-Version-With-Login` for new versions/builds, sync release announcements and commit history directly from GitHub, and perform 1-click in-place upgrades with automatic restart (`data/`, `www/`, and `settings.json` preserved).

![Darius DB System Version Updater](system-updater.png)

---

## 10. Built-in Visual Guide, Keyboard Shortcuts (`F1`) & CLI / Ports Reference

Explore the interactive quick-start checklist, collapsible visual step-by-step guides (`Alt+8`), searchable keyboard shortcuts popup (`F1` / `Ctrl+/` / `?`), full shortcuts matrix, default engine ports (including Mailpit `:8025/:1025`), and one-click copy `darius` CLI commands.

### Interactive Quick-Start Checklist & Step-by-Step Visual Guide (`Alt+8`)
![Step-by-Step Guide and Checklist](guide-step-by-step.jpg)

### Quick Searchable Keyboard Shortcuts Modal (`F1` / `Ctrl+/` / `?`)
![Keyboard Shortcuts Popup Modal](shortcuts-modal.jpg)

### Full Keyboard Shortcuts Reference
![Full Keyboard Shortcuts Reference](guide-keyboard-shortcuts.jpg)

### CLI (`darius`), Default Ports & Credentials Reference
![CLI Commands and Default Ports Reference](guide-cli-ports.jpg)
