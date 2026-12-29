; Per-user installer: no administrator rights needed.
Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma
RequestExecutionLevel user

!define NAME "Download Tracker"
!define VERSION "1.1.0"
!define EXE "DownloadTracker.exe"
!define UNKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\DownloadTracker"
!define RUNKEY "Software\Microsoft\Windows\CurrentVersion\Run"

Name "${NAME}"
OutFile "..\dist\DownloadTracker-Setup-${VERSION}.exe"
InstallDir "$LOCALAPPDATA\Programs\Download Tracker"
InstallDirRegKey HKCU "${UNKEY}" "InstallLocation"
BrandingText "${NAME} ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${NAME}"
VIAddVersionKey "FileDescription" "${NAME} Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" ""

!include MUI2.nsh
!include Sections.nsh
!include WinMessages.nsh
!include FileFunc.nsh

!define MUI_ICON "icon.ico"
!define MUI_UNICON "icon.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "side.bmp"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "side.bmp"
!define MUI_ABORTWARNING

!define MUI_WELCOMEPAGE_TITLE "Install ${NAME}"
!define MUI_WELCOMEPAGE_TEXT "A small popup shows each download's name, speed and size while it runs.$\r$\n$\r$\nIt installs for your account only and doesn't need administrator rights."
!insertmacro MUI_PAGE_WELCOME
!define MUI_COMPONENTSPAGE_NODESC
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "${NAME} is installed"
!define MUI_FINISHPAGE_TEXT "It waits in the tray next to the clock. Click its icon for settings."
!define MUI_FINISHPAGE_RUN "$INSTDIR\${EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "Start ${NAME} now"
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; A running copy keeps its file locked, so it is asked to quit first.
!macro CloseApp un
Function ${un}CloseApp
  FindWindow $0 "DownloadTracker"
  IntCmp $0 0 closed
  SendMessage $0 ${WM_CLOSE} 0 0 /TIMEOUT=3000
  Sleep 800
  ; Version 1.0.0 doesn't quit when asked.
  nsExec::Exec '"$SYSDIR\taskkill.exe" /F /IM ${EXE}'
  Pop $0
  Sleep 300
  closed:
FunctionEnd
!macroend
!insertmacro CloseApp ""
!insertmacro CloseApp "un."

Section "${NAME} (required)" Main
  SectionIn RO
  Call CloseApp
  SetOutPath "$INSTDIR"
  File "..\dist\${EXE}"
  File "..\assets\Inter-LICENSE.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\${NAME}.lnk" "$INSTDIR\${EXE}"
  WriteRegStr HKCU "${UNKEY}" "DisplayName" "${NAME}"
  WriteRegStr HKCU "${UNKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNKEY}" "DisplayIcon" "$INSTDIR\${EXE}"
  WriteRegStr HKCU "${UNKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNKEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNKEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNKEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNKEY}" "EstimatedSize" $0
SectionEnd

Section "Start with Windows" Auto
  WriteRegStr HKCU "${RUNKEY}" "${NAME}" '"$INSTDIR\${EXE}"'
SectionEnd

Section /o "Desktop shortcut" Desk
  CreateShortcut "$DESKTOP\${NAME}.lnk" "$INSTDIR\${EXE}"
SectionEnd

Section "-Choices"
  ${IfNot} ${SectionIsSelected} ${Auto}
    DeleteRegValue HKCU "${RUNKEY}" "${NAME}"
  ${EndIf}
SectionEnd

Function .onInit
  ; An update keeps the choices made before.
  ReadRegStr $0 HKCU "${UNKEY}" "UninstallString"
  ${If} $0 != ""
    ReadRegStr $1 HKCU "${RUNKEY}" "${NAME}"
    ${If} $1 == ""
      !insertmacro UnselectSection ${Auto}
    ${EndIf}
    ${If} ${FileExists} "$DESKTOP\${NAME}.lnk"
      !insertmacro SelectSection ${Desk}
    ${EndIf}
  ${EndIf}
FunctionEnd

Section "Uninstall"
  Call un.CloseApp
  Delete "$INSTDIR\${EXE}"
  Delete "$INSTDIR\Inter-LICENSE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\${NAME}.lnk"
  Delete "$DESKTOP\${NAME}.lnk"
  Delete "$APPDATA\DownloadTracker\settings.json"
  RMDir "$APPDATA\DownloadTracker"
  DeleteRegValue HKCU "${RUNKEY}" "${NAME}"
  DeleteRegKey HKCU "${UNKEY}"
SectionEnd
