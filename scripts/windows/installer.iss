; The installer for Windows. Build it with Inno Setup 6.6 or newer:
;   ISCC /DVersion=0.12.1 /DNumericVersion=0.12.1.0 /DSource=<folder with the programs> /O<output folder> installer.iss
; It installs for one user and needs no administrator, so that Conduit can update itself later.

#define Repository "https://github.com/MartinAndreev/conduit"

[Setup]
; Never change AppId: Windows and internal/updatesinfra know the installation by it.
AppId={{6C1B7B0E-6E0C-4D53-9C53-3B5F0B0D7A41}
AppName=Conduit
AppVersion={#Version}
AppVerName=Conduit {#Version}
AppPublisher=Martin Andreev
AppPublisherURL={#Repository}
AppSupportURL={#Repository}/issues
AppUpdatesURL={#Repository}/releases
VersionInfoVersion={#NumericVersion}
VersionInfoProductTextVersion={#Version}
UninstallDisplayName=Conduit
UninstallDisplayIcon={app}\conduit-gui.exe
DefaultDirName={autopf}\Conduit
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
MinVersion=10.0
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
; Held by the window and by the daemon, see internal/updatesinfra/installed_windows.go.
AppMutex=ConduitIsRunning
CloseApplications=no
SetupIconFile=conduit.ico
WizardStyle=modern dynamic
Compression=lzma2/max
SolidCompression=yes
OutputBaseFilename=Conduit-{#Version}-windows-amd64-setup

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"
Name: "bg"; MessagesFile: "compiler:Languages\Bulgarian.isl"

[Messages]
en.SetupAppRunningError=Conduit is running.%n%nOpen it, click its icon beside the clock with the right button and choose Quit Completely. Then click OK to go on, or Cancel to exit.
en.UninstallAppRunningError=Conduit is running.%n%nOpen it, click its icon beside the clock with the right button and choose Quit Completely. Then click OK to go on, or Cancel to exit.
bg.SetupAppRunningError=Conduit работи.%n%nОтворете го, натиснете иконата му до часовника с десния бутон и изберете пълното спиране. После натиснете OK, за да продължите, или Отказ за изход.
bg.UninstallAppRunningError=Conduit работи.%n%nОтворете го, натиснете иконата му до часовника с десния бутон и изберете пълното спиране. После натиснете OK, за да продължите, или Отказ за изход.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
; Newer programs, from an update inside Conduit, stay.
Source: "{#Source}\*"; DestDir: "{app}"; Flags: replacesameversion

[Icons]
Name: "{autoprograms}\Conduit"; Filename: "{app}\conduit-gui.exe"
Name: "{autodesktop}\Conduit"; Filename: "{app}\conduit-gui.exe"; Tasks: desktopicon

; The window makes both for its notifications, see cmd/conduit-gui/notify_windows.go.
[Registry]
Root: HKCU; Subkey: "Software\Classes\AppUserModelId\Conduit"; ValueType: none; Flags: dontcreatekey uninsdeletekey

[UninstallDelete]
Type: files; Name: "{localappdata}\Conduit\notification.png"
Type: dirifempty; Name: "{localappdata}\Conduit"

[Run]
Filename: "{app}\conduit-gui.exe"; Description: "{cm:LaunchProgram,Conduit}"; Flags: nowait postinstall skipifsilent
