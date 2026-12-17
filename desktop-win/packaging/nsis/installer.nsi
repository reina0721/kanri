; Kanri Desktop Modern Windows Installer (NSIS 3.x)
; Zero-UAC per-user default (%LOCALAPPDATA%\Programs\Kanri Desktop) with customizable directory,
; full Windows registry & Explorer bindings via kanri-desktop.exe --post-install / --pre-uninstall,
; WebView2 runtime verification, and enterprise silent deployment flags:
;   KanriDesktop-Setup.exe /S [/D=<dir>] [/SERVER=<url>] [/NOAUTOSTART] [/NOEXPLORER] [/NONAVPANE] [/NODESKTOP] [/AUTORESTART]

Unicode True
!include "MUI2.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"
!include "Sections.nsh"

!ifndef PRODUCT_VERSION
  !define PRODUCT_VERSION "0.1.0-rc.19"
!endif
!ifndef PRODUCT_ARCH
  !define PRODUCT_ARCH "amd64"
!endif
!ifndef DIST_DIR
  !define DIST_DIR "..\..\dist"
!endif
!ifndef OUT_FILE
  !define OUT_FILE "${DIST_DIR}\KanriDesktop-Setup-${PRODUCT_VERSION}-${PRODUCT_ARCH}.exe"
!endif

Name "Kanri Desktop ${PRODUCT_VERSION}"
OutFile "${OUT_FILE}"
InstallDir "$LOCALAPPDATA\Programs\Kanri Desktop"
InstallDirRegKey HKCU "Software\KanriDesktop" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma
ManifestDPIAware true

!define MUI_ICON "${DIST_DIR}\kanri.ico"
!define MUI_UNICON "${DIST_DIR}\kanri.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\kanri-desktop.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Launch Kanri Desktop"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "TradChinese"
!insertmacro MUI_LANGUAGE "Japanese"
!insertmacro MUI_LANGUAGE "Korean"

Var ServerUrlArg
Var AutoRestartFlag
Var WipeUserDataFlag

; ExtractServerUrl parses /SERVER=<url> or /SERVER="<url>" from the full command line
; without truncating URLs containing "://" (unlike FileFunc.nsh GetOptions which splits on "/").
Function ExtractServerUrl
  Exch $R0 ; input cmdline
  Push $R1
  Push $R2
  Push $R3
  Push $R4
  Push $R5
  StrCpy $R1 ""
  StrLen $R2 $R0
  StrCpy $R3 0
  loop_find:
    IntCmp $R3 $R2 done 0 done
    StrCpy $R4 $R0 8 $R3
    StrCmp $R4 "/SERVER=" found_prefix
    IntOp $R3 $R3 + 1
    Goto loop_find
  found_prefix:
    IntOp $R3 $R3 + 8
    StrCpy $R5 $R0 1 $R3
    StrCmp $R5 '"' quoted_val unquoted_val
  quoted_val:
    IntOp $R3 $R3 + 1
    loop_q:
      IntCmp $R3 $R2 done 0 done
      StrCpy $R5 $R0 1 $R3
      StrCmp $R5 '"' done
      StrCpy $R1 "$R1$R5"
      IntOp $R3 $R3 + 1
      Goto loop_q
  unquoted_val:
    loop_u:
      IntCmp $R3 $R2 done 0 done
      StrCpy $R5 $R0 1 $R3
      StrCmp $R5 " " done
      StrCmp $R5 "$\t" done
      StrCpy $R1 "$R1$R5"
      IntOp $R3 $R3 + 1
      Goto loop_u
  done:
  StrCpy $R0 $R1
  Pop $R5
  Pop $R4
  Pop $R3
  Pop $R2
  Pop $R1
  Exch $R0
FunctionEnd

Function .onInit
  StrCpy $ServerUrlArg ""
  StrCpy $AutoRestartFlag "0"

  ${GetParameters} $R0
  Push $R0
  Call ExtractServerUrl
  Pop $ServerUrlArg

  ClearErrors
  ${GetOptions} $R0 "/AUTORESTART" $R1
  ${IfNot} ${Errors}
    StrCpy $AutoRestartFlag "1"
  ${EndIf}

  ; Check Microsoft Edge WebView2 Runtime presence (Evergreen)
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 == ""
    ReadRegStr $0 HKLM "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $0 == ""
    ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $0 == ""
    ${IfNot} ${Silent}
      MessageBox MB_ICONINFORMATION|MB_OK "Kanri Desktop requires Microsoft Edge WebView2 Runtime (built into Windows 11 and modern Windows 10). If the app fails to open, please install WebView2 Runtime from Microsoft."
    ${EndIf}
  ${EndIf}
FunctionEnd

Section "Kanri Desktop Core (Required)" SecCore
  SectionIn RO
  SetOutPath "$INSTDIR"

  ; Gracefully stop any running instance via Named Pipe IPC before replacing files
  ${If} ${FileExists} "$INSTDIR\kanri-desktop.exe"
    nsExec::ExecToLog '"$INSTDIR\kanri-desktop.exe" --quit'
    Sleep 400
  ${EndIf}
  nsExec::ExecToLog 'taskkill /F /IM kanri-desktop.exe'

  File "${DIST_DIR}\kanri-desktop.exe"
  File "${DIST_DIR}\kanri-syncd.exe"
  File "${DIST_DIR}\kanri.ico"

  WriteUninstaller "$INSTDIR\Uninstall.exe"
SectionEnd

Section "Explorer Integration (Context Menu & Sidebar)" SecExplorer
SectionEnd

Section "Start Kanri Desktop on Windows Sign-In" SecAutoStart
SectionEnd

Section "Create Desktop Shortcut" SecDesktopShortcut
SectionEnd

Section -PostInstall
  ; Build single-source-of-truth --post-install flags respecting selected components and silent CLI overrides
  StrCpy $R2 '--post-install --install-dir "$INSTDIR" --install-scope user'

  ${GetParameters} $R0

  ; Auto-start flag
  ClearErrors
  ${GetOptions} $R0 "/NOAUTOSTART" $R1
  ${IfNot} ${Errors}
    StrCpy $R2 '$R2 --no-autostart'
  ${ElseIfNot} ${SectionIsSelected} ${SecAutoStart}
    StrCpy $R2 '$R2 --no-autostart'
  ${EndIf}

  ; Explorer context menu & nav pane flags
  ClearErrors
  ${GetOptions} $R0 "/NOEXPLORER" $R1
  ${IfNot} ${Errors}
    StrCpy $R2 '$R2 --no-explorer'
  ${ElseIfNot} ${SectionIsSelected} ${SecExplorer}
    StrCpy $R2 '$R2 --no-explorer'
  ${EndIf}

  ClearErrors
  ${GetOptions} $R0 "/NONAVPANE" $R1
  ${IfNot} ${Errors}
    StrCpy $R2 '$R2 --no-navpane'
  ${ElseIfNot} ${SectionIsSelected} ${SecExplorer}
    StrCpy $R2 '$R2 --no-navpane'
  ${EndIf}

  ; Desktop shortcut flag
  ClearErrors
  ${GetOptions} $R0 "/NODESKTOP" $R1
  ${If} ${Errors}
    ${If} ${SectionIsSelected} ${SecDesktopShortcut}
      StrCpy $R2 '$R2 --create-desktop'
    ${EndIf}
  ${EndIf}

  ; Optional enterprise server URL pre-configuration
  ${If} $ServerUrlArg != ""
    StrCpy $R2 '$R2 --server-url "$ServerUrlArg"'
  ${EndIf}

  nsExec::ExecToLog '"$INSTDIR\kanri-desktop.exe" $R2'

  ; If invoked by silent auto-updater with /AUTORESTART, relaunch immediately in system tray
  ${If} $AutoRestartFlag == "1"
    Exec '"$INSTDIR\kanri-desktop.exe" --minimized'
  ${EndIf}
SectionEnd

Function un.onInit
  StrCpy $WipeUserDataFlag "0"
  ${GetParameters} $R0
  ClearErrors
  ${GetOptions} $R0 "/WIPEDATA" $R1
  ${IfNot} ${Errors}
    StrCpy $WipeUserDataFlag "1"
  ${ElseIfNot} ${Silent}
    MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Do you also want to delete local Kanri Desktop sync metadata and cached settings? (Your synced files in local folders will NOT be deleted.)" IDYES wipe_yes IDNO wipe_no
    wipe_yes:
      StrCpy $WipeUserDataFlag "1"
    wipe_no:
  ${EndIf}
FunctionEnd

Section "Uninstall"
  ${If} ${FileExists} "$INSTDIR\kanri-desktop.exe"
    nsExec::ExecToLog '"$INSTDIR\kanri-desktop.exe" --quit'
    Sleep 400
  ${EndIf}
  nsExec::ExecToLog 'taskkill /F /IM kanri-desktop.exe'

  ; Delegate registry, URI protocol, App Paths, Explorer menu, Nav Pane, and AUMID shortcut cleanup to single source of truth
  ${If} ${FileExists} "$INSTDIR\kanri-desktop.exe"
    ${If} $WipeUserDataFlag == "1"
      nsExec::ExecToLog '"$INSTDIR\kanri-desktop.exe" --pre-uninstall --wipe-data'
    ${Else}
      nsExec::ExecToLog '"$INSTDIR\kanri-desktop.exe" --pre-uninstall'
    ${EndIf}
  ${EndIf}

  Delete "$INSTDIR\kanri-desktop.exe"
  Delete "$INSTDIR\kanri-syncd.exe"
  Delete "$INSTDIR\kanri.ico"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
