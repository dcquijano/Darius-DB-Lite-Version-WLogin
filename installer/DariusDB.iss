; Inno Setup 6 Script for Darius DB
; Created by Darius Cumpio - November 19, 2026 - v0.1.6 (MIT License)
;
; Standard Lite build (~21 MB):
;   ISCC.exe installer\DariusDB.iss
;
; All-in-One Offline Bundle build (embeds prerequisites + selected engine ZIPs):
;   powershell -ExecutionPolicy Bypass -File installer\build-offline-bundle.ps1 -Preset full -BuildInnoSetup
;   (or directly: ISCC.exe /DOfflineBundle /DOfflineDir="..\dist\offline\stage\offline-packages" installer\DariusDB.iss)

#define MyAppName      "Darius DB (Lite Version 0.1.6)"
#define MyAppVersion   "0.1.6"
#define MyAppPublisher "Darius Cumpio"
#define MyAppExeName   "DariusDB.exe"
#define MyLauncherExe  "DariusDB-Launcher.exe"

#ifdef OfflineBundle
  #ifndef OfflineDir
    #define OfflineDir AddBackslash(SourcePath) + "..\dist\offline\stage\offline-packages"
  #endif
  #include AddBackslash(OfflineDir) + "inno-manifest.iss"
  #define MyOutputBase "DariusDB-Offline-Setup-" + MyAppVersion
#else
  #define MyOutputBase "DariusDB-Setup-" + MyAppVersion
#endif

[Setup]
AppId={{7D9A1B2E-4C8F-4E3A-9B61-D4A1E5DB0100}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher={#MyAppPublisher}
AppCopyright=Copyright (c) 2026 {#MyAppPublisher} (MIT License)
DefaultDirName=C:\DariusDB
DefaultGroupName={#MyAppName}
AllowNoIcons=yes
LicenseFile=..\LICENSE
#ifdef OfflineBundle
OutputDir=..\dist\offline
Compression=lzma2/fast
SolidCompression=no
#else
OutputDir=..\dist
Compression=lzma2/ultra64
SolidCompression=yes
#endif
OutputBaseFilename={#MyOutputBase}
SetupIconFile=..\build\windows\icon.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
WizardStyle=modern
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

#ifdef OfflineBundle
[Types]
Name: "full"; Description: "Full Offline Installation (All bundled engines & prerequisites)"
Name: "web"; Description: "Web Stack (Apache + PHP + MariaDB + Mailpit)"
Name: "lite"; Description: "Lite Installation (Darius DB core app only)"
Name: "custom"; Description: "Custom installation"; Flags: iscustom

[Components]
Name: "core"; Description: "Darius DB Core Application & Developer CLI"; Types: full web lite custom; Flags: fixed
Name: "prereqs"; Description: "Windows Runtime Prerequisites (skipped automatically if already installed)"; Types: full web
#ifdef HasPrereqWebView2
Name: "prereqs\webview2"; Description: "Microsoft Edge WebView2 Runtime (x64)"; Types: full web
#endif
#ifdef HasPrereqVCRedist
Name: "prereqs\vcredist"; Description: "Visual C++ 2015-2022 Redistributable (x64) — for MySQL, Apache & PHP"; Types: full web
#endif
#ifdef HasPrereqLocalDB
Name: "prereqs\localdb"; Description: "SQL Server 2022 Express LocalDB — for local MS SQL Server"; Types: full
#endif
Name: "engines"; Description: "Bundled Database & Web Engines (Offline)"; Types: full web
#ifdef EngineZip_mariadb
Name: "engines\mariadb"; Description: "MariaDB Server ({#EngineVer_mariadb})"; Types: full web
#endif
#ifdef EngineZip_mysql
Name: "engines\mysql"; Description: "MySQL Server ({#EngineVer_mysql})"; Types: full
#endif
#ifdef EngineZip_postgresql
Name: "engines\postgresql"; Description: "PostgreSQL Server ({#EngineVer_postgresql})"; Types: full
#endif
#ifdef EngineZip_mssql
Name: "engines\mssql"; Description: "MS SQL Server CLI ({#EngineVer_mssql})"; Types: full
#endif
#ifdef EngineZip_redis
Name: "engines\redis"; Description: "Redis Server ({#EngineVer_redis})"; Types: full
#endif
#ifdef EngineZip_apache
Name: "engines\apache"; Description: "Apache HTTP Server ({#EngineVer_apache})"; Types: full web
#endif
#ifdef EngineZip_php
Name: "engines\php"; Description: "PHP Runtime ({#EngineVer_php})"; Types: full web
#endif
#ifdef EngineZip_mailpit
Name: "engines\mailpit"; Description: "Mailpit SMTP Catcher ({#EngineVer_mailpit})"; Types: full web
#endif
#endif

[Tasks]
Name: "desktopicon"; Description: "Create a &Desktop shortcut"; GroupDescription: "Additional shortcuts:"
Name: "addtopath"; Description: "Add 'darius' CLI & active DB tools to Windows User PATH (Visual Studio / VS Code)"; GroupDescription: "Developer Integration:"
Name: "startup"; Description: "Start {#MyAppName} automatically on Windows sign-in (minimized to tray)"; GroupDescription: "Startup:"; Flags: unchecked

[Dirs]
Name: "{app}\www"
Name: "{app}\backups"
Name: "{app}\bin"
Name: "{app}\data"
Name: "{app}\etc"
Name: "{app}\logs"
Name: "{app}\tmp"

[Files]
Source: "..\build\bin\DariusDB.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\build\bin\DariusDB-Launcher.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\build\bin\DariusDB-Repair.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\build\bin\DariusDB-Uninstall.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\build\bin\DariusDB-Updater.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\build\bin\darius.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\GUIDE.md"; DestDir: "{app}"; Flags: ignoreversion

#ifdef OfflineBundle
#ifdef HasPrereqWebView2
Source: "{#OfflineDir}\prereqs\{#PrereqFile_webview2}"; DestDir: "{tmp}\offline-packages\prereqs"; Components: prereqs\webview2; Flags: deleteafterinstall
#endif
#ifdef HasPrereqVCRedist
Source: "{#OfflineDir}\prereqs\{#PrereqFile_vcredist}"; DestDir: "{tmp}\offline-packages\prereqs"; Components: prereqs\vcredist; Flags: deleteafterinstall
#endif
#ifdef HasPrereqLocalDB
Source: "{#OfflineDir}\prereqs\{#PrereqFile_localdb}"; DestDir: "{tmp}\offline-packages\prereqs"; Components: prereqs\localdb; Flags: deleteafterinstall
#endif
#ifdef EngineZip_mariadb
Source: "{#OfflineDir}\engines\{#EngineZip_mariadb}"; DestDir: "{tmp}\offline-packages\engines"; Components: engines\mariadb; Flags: deleteafterinstall
#endif
#ifdef EngineZip_mysql
Source: "{#OfflineDir}\engines\{#EngineZip_mysql}"; DestDir: "{tmp}\offline-packages\engines"; Components: engines\mysql; Flags: deleteafterinstall
#endif
#ifdef EngineZip_postgresql
Source: "{#OfflineDir}\engines\{#EngineZip_postgresql}"; DestDir: "{tmp}\offline-packages\engines"; Components: engines\postgresql; Flags: deleteafterinstall
#endif
#ifdef EngineZip_mssql
Source: "{#OfflineDir}\engines\{#EngineZip_mssql}"; DestDir: "{tmp}\offline-packages\engines"; Components: engines\mssql; Flags: deleteafterinstall
#endif
#ifdef EngineZip_redis
Source: "{#OfflineDir}\engines\{#EngineZip_redis}"; DestDir: "{tmp}\offline-packages\engines"; Components: engines\redis; Flags: deleteafterinstall
#endif
#ifdef EngineZip_apache
Source: "{#OfflineDir}\engines\{#EngineZip_apache}"; DestDir: "{tmp}\offline-packages\engines"; Components: engines\apache; Flags: deleteafterinstall
#endif
#ifdef EngineZip_php
Source: "{#OfflineDir}\engines\{#EngineZip_php}"; DestDir: "{tmp}\offline-packages\engines"; Components: engines\php; Flags: deleteafterinstall
#endif
#ifdef EngineZip_mailpit
Source: "{#OfflineDir}\engines\{#EngineZip_mailpit}"; DestDir: "{tmp}\offline-packages\engines"; Components: engines\mailpit; Flags: deleteafterinstall
#endif
#endif

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyLauncherExe}"; IconFilename: "{app}\{#MyAppExeName}"
Name: "{group}\{#MyAppName} Terminal"; Filename: "{app}\{#MyLauncherExe}"; Parameters: "--terminal"; IconFilename: "{app}\{#MyAppExeName}"
Name: "{group}\Update {#MyAppName}"; Filename: "{app}\DariusDB-Updater.exe"; IconFilename: "{app}\{#MyAppExeName}"
Name: "{group}\Repair All {#MyAppName}"; Filename: "{app}\DariusDB-Repair.exe"; IconFilename: "{app}\{#MyAppExeName}"
Name: "{group}\User Guide"; Filename: "{app}\GUIDE.md"
Name: "{group}\Uninstall {#MyAppName}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyLauncherExe}"; IconFilename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "DariusDB"; ValueData: """{app}\{#MyAppExeName}"" --minimized"; Tasks: startup; Flags: uninsdeletevalue

[Run]
#ifdef OfflineBundle
#ifdef HasPrereqWebView2
Filename: "{tmp}\offline-packages\prereqs\{#PrereqFile_webview2}"; Parameters: "/silent /install"; StatusMsg: "Installing Microsoft Edge WebView2 Runtime..."; Components: prereqs\webview2; Check: NeedWebView2; Flags: waituntilterminated
#endif
#ifdef HasPrereqVCRedist
Filename: "{tmp}\offline-packages\prereqs\{#PrereqFile_vcredist}"; Parameters: "/install /passive /norestart"; StatusMsg: "Installing Visual C++ 2015-2022 Redistributable (x64)..."; Components: prereqs\vcredist; Check: NeedVCRedist; Flags: waituntilterminated
#endif
#ifdef HasPrereqLocalDB
Filename: "msiexec.exe"; Parameters: "/i ""{tmp}\offline-packages\prereqs\{#PrereqFile_localdb}"" /passive IACCEPTSQLLOCALDBLICENSETERMS=YES"; StatusMsg: "Installing SQL Server 2022 Express LocalDB..."; Components: prereqs\localdb; Check: NeedSqlLocalDB; Flags: waituntilterminated
#endif
#ifdef EngineZip_mariadb
Filename: "{app}\darius.exe"; Parameters: "install mariadb {#EngineVer_mariadb} --zip=""{tmp}\offline-packages\engines\{#EngineZip_mariadb}"""; StatusMsg: "Extracting MariaDB Server ({#EngineVer_mariadb})..."; Components: engines\mariadb; Flags: runhidden waituntilterminated
#endif
#ifdef EngineZip_mysql
Filename: "{app}\darius.exe"; Parameters: "install mysql {#EngineVer_mysql} --zip=""{tmp}\offline-packages\engines\{#EngineZip_mysql}"""; StatusMsg: "Extracting MySQL Server ({#EngineVer_mysql})..."; Components: engines\mysql; Flags: runhidden waituntilterminated
#endif
#ifdef EngineZip_postgresql
Filename: "{app}\darius.exe"; Parameters: "install postgresql {#EngineVer_postgresql} --zip=""{tmp}\offline-packages\engines\{#EngineZip_postgresql}"""; StatusMsg: "Extracting PostgreSQL Server ({#EngineVer_postgresql})..."; Components: engines\postgresql; Flags: runhidden waituntilterminated
#endif
#ifdef EngineZip_mssql
Filename: "{app}\darius.exe"; Parameters: "install mssql {#EngineVer_mssql} --zip=""{tmp}\offline-packages\engines\{#EngineZip_mssql}"""; StatusMsg: "Extracting MS SQL Server CLI ({#EngineVer_mssql})..."; Components: engines\mssql; Flags: runhidden waituntilterminated
#endif
#ifdef EngineZip_redis
Filename: "{app}\darius.exe"; Parameters: "install redis {#EngineVer_redis} --zip=""{tmp}\offline-packages\engines\{#EngineZip_redis}"""; StatusMsg: "Extracting Redis Server ({#EngineVer_redis})..."; Components: engines\redis; Flags: runhidden waituntilterminated
#endif
#ifdef EngineZip_apache
Filename: "{app}\darius.exe"; Parameters: "install apache {#EngineVer_apache} --zip=""{tmp}\offline-packages\engines\{#EngineZip_apache}"""; StatusMsg: "Extracting Apache HTTP Server ({#EngineVer_apache})..."; Components: engines\apache; Flags: runhidden waituntilterminated
#endif
#ifdef EngineZip_php
Filename: "{app}\darius.exe"; Parameters: "install php {#EngineVer_php} --zip=""{tmp}\offline-packages\engines\{#EngineZip_php}"""; StatusMsg: "Extracting PHP Runtime ({#EngineVer_php})..."; Components: engines\php; Flags: runhidden waituntilterminated
#endif
#ifdef EngineZip_mailpit
Filename: "{app}\darius.exe"; Parameters: "install mailpit {#EngineVer_mailpit} --zip=""{tmp}\offline-packages\engines\{#EngineZip_mailpit}"""; StatusMsg: "Extracting Mailpit SMTP Catcher ({#EngineVer_mailpit})..."; Components: engines\mailpit; Flags: runhidden waituntilterminated
#endif
#endif
Filename: "{app}\darius.exe"; Parameters: "repair all --clean-cache"; StatusMsg: "Initializing Darius DB configs & diagnostics..."; Flags: runhidden waituntilterminated
Filename: "{app}\darius.exe"; Parameters: "path --add"; StatusMsg: "Adding 'darius' CLI & DB tools to Windows PATH..."; Tasks: addtopath; Flags: runhidden waituntilterminated
Filename: "{app}\{#MyLauncherExe}"; Description: "Launch {#MyAppName}"; Flags: nowait postinstall skipifsilent

[UninstallRun]
; Gracefully stop any running database engines before removing files
Filename: "{app}\{#MyLauncherExe}"; Parameters: "--stop-all"; RunOnceId: "StopDariusDBServices"; Flags: runhidden

[UninstallDelete]
Type: filesandordirs; Name: "{app}\bin"
Type: filesandordirs; Name: "{app}\tmp"
Type: filesandordirs; Name: "{app}\logs"

[Code]
function NeedWebView2: Boolean;
var
  PV: string;
begin
  Result := True;
  if RegQueryStringValue(HKLM, 'SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', PV) and (PV <> '') and (PV <> '0.0.0.0') then
    Result := False
  else if RegQueryStringValue(HKLM, 'SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', PV) and (PV <> '') and (PV <> '0.0.0.0') then
    Result := False
  else if RegQueryStringValue(HKCU, 'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}', 'pv', PV) and (PV <> '') and (PV <> '0.0.0.0') then
    Result := False;
end;

function NeedVCRedist: Boolean;
var
  Sys32: string;
begin
  Sys32 := ExpandConstant('{sys}');
  Result := not (FileExists(Sys32 + '\VCRUNTIME140.dll') and
                 FileExists(Sys32 + '\VCRUNTIME140_1.dll') and
                 FileExists(Sys32 + '\MSVCP140.dll') and
                 FileExists(Sys32 + '\MSVCP140_ATOMIC_WAIT.dll'));
end;

function NeedSqlLocalDB: Boolean;
var
  FindRec: TFindRec;
  BaseDir: string;
begin
  Result := True;
  BaseDir := ExpandConstant('{commonpf64}\Microsoft SQL Server');
  if FindFirst(BaseDir + '\*', FindRec) then
  begin
    try
      repeat
        if (FindRec.Attributes and FILE_ATTRIBUTE_DIRECTORY <> 0) and
           FileExists(BaseDir + '\' + FindRec.Name + '\Tools\Binn\SqlLocalDB.exe') then
        begin
          Result := False;
          Break;
        end;
      until not FindNext(FindRec);
    finally
      FindClose(FindRec);
    end;
  end;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  DataDir: string;
begin
  if CurUninstallStep = usPostUninstall then
  begin
    DataDir := ExpandConstant('{app}\data');
    if DirExists(DataDir) then
    begin
      if MsgBox('Do you also want to DELETE your database data and configs (data/, etc/, settings.json)?' + #13#10 + #13#10 +
                'Click NO to keep your databases safe (recommended).',
                mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
      begin
        DelTree(ExpandConstant('{app}\data'), True, True, True);
        DelTree(ExpandConstant('{app}\etc'), True, True, True);
        DeleteFile(ExpandConstant('{app}\settings.json'));
        RemoveDir(ExpandConstant('{app}'));
      end;
    end;
  end;
end;
