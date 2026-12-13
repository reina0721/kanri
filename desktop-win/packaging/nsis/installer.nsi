; Kanri Desktop Windows Installer (NSIS 3.x)
; Supports interactive wizard and enterprise silent deployment: KanriDesktop-Setup.exe /S

Unicode True
!include "MUI2.nsh"
!include "x64.nsh"

!ifndef PRODUCT_VERSION
  !define PRODUCT_VERSION "0.1.0"
!endif
!ifndef DIST_DIR
  !define DIST_DIR "..\..\dist"
!endif

Name "Kanri Desktop ${PRODUCT_VERSION}"
OutFile "${DIST_DIR}\KanriDesktop-Setup-${PRODUCT_VERSION}.exe"
InstallDir "$LOCALAPPDATA\Programs\KanriDesktop"
InstallDirRegKey HKCU "Software\KanriDesktop" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma

!define MUI_ABORTWARNING
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\kanri-desktop.exe"
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "TradChinese"
!insertmacro MUI_LANGUAGE "Japanese"
!insertmacro MUI_LANGUAGE "Korean"

Section "Kanri Desktop Core" SecCore
  SectionIn RO
  SetOutPath "$INSTDIR"

  ; Gracefully stop any running tray instance before replacing binaries
  nsExec::ExecToLog 'taskkill /F /IM kanri-desktop.exe'

  File "${DIST_DIR}\kanri-desktop.exe"
  File "${DIST_DIR}\kanri-syncd.exe"

  ; Start Menu & Desktop Shortcuts
  CreateDirectory "$SMPROGRAMS\Kanri Desktop"
  CreateShortcut "$SMPROGRAMS\Kanri Desktop\Kanri Desktop.lnk" "$INSTDIR\kanri-desktop.exe"
  CreateShortcut "$SMPROGRAMS\Kanri Desktop\Uninstall Kanri Desktop.lnk" "$INSTDIR\Uninstall.exe"

  ; Uninstall registry metadata (Add/Remove Programs)
  WriteRegStr HKCU "Software\KanriDesktop" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "Software\KanriDesktop" "Version" "${PRODUCT_VERSION}"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\KanriDesktop" "DisplayName" "Kanri Desktop"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\KanriDesktop" "DisplayVersion" "${PRODUCT_VERSION}"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\KanriDesktop" "Publisher" "Kanri"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\KanriDesktop" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\KanriDesktop" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\KanriDesktop" "NoModify" 1
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\KanriDesktop" "NoRepair" 1

  WriteUninstaller "$INSTDIR\Uninstall.exe"
SectionEnd

Section "Uninstall"
  nsExec::ExecToLog 'taskkill /F /IM kanri-desktop.exe'

  ; Clean autostart & Explorer context menu entries
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "KanriDesktop"
  DeleteRegKey HKCU "Software\Classes\*\shell\Kanri"
  DeleteRegKey HKCU "Software\Classes\Directory\shell\Kanri"
  DeleteRegKey HKCU "Software\Classes\Directory\Background\shell\Kanri"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\KanriDesktop"
  DeleteRegKey HKCU "Software\KanriDesktop"

  Delete "$SMPROGRAMS\Kanri Desktop\Kanri Desktop.lnk"
  Delete "$SMPROGRAMS\Kanri Desktop\Uninstall Kanri Desktop.lnk"
  RMDir "$SMPROGRAMS\Kanri Desktop"

  Delete "$INSTDIR\kanri-desktop.exe"
  Delete "$INSTDIR\kanri-syncd.exe"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
