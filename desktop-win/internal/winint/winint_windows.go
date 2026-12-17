//go:build windows

package winint

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// --- Cloud Files API (cfapi.dll) dynamic loader for native Explorer sync status badges ---

type cfapiRegistrar struct {
	dll                *windows.LazyDLL
	procRegister       *windows.LazyProc
	procUnregister     *windows.LazyProc
	procSetInSyncState *windows.LazyProc
}

// NewCloudFilesRegistrar dynamically binds to Windows 10/11 cfapi.dll (zero COM DLL / 15-slot icon limit).
// Gracefully degrades to no-op on non-NTFS or older Windows builds without cldflt.
func NewCloudFilesRegistrar() SyncRootRegistrar {
	dll := windows.NewLazySystemDLL("cldapi.dll")
	return &cfapiRegistrar{
		dll:                dll,
		procRegister:       dll.NewProc("CfRegisterSyncRoot"),
		procUnregister:     dll.NewProc("CfUnregisterSyncRoot"),
		procSetInSyncState: dll.NewProc("CfSetInSyncState"),
	}
}

func (c *cfapiRegistrar) Available() bool {
	return c.dll.Load() == nil && c.procSetInSyncState.Find() == nil
}

// cfSyncRegistration mirrors Win32 CF_SYNC_REGISTRATION layout for CfRegisterSyncRoot.
type cfSyncRegistration struct {
	StructSize          uint32
	ProviderName        *uint16
	ProviderVersion     *uint16
	SyncRootIdentity    *byte
	SyncRootIdentityLen uint32
	FileIdentity        *byte
	FileIdentityLen     uint32
	ProviderId          windows.GUID
}

// cfSyncPolicies mirrors Win32 CF_SYNC_POLICIES (always full hydration for local-first sync folders).
type cfSyncPolicies struct {
	StructSize           uint32
	HydrationPrimary     uint16
	HydrationModifier    uint16
	PopulationPrimary    uint16
	PopulationModifier   uint16
	InSync               uint32
	HardLink             uint32
	PlaceholderManagement uint32
}

var kanriCFProviderGUID = windows.GUID{
	Data1: 0x6b616e72,
	Data2: 0x6957,
	Data3: 0x494e,
	Data4: [8]byte{0x91, 0x53, 0x79, 0x6e, 0x63, 0x52, 0x6f, 0x01},
}

func (c *cfapiRegistrar) RegisterRoot(syncRootID, displayName, localPath string) error {
	if !c.Available() || c.procRegister.Find() != nil {
		return nil
	}
	pathPtr, err := windows.UTF16PtrFromString(filepath.Clean(localPath))
	if err != nil {
		return err
	}
	provName, _ := windows.UTF16PtrFromString("Kanri")
	provVer, _ := windows.UTF16PtrFromString("1.0")
	idBytes := []byte(syncRootID)

	reg := cfSyncRegistration{
		StructSize:          uint32(unsafe.Sizeof(cfSyncRegistration{})),
		ProviderName:        provName,
		ProviderVersion:     provVer,
		SyncRootIdentity:    &idBytes[0],
		SyncRootIdentityLen: uint32(len(idBytes)),
		ProviderId:          kanriCFProviderGUID,
	}
	pol := cfSyncPolicies{
		StructSize:        uint32(unsafe.Sizeof(cfSyncPolicies{})),
		HydrationPrimary:  3, // CF_HYDRATION_POLICY_ALWAYS_FULL
		PopulationPrimary: 3, // CF_POPULATION_POLICY_ALWAYS_FULL
		InSync:            0, // CF_INSYNC_POLICY_NONE
	}
	hr, _, _ := c.procRegister.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&reg)),
		uintptr(unsafe.Pointer(&pol)),
		0, // CF_REGISTER_FLAG_NONE
	)
	if int32(hr) < 0 {
		// Gracefully ignore non-NTFS / already-registered HRESULTs without breaking core sync.
		return nil
	}
	return nil
}

func (c *cfapiRegistrar) UnregisterRoot(localPath string) error {
	if !c.Available() || c.procUnregister.Find() != nil {
		return nil
	}
	clean := filepath.Clean(localPath)
	pathPtr, err := windows.UTF16PtrFromString(clean)
	if err != nil {
		return err
	}
	_, _, _ = c.procUnregister.Call(uintptr(unsafe.Pointer(pathPtr)))
	// Clear any residual cloud/offline attributes left by prior broken registrations so
	// Windows Explorer immediately opens the directory as a normal NTFS folder.
	if attrs, aErr := windows.GetFileAttributes(pathPtr); aErr == nil && attrs != windows.INVALID_FILE_ATTRIBUTES {
		const cloudBits = uint32(windows.FILE_ATTRIBUTE_OFFLINE) | 0x00040000 | 0x00400000
		if attrs&cloudBits != 0 {
			cleaned := attrs &^ cloudBits
			if cleaned == 0 {
				cleaned = windows.FILE_ATTRIBUTE_NORMAL
			}
			_ = windows.SetFileAttributes(pathPtr, cleaned)
		}
	}
	return nil
}

func (c *cfapiRegistrar) SetInSync(localPath string, inSync bool) error {
	if !c.Available() {
		return nil
	}
	pathPtr, err := windows.UTF16PtrFromString(localPath)
	if err != nil {
		return nil
	}
	h, err := windows.CreateFile(
		pathPtr,
		windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)

	var state uint32 // CF_IN_SYNC_STATE_NOT_IN_SYNC = 0
	if inSync {
		state = 1 // CF_IN_SYNC_STATE_IN_SYNC
	}
	_, _, _ = c.procSetInSyncState.Call(uintptr(h), uintptr(state), 0, 0)
	return nil
}

// --- Explorer Cascading Context Menu & HKCU Run Autostart ---

const (
	runRegPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "KanriDesktop"
)

func SetAutoStart(enabled bool, exePath string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runRegPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enabled {
		_ = k.DeleteValue(runValueName)
		return nil
	}
	return k.SetStringValue(runValueName, fmt.Sprintf(`"%s" --minimized`, exePath))
}

type menuLabels struct {
	Root        string
	OpenWeb     string
	CopyShare   string
	ViewHistory string
	SyncNow     string
}

func localizedMenuLabels(locale string) menuLabels {
	switch locale {
	case "zh-Hans":
		return menuLabels{
			Root:        "Kanri",
			OpenWeb:     "在 Kanri Web 中打开",
			CopyShare:   "复制 Kanri 分享链接",
			ViewHistory: "查看云端版本历史",
			SyncNow:     "立即同步此文件夹",
		}
	case "zh-Hant":
		return menuLabels{
			Root:        "Kanri",
			OpenWeb:     "在 Kanri Web 中開啟",
			CopyShare:   "複製 Kanri 分享連結",
			ViewHistory: "檢視雲端版本歷史",
			SyncNow:     "立即同步此資料夾",
		}
	case "ja":
		return menuLabels{
			Root:        "Kanri",
			OpenWeb:     "Kanri Web で開く",
			CopyShare:   "Kanri 共有リンクをコピー",
			ViewHistory: "クラウド履歴を表示",
			SyncNow:     "今すぐ同期",
		}
	case "ko":
		return menuLabels{
			Root:        "Kanri",
			OpenWeb:     "Kanri 웹에서 열기",
			CopyShare:   "Kanri 공유 링크 복사",
			ViewHistory: "클라우드 버전 기록 보기",
			SyncNow:     "지금 동기화",
		}
	default:
		return menuLabels{
			Root:        "Kanri",
			OpenWeb:     "Open in Kanri Web",
			CopyShare:   "Copy Kanri Share Link",
			ViewHistory: "View Cloud Version History",
			SyncNow:     "Sync Folder Now",
		}
	}
}

var explorerShellTargets = []struct {
	regBase string
	argVar  string
	isBg    bool
}{
	{regBase: `Software\Classes\*\shell\Kanri`, argVar: `%1`, isBg: false},
	{regBase: `Software\Classes\Directory\shell\Kanri`, argVar: `%1`, isBg: false},
	{regBase: `Software\Classes\Directory\Background\shell\Kanri`, argVar: `%V`, isBg: true},
}

// InstallExplorerContextMenu writes HKCU per-user cascading Explorer menus (no admin elevation required).
func InstallExplorerContextMenu(exePath, locale string) error {
	labels := localizedMenuLabels(locale)
	for _, tgt := range explorerShellTargets {
		rootKey, _, err := registry.CreateKey(registry.CURRENT_USER, tgt.regBase, registry.SET_VALUE)
		if err != nil {
			return err
		}
		_ = rootKey.SetStringValue("MUIVerb", labels.Root)
		_ = rootKey.SetStringValue("SubCommands", "")
		_ = rootKey.SetStringValue("Icon", fmt.Sprintf(`"%s",0`, exePath))
		rootKey.Close()

		actions := []struct {
			id    string
			label string
			onlyItem bool
		}{
			{id: "01_open_web", label: labels.OpenWeb, onlyItem: false},
			{id: "02_copy_share", label: labels.CopyShare, onlyItem: true},
			{id: "03_view_history", label: labels.ViewHistory, onlyItem: true},
			{id: "04_sync_now", label: labels.SyncNow, onlyItem: false},
		}
		actionFlag := map[string]string{
			"01_open_web":     "open-web",
			"02_copy_share":   "copy-share",
			"03_view_history": "view-history",
			"04_sync_now":     "sync-now",
		}

		for _, act := range actions {
			if tgt.isBg && act.onlyItem {
				continue
			}
			subPath := tgt.regBase + `\shell\` + act.id
			sk, _, sErr := registry.CreateKey(registry.CURRENT_USER, subPath, registry.SET_VALUE)
			if sErr != nil {
				continue
			}
			_ = sk.SetStringValue("MUIVerb", act.label)
			sk.Close()

			cmdKey, _, cErr := registry.CreateKey(registry.CURRENT_USER, subPath+`\command`, registry.SET_VALUE)
			if cErr != nil {
				continue
			}
			cmdStr := fmt.Sprintf(`"%s" --shell-action %s --path "%s"`, exePath, actionFlag[act.id], tgt.argVar)
			_ = cmdKey.SetStringValue("", cmdStr)
			cmdKey.Close()
		}
	}
	return nil
}

func UninstallExplorerContextMenu() error {
	for _, tgt := range explorerShellTargets {
		deleteRegistryTree(registry.CURRENT_USER, tgt.regBase)
	}
	return nil
}

func deleteRegistryTree(root registry.Key, subkey string) {
	k, err := registry.OpenKey(root, subkey, registry.ENUMERATE_SUB_KEYS|registry.READ)
	if err != nil {
		return
	}
	names, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, name := range names {
		deleteRegistryTree(root, subkey+`\`+name)
	}
	_ = registry.DeleteKey(root, subkey)
}

// --- Windows Shell, Clipboard, OS Version & Locale ---

func OpenURL(rawURL string) error {
	if strings.TrimSpace(rawURL) == "" {
		return nil
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func OpenFolder(localPath string) error {
	if strings.TrimSpace(localPath) == "" {
		return nil
	}
	cmd := exec.Command("explorer.exe", filepath.Clean(localPath))
	return cmd.Start()
}

func CopyToClipboard(text string) error {
	cmd := exec.Command("clip.exe")
	cmd.Stdin = strings.NewReader(text)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func OSVersionString() string {
	v := windows.RtlGetVersion()
	if v == nil {
		return "Windows"
	}
	if v.MajorVersion == 10 && v.BuildNumber >= 22000 {
		return fmt.Sprintf("Windows 11 (Build %d)", v.BuildNumber)
	}
	return fmt.Sprintf("Windows %d.%d (Build %d)", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}

var (
	kernel32DLL                 = windows.NewLazySystemDLL("kernel32.dll")
	procGetUserDefaultLocaleName = kernel32DLL.NewProc("GetUserDefaultLocaleName")
)

// DetectSystemLocale maps the active Windows UI locale (e.g. zh-CN, zh-TW, ja-JP, ko-KR)
// into one of Kanri's 5 supported locales: en, zh-Hans, zh-Hant, ja, ko.
func DetectSystemLocale() string {
	buf := make([]uint16, 85)
	r, _, _ := procGetUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r == 0 {
		return "en"
	}
	tag := strings.ToLower(windows.UTF16ToString(buf))
	switch {
	case strings.HasPrefix(tag, "zh-tw"), strings.HasPrefix(tag, "zh-hk"), strings.HasPrefix(tag, "zh-mo"), strings.Contains(tag, "hant"):
		return "zh-Hant"
	case strings.HasPrefix(tag, "zh"):
		return "zh-Hans"
	case strings.HasPrefix(tag, "ja"):
		return "ja"
	case strings.HasPrefix(tag, "ko"):
		return "ko"
	default:
		return "en"
	}
}

// --- Windows Service Control Manager (SCM) Integration for kanri-syncd ---

func isProcessElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

type shellExecuteInfoW struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       windows.Handle
}

var procShellExecuteExW = shell32DLL.NewProc("ShellExecuteExW")

func runElevatedExecutable(exePath string, args ...string) error {
	if procShellExecuteExW.Find() != nil {
		return fmt.Errorf("Windows ShellExecuteExW unavailable")
	}
	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	filePtr, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	var quoted []string
	for _, a := range args {
		quoted = append(quoted, syscall.EscapeArg(a))
	}
	paramsPtr, err := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	if err != nil {
		return err
	}
	dirPtr, _ := windows.UTF16PtrFromString(filepath.Dir(exePath))

	const seeMaskNoCloseProcess = 0x00000040
	const swHide = 0
	sei := shellExecuteInfoW{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		fMask:        seeMaskNoCloseProcess,
		hwnd:         getHelloParentHWND(),
		lpVerb:       verbPtr,
		lpFile:       filePtr,
		lpParameters: paramsPtr,
		lpDirectory:  dirPtr,
		nShow:        swHide,
	}
	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		if callErr == windows.ERROR_CANCELLED {
			return fmt.Errorf("administrator authorization was cancelled")
		}
		return callErr
	}
	if sei.hProcess != 0 {
		defer windows.CloseHandle(sei.hProcess)
		_, _ = windows.WaitForSingleObject(sei.hProcess, 60_000)
		var exitCode uint32
		if err := windows.GetExitCodeProcess(sei.hProcess, &exitCode); err == nil && exitCode != 0 {
			return fmt.Errorf("elevated service command exited with code %d", exitCode)
		}
	}
	return nil
}

func resolveSyncdExePath(override string) string {
	if strings.TrimSpace(override) != "" {
		return filepath.Clean(override)
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return filepath.Join(filepath.Dir(exe), "kanri-syncd.exe")
	}
	return "kanri-syncd.exe"
}

func QueryServiceStatus() ServiceStatus {
	// Use minimal read-only SCM rights (SC_MANAGER_CONNECT + SERVICE_QUERY_STATUS) so
	// standard non-elevated desktop processes accurately read service state without "unknown".
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return ServiceStatus{Supported: true, Installed: false, State: "unknown"}
	}
	defer windows.CloseServiceHandle(scm)

	namePtr, err := windows.UTF16PtrFromString(WindowsServiceName)
	if err != nil {
		return ServiceStatus{Supported: true, Installed: false, State: "unknown"}
	}
	h, err := windows.OpenService(scm, namePtr, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		if err == windows.ERROR_SERVICE_DOES_NOT_EXIST {
			return ServiceStatus{Supported: true, Installed: false, State: "not_installed"}
		}
		return ServiceStatus{Supported: true, Installed: false, State: "unknown"}
	}
	defer windows.CloseServiceHandle(h)

	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(h, &st); err != nil {
		return ServiceStatus{Supported: true, Installed: true, State: "unknown"}
	}
	return ServiceStatus{
		Supported: true,
		Installed: true,
		Running:   svc.State(st.CurrentState) == svc.Running,
		State:     serviceStateName(svc.State(st.CurrentState)),
	}
}

func InstallService(daemonExePath, dataDir string) error {
	daemonExePath = resolveSyncdExePath(daemonExePath)
	if !isProcessElevated() {
		args := []string{"--install"}
		if strings.TrimSpace(dataDir) != "" {
			args = append(args, "--data-dir", dataDir)
		}
		return runElevatedExecutable(daemonExePath, args...)
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	if s, err := m.OpenService(WindowsServiceName); err == nil {
		s.Close()
		return nil
	}
	args := []string{"--service"}
	if dataDir != "" {
		args = append(args, "--data-dir", dataDir)
	}
	s, err := m.CreateService(WindowsServiceName, daemonExePath, mgr.Config{
		DisplayName: WindowsServiceDisplayName,
		Description: WindowsServiceDescription,
		StartType:   mgr.StartAutomatic,
	}, args...)
	if err != nil {
		return err
	}
	defer s.Close()
	return nil
}

func UninstallService() error {
	if !isProcessElevated() {
		return runElevatedExecutable(resolveSyncdExePath(""), "--uninstall")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(WindowsServiceName)
	if err != nil {
		return nil
	}
	defer s.Close()
	_, _ = s.Control(svc.Stop)
	return s.Delete()
}

func StartService() error {
	if !isProcessElevated() {
		return runElevatedExecutable(resolveSyncdExePath(""), "--start")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(WindowsServiceName)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.Start()
}

func StopService() error {
	if !isProcessElevated() {
		return runElevatedExecutable(resolveSyncdExePath(""), "--stop")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(WindowsServiceName)
	if err != nil {
		return err
	}
	defer s.Close()
	_, err = s.Control(svc.Stop)
	return err
}

func IsRunningAsService() bool {
	isSvc, err := svc.IsWindowsService()
	return err == nil && isSvc
}

func serviceStateName(st svc.State) string {
	switch st {
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "starting"
	case svc.StopPending:
		return "stopping"
	case svc.Running:
		return "running"
	case svc.Paused:
		return "paused"
	default:
		return "unknown"
	}
}
