//go:build windows

package winint

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	appRegPath          = `Software\KanriDesktop`
	policyRegPath       = `Software\Policies\KanriDesktop`
	uninstallRegPath    = `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + UninstallRegKeyName
	appPathsRegPath     = `Software\Microsoft\Windows\CurrentVersion\App Paths\kanri-desktop.exe`
	uriProtocolRegPath  = `Software\Classes\` + URIProtocolScheme
	navPaneCLSIDRegPath = `Software\Classes\CLSID\` + ExplorerNavPaneCLSID
	navPaneNSRegPath    = `Software\Microsoft\Windows\CurrentVersion\Explorer\Desktop\NameSpace\` + ExplorerNavPaneCLSID
	hideDesktopRegPath  = `Software\Microsoft\Windows\CurrentVersion\Explorer\HideDesktopIcons\NewStartPanel`
)

var (
	shell32DLL              = windows.NewLazySystemDLL("shell32.dll")
	procSetCurrentAppID     = shell32DLL.NewProc("SetCurrentProcessExplicitAppUserModelID")
	procSHChangeNotify      = shell32DLL.NewProc("SHChangeNotify")
	helloParentHWND         atomic.Uintptr
)

// SetCurrentProcessAppUserModelID binds the running process to Kanri.Desktop so Windows
// taskbar grouping and native Toast notifications resolve the app icon and title.
func SetCurrentProcessAppUserModelID() {
	if procSetCurrentAppID.Find() != nil {
		return
	}
	if ptr, err := windows.UTF16PtrFromString(AppUserModelID); err == nil {
		_, _, _ = procSetCurrentAppID.Call(uintptr(unsafe.Pointer(ptr)))
	}
}

// SetHelloParentHWND sets the parent window handle for Windows Hello CredUI prompts.
func SetHelloParentHWND(hwnd uintptr) {
	helloParentHWND.Store(hwnd)
}

func getHelloParentHWND() uintptr {
	return helloParentHWND.Load()
}

func notifyShellAssocChanged() {
	if procSHChangeNotify.Find() != nil {
		return
	}
	const shcneAssocChanged = 0x08000000
	const shcnfIDList = 0x0000
	_, _, _ = procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}

// PreconfiguredServerURL reads an enterprise GPO/installer pre-configured server URL from
// HKLM\Software\Policies\KanriDesktop, HKCU\Software\Policies\KanriDesktop, or HKCU\Software\KanriDesktop.
func PreconfiguredServerURL() string {
	checks := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, policyRegPath},
		{registry.CURRENT_USER, policyRegPath},
		{registry.CURRENT_USER, appRegPath},
	}
	for _, c := range checks {
		k, err := registry.OpenKey(c.root, c.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetStringValue("ServerUrl")
		k.Close()
		if err == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// DefaultWorkspaceRoot returns the default Windows folder where Kanri spaces are mounted (%USERPROFILE%\Kanri).
func DefaultWorkspaceRoot() string {
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, "Kanri")
	}
	return ""
}

// InspectOSIntegration reads live Windows registry bindings for the current executable.
func InspectOSIntegration(exePath string) OSIntegrationStatus {
	if strings.TrimSpace(exePath) == "" {
		exePath, _ = os.Executable()
	}
	cleanExe := filepath.Clean(exePath)
	st := OSIntegrationStatus{
		Supported:              true,
		ExecutablePath:         cleanExe,
		InstallScope:           "portable",
		PreconfiguredServerURL: PreconfiguredServerURL(),
		WorkspaceRoot:          DefaultWorkspaceRoot(),
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, appRegPath, registry.QUERY_VALUE); err == nil {
		if dir, _, err := k.GetStringValue("InstallDir"); err == nil && strings.TrimSpace(dir) != "" {
			st.InstallDir = filepath.Clean(dir)
			if strings.EqualFold(filepath.Dir(cleanExe), st.InstallDir) {
				st.Installed = true
			}
		}
		if scope, _, err := k.GetStringValue("InstallScope"); err == nil && strings.TrimSpace(scope) != "" {
			st.InstallScope = scope
		} else if st.Installed {
			st.InstallScope = "user"
		}
		k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, uriProtocolRegPath+`\shell\open\command`, registry.QUERY_VALUE); err == nil {
		if cmd, _, err := k.GetStringValue(""); err == nil && strings.Contains(strings.ToLower(cmd), "kanri-desktop.exe") {
			st.ProtocolRegistered = true
		}
		k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, appPathsRegPath, registry.QUERY_VALUE); err == nil {
		if p, _, err := k.GetStringValue(""); err == nil && strings.TrimSpace(p) != "" {
			st.AppPathsRegistered = true
		}
		k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\Directory\shell\Kanri`, registry.QUERY_VALUE); err == nil {
		st.ExplorerMenuRegistered = true
		k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, navPaneNSRegPath, registry.QUERY_VALUE); err == nil {
		st.NavPaneRegistered = true
		k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, runRegPath, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetStringValue(runValueName); err == nil && strings.TrimSpace(v) != "" {
			st.AutoStartRegistered = true
		}
		k.Close()
	}
	return st
}

// RegisterURIProtocol registers the kanri:// custom URI protocol handler under HKCU.
func RegisterURIProtocol(exePath string) error {
	cleanExe := filepath.Clean(exePath)
	root, _, err := registry.CreateKey(registry.CURRENT_USER, uriProtocolRegPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	_ = root.SetStringValue("", "URL:Kanri Protocol")
	_ = root.SetStringValue("URL Protocol", "")
	root.Close()

	iconKey, _, err := registry.CreateKey(registry.CURRENT_USER, uriProtocolRegPath+`\DefaultIcon`, registry.SET_VALUE)
	if err == nil {
		_ = iconKey.SetStringValue("", fmt.Sprintf(`"%s",0`, cleanExe))
		iconKey.Close()
	}
	cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER, uriProtocolRegPath+`\shell\open\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer cmdKey.Close()
	return cmdKey.SetStringValue("", fmt.Sprintf(`"%s" --uri "%%1"`, cleanExe))
}

// UnregisterURIProtocol removes the kanri:// custom URI protocol handler from HKCU.
func UnregisterURIProtocol() error {
	deleteRegistryTree(registry.CURRENT_USER, uriProtocolRegPath)
	return nil
}

// RegisterAppPaths registers kanri-desktop.exe in HKCU App Paths so Win+R / ShellExecute resolves it cleanly.
func RegisterAppPaths(exePath string) error {
	cleanExe := filepath.Clean(exePath)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, appPathsRegPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue("", cleanExe); err != nil {
		return err
	}
	return k.SetStringValue("Path", filepath.Dir(cleanExe))
}

// UnregisterAppPaths removes the App Paths entry.
func UnregisterAppPaths() error {
	deleteRegistryTree(registry.CURRENT_USER, appPathsRegPath)
	return nil
}

// RegisterExplorerNavPane pins a "Kanri" folder entry into the Windows Explorer left navigation pane
// (OneDrive / Dropbox style) without requiring admin elevation.
func RegisterExplorerNavPane(exePath, workspaceRoot, displayName string) error {
	cleanExe := filepath.Clean(exePath)
	if strings.TrimSpace(workspaceRoot) == "" {
		workspaceRoot = DefaultWorkspaceRoot()
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil
	}
	if err := os.MkdirAll(workspaceRoot, 0o755); err != nil {
		return err
	}
	if strings.TrimSpace(displayName) == "" {
		displayName = "Kanri"
	}

	k, _, err := registry.CreateKey(registry.CURRENT_USER, navPaneCLSIDRegPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	_ = k.SetStringValue("", displayName)
	_ = k.SetDWordValue("System.IsPinnedToNameSpaceTree", 1)
	_ = k.SetDWordValue("SortOrderIndex", 0x42)
	k.Close()

	if ik, _, err := registry.CreateKey(registry.CURRENT_USER, navPaneCLSIDRegPath+`\DefaultIcon`, registry.SET_VALUE); err == nil {
		_ = ik.SetStringValue("", fmt.Sprintf(`"%s",0`, cleanExe))
		ik.Close()
	}
	if ips, _, err := registry.CreateKey(registry.CURRENT_USER, navPaneCLSIDRegPath+`\InProcServer32`, registry.SET_VALUE); err == nil {
		_ = ips.SetExpandStringValue("", `%SYSTEMROOT%\system32\shell32.dll`)
		ips.Close()
	}
	if inst, _, err := registry.CreateKey(registry.CURRENT_USER, navPaneCLSIDRegPath+`\Instance`, registry.SET_VALUE); err == nil {
		_ = inst.SetStringValue("CLSID", "{0E5AAE11-A475-4c5b-AB00-C66DE400274E}")
		inst.Close()
	}
	if bag, _, err := registry.CreateKey(registry.CURRENT_USER, navPaneCLSIDRegPath+`\Instance\InitPropertyBag`, registry.SET_VALUE); err == nil {
		_ = bag.SetDWordValue("Attributes", 0x11)
		_ = bag.SetStringValue("TargetFolderPath", filepath.Clean(workspaceRoot))
		bag.Close()
	}
	if sf, _, err := registry.CreateKey(registry.CURRENT_USER, navPaneCLSIDRegPath+`\ShellFolder`, registry.SET_VALUE); err == nil {
		_ = sf.SetDWordValue("FolderValueFlags", 0x28)
		_ = sf.SetDWordValue("Attributes", 0xF080004D)
		sf.Close()
	}
	if ns, _, err := registry.CreateKey(registry.CURRENT_USER, navPaneNSRegPath, registry.SET_VALUE); err == nil {
		_ = ns.SetStringValue("", displayName)
		ns.Close()
	}
	if hd, _, err := registry.CreateKey(registry.CURRENT_USER, hideDesktopRegPath, registry.SET_VALUE); err == nil {
		_ = hd.SetDWordValue(ExplorerNavPaneCLSID, 1)
		hd.Close()
	}
	notifyShellAssocChanged()
	return nil
}

// UnregisterExplorerNavPane removes the Kanri Explorer Navigation Pane sidebar entry.
func UnregisterExplorerNavPane() error {
	deleteRegistryTree(registry.CURRENT_USER, navPaneNSRegPath)
	deleteRegistryTree(registry.CURRENT_USER, navPaneCLSIDRegPath)
	if hd, err := registry.OpenKey(registry.CURRENT_USER, hideDesktopRegPath, registry.SET_VALUE); err == nil {
		_ = hd.DeleteValue(ExplorerNavPaneCLSID)
		hd.Close()
	}
	notifyShellAssocChanged()
	return nil
}

// WriteInstallRegistry records KanriDesktop install metadata and Apps & Features uninstall info.
func WriteInstallRegistry(installDir, exePath, version, scope, serverURL string, writeUninstall bool) error {
	cleanDir := filepath.Clean(installDir)
	cleanExe := filepath.Clean(exePath)
	if scope == "" {
		scope = "user"
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, appRegPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	_ = k.SetStringValue("InstallDir", cleanDir)
	_ = k.SetStringValue("InstallScope", scope)
	if strings.TrimSpace(version) != "" {
		_ = k.SetStringValue("Version", strings.TrimSpace(version))
	}
	if strings.TrimSpace(serverURL) != "" {
		_ = k.SetStringValue("ServerUrl", strings.TrimSpace(serverURL))
	}
	k.Close()

	if !writeUninstall {
		return nil
	}
	uk, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallRegPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer uk.Close()
	uninstaller := filepath.Join(cleanDir, "Uninstall.exe")
	_ = uk.SetStringValue("DisplayName", "Kanri Desktop")
	if strings.TrimSpace(version) != "" {
		_ = uk.SetStringValue("DisplayVersion", strings.TrimSpace(version))
	}
	_ = uk.SetStringValue("Publisher", "Kanri")
	_ = uk.SetStringValue("InstallLocation", cleanDir)
	_ = uk.SetStringValue("DisplayIcon", fmt.Sprintf(`"%s",0`, cleanExe))
	_ = uk.SetStringValue("UninstallString", fmt.Sprintf(`"%s"`, uninstaller))
	_ = uk.SetStringValue("QuietUninstallString", fmt.Sprintf(`"%s" /S`, uninstaller))
	_ = uk.SetDWordValue("NoModify", 1)
	_ = uk.SetDWordValue("NoRepair", 1)
	if estKB := estimateDirKB(cleanDir); estKB > 0 {
		_ = uk.SetDWordValue("EstimatedSize", estKB)
	}
	return nil
}

func estimateDirKB(dir string) uint32 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, iErr := d.Info(); iErr == nil {
			total += info.Size()
		}
		return nil
	})
	if total <= 0 {
		return 0
	}
	return uint32((total + 1023) / 1024)
}

// CreateShortcutWithAUMID creates a Windows .lnk shortcut via WScript.Shell and stamps System.AppUserModel.ID
// on Start Menu shortcuts so native Windows 10/11 Toast notifications display Kanri's identity.
func CreateShortcutWithAUMID(lnkPath, targetPath, args, workingDir, iconPath, description string) error {
	if err := os.MkdirAll(filepath.Dir(lnkPath), 0o755); err != nil {
		return err
	}
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err == nil {
		defer ole.CoUninitialize()
	}
	shellObj, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return err
	}
	defer shellObj.Release()
	wshell, err := shellObj.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return err
	}
	defer wshell.Release()

	scVar, err := oleutil.CallMethod(wshell, "CreateShortcut", filepath.Clean(lnkPath))
	if err != nil {
		return err
	}
	sc := scVar.ToIDispatch()
	defer sc.Release()

	_, _ = oleutil.PutProperty(sc, "TargetPath", filepath.Clean(targetPath))
	if args != "" {
		_, _ = oleutil.PutProperty(sc, "Arguments", args)
	}
	if workingDir == "" {
		workingDir = filepath.Dir(targetPath)
	}
	_, _ = oleutil.PutProperty(sc, "WorkingDirectory", filepath.Clean(workingDir))
	if iconPath == "" {
		iconPath = fmt.Sprintf("%s,0", filepath.Clean(targetPath))
	}
	_, _ = oleutil.PutProperty(sc, "IconLocation", iconPath)
	if description != "" {
		_, _ = oleutil.PutProperty(sc, "Description", description)
	}
	if _, err := oleutil.CallMethod(sc, "Save"); err != nil {
		return err
	}
	_ = stampShortcutAUMID(lnkPath, AppUserModelID)
	return nil
}

// stampShortcutAUMID attaches PKEY_AppUserModel_ID ({9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}, 5)
// to an existing .lnk file via IShellLinkW + IPersistFile + IPropertyStore.
func stampShortcutAUMID(lnkPath, aumid string) error {
	clsidShellLink := ole.NewGUID("{00021401-0000-0000-C000-000000000046}")
	iidShellLinkW := ole.NewGUID("{000214F9-0000-0000-C000-000000000046}")
	iidPersistFile := ole.NewGUID("{0000010b-0000-0000-C000-000000000046}")
	iidPropertyStore := ole.NewGUID("{886d8eeb-8cf2-4446-8d02-cdba1dbdcf99}")

	unk, err := ole.CreateInstance(clsidShellLink, iidShellLinkW)
	if err != nil || unk == nil {
		return err
	}
	defer unk.Release()

	pf, err := unk.QueryInterface(iidPersistFile)
	if err != nil || pf == nil {
		return err
	}
	defer pf.Release()

	// IPersistFile::Load is vtable index 5 (QueryInterface=0, AddRef=1, Release=2, GetClassID=3, IsDirty=4, Load=5, Save=6)
	pathPtr, err := windows.UTF16PtrFromString(filepath.Clean(lnkPath))
	if err != nil {
		return err
	}
	pfVtbl := *(**[10]uintptr)(unsafe.Pointer(pf))
	hr, _, _ := syscall.SyscallN(pfVtbl[5], uintptr(unsafe.Pointer(pf)), uintptr(unsafe.Pointer(pathPtr)), 2 /* STGM_READWRITE */)
	if int32(hr) < 0 {
		return fmt.Errorf("IPersistFile::Load failed: 0x%08x", uint32(hr))
	}

	ps, err := unk.QueryInterface(iidPropertyStore)
	if err != nil || ps == nil {
		return err
	}
	defer ps.Release()

	type propertyKey struct {
		fmtid ole.GUID
		pid   uint32
	}
	type propVariant struct {
		vt   uint16
		res1 uint16
		res2 uint16
		res3 uint16
		val  uintptr
		pad  uintptr
	}
	pkey := propertyKey{
		fmtid: *ole.NewGUID("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}"),
		pid:   5,
	}
	aumidPtr, err := windows.UTF16PtrFromString(aumid)
	if err != nil {
		return err
	}
	pv := propVariant{
		vt:  31, // VT_LPWSTR
		val: uintptr(unsafe.Pointer(aumidPtr)),
	}
	// IPropertyStore::SetValue = vtable 6, Commit = vtable 7
	psVtbl := *(**[10]uintptr)(unsafe.Pointer(ps))
	hr, _, _ = syscall.SyscallN(psVtbl[6], uintptr(unsafe.Pointer(ps)), uintptr(unsafe.Pointer(&pkey)), uintptr(unsafe.Pointer(&pv)))
	if int32(hr) < 0 {
		return fmt.Errorf("IPropertyStore::SetValue failed: 0x%08x", uint32(hr))
	}
	hr, _, _ = syscall.SyscallN(psVtbl[7], uintptr(unsafe.Pointer(ps)))
	if int32(hr) < 0 {
		return fmt.Errorf("IPropertyStore::Commit failed: 0x%08x", uint32(hr))
	}
	// IPersistFile::Save = vtable 6
	hr, _, _ = syscall.SyscallN(pfVtbl[6], uintptr(unsafe.Pointer(pf)), uintptr(unsafe.Pointer(pathPtr)), 1)
	if int32(hr) < 0 {
		return fmt.Errorf("IPersistFile::Save failed: 0x%08x", uint32(hr))
	}
	return nil
}

// PostInstall executes the canonical single-source-of-truth Windows registry & shell registration.
func PostInstall(opts PostInstallOptions) error {
	exePath := strings.TrimSpace(opts.ExePath)
	if exePath == "" {
		exePath, _ = os.Executable()
	}
	exePath = filepath.Clean(exePath)
	installDir := strings.TrimSpace(opts.InstallDir)
	if installDir == "" {
		installDir = filepath.Dir(exePath)
	}
	locale := strings.TrimSpace(opts.Locale)
	if locale == "" {
		locale = DetectSystemLocale()
	}

	var firstErr error
	record := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	record(WriteInstallRegistry(installDir, exePath, opts.Version, opts.InstallScope, opts.ServerURL, opts.WriteUninstallMeta))
	record(RegisterURIProtocol(exePath))
	record(RegisterAppPaths(exePath))
	record(SetAutoStart(opts.EnableAutoStart, exePath))

	if opts.EnableExplorer {
		record(InstallExplorerContextMenu(exePath, locale))
	} else {
		_ = UninstallExplorerContextMenu()
	}
	if opts.EnableNavPane && opts.EnableExplorer {
		record(RegisterExplorerNavPane(exePath, opts.WorkspaceRoot, "Kanri"))
	} else {
		_ = UnregisterExplorerNavPane()
	}

	if opts.CreateStartMenu {
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			smDir := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Kanri Desktop")
			_ = CreateShortcutWithAUMID(
				filepath.Join(smDir, "Kanri Desktop.lnk"),
				exePath, "", installDir, fmt.Sprintf("%s,0", exePath),
				"Kanri Enterprise Knowledge Base Sync Client",
			)
		}
	}
	if opts.CreateDesktopLnk {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			_ = CreateShortcutWithAUMID(
				filepath.Join(home, "Desktop", "Kanri Desktop.lnk"),
				exePath, "", installDir, fmt.Sprintf("%s,0", exePath),
				"Kanri Enterprise Knowledge Base Sync Client",
			)
		}
	}
	notifyShellAssocChanged()
	return firstErr
}

// PreUninstall removes all HKCU Windows registry bindings, shortcuts, and optional local metadata.
func PreUninstall(opts PreUninstallOptions) error {
	_ = SetAutoStart(false, "")
	_ = UninstallExplorerContextMenu()
	_ = UnregisterExplorerNavPane()
	_ = UnregisterURIProtocol()
	_ = UnregisterAppPaths()
	deleteRegistryTree(registry.CURRENT_USER, uninstallRegPath)
	deleteRegistryTree(registry.CURRENT_USER, appRegPath)

	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		smDir := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Kanri Desktop")
		_ = os.RemoveAll(smDir)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		_ = os.Remove(filepath.Join(home, "Desktop", "Kanri Desktop.lnk"))
	}
	if opts.WipeUserData && strings.TrimSpace(opts.DataDir) != "" {
		_ = os.RemoveAll(opts.DataDir)
	}
	notifyShellAssocChanged()
	return nil
}
