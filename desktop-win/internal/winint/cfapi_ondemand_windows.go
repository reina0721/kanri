//go:build windows

package winint

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cfHydrationPolicyProgressive = 1 // CF_HYDRATION_POLICY_PROGRESSIVE
	cfHydrationPolicyFull        = 2 // CF_HYDRATION_POLICY_FULL
	cfHydrationPolicyAlwaysFull  = 3 // CF_HYDRATION_POLICY_ALWAYS_FULL
	cfPopulationPolicyFull       = 2 // CF_POPULATION_POLICY_FULL (requires FETCH_PLACEHOLDERS!)
	cfPopulationPolicyAlwaysFull = 3 // CF_POPULATION_POLICY_ALWAYS_FULL (local directory always browsable)

	cfCallbackTypeFetchData       = 0
	cfCallbackTypeCancelFetchData = 2

	cfCreateFlagNone               = 0
	cfOperationTypeTransferData    = 0
	cfTransferDataFlagNone         = 0
	cfHydrateFlagNone              = 0
	cfDehydrateFlagNone            = 0
	cfConnectFlagRequireFullFile   = 0x00000008
	cfPlaceholderCreateFlagMarkSync = 0x00000002
)

// cfCallbackRegistration mirrors Win32 CF_CALLBACK_REGISTRATION.
type cfCallbackRegistration struct {
	Type     uint32
	_        uint32
	Callback uintptr
}

// cfCallbackInfo mirrors the prefix of Win32 CF_CALLBACK_INFO needed for FETCH_DATA dispatch.
type cfCallbackInfo struct {
	StructSize              uint32
	_                       uint32
	ConnectionKey           int64
	CallbackContext         uintptr
	VolumeGuidName          *uint16
	VolumeDosName           *uint16
	VolumeSerialNumber      uint32
	_                       uint32
	SyncRootFileId          int64
	SyncRootIdentity        *byte
	SyncRootIdentityLength  uint32
	_                       uint32
	FileId                  int64
	FileSize                int64
	NormalizedPath          *uint16
	TransferKey             int64
	PriorityHint            byte
	_                       [7]byte
	CorrelationVector       uintptr
	ProcessInfo             uintptr
	RequestKey              int64
	FileIdentity            *byte
	FileIdentityLength      uint32
}

// cfCallbackParametersFetch mirrors CF_CALLBACK_PARAMETERS for FETCH_DATA.
type cfCallbackParametersFetch struct {
	ParamSize            uint32
	Flags                uint32
	RequiredFileOffset   int64
	RequiredLength       int64
	OptionalFileOffset   int64
	OptionalLength       int64
	LastDehydrationTime  int64
	LastDehydrationReason uint32
}

type cfOperationInfo struct {
	StructSize        uint32
	Type              uint32
	ConnectionKey     int64
	TransferKey       int64
	CorrelationVector uintptr
	SyncStatus        uintptr
	RequestKey        int64
}

type cfOperationParamsTransferData struct {
	ParamSize        uint32
	Flags            uint32
	CompletionStatus uint32
	_                uint32
	Buffer           uintptr
	Offset           int64
	Length           int64
}

type cfPlaceholderCreateInfo struct {
	RelativeFileName   *uint16
	FsMetadata         cfFsMetadata
	FileIdentity       *byte
	FileIdentityLength uint32
	Flags              uint32
	Result             int32
	CreateUsn          int64
}

type cfFsMetadata struct {
	BasicInfo struct {
		CreationTime   int64
		LastAccessTime int64
		LastWriteTime  int64
		ChangeTime     int64
		FileAttributes uint32
		_              uint32
	}
	FileSize int64
}

type cfConnectionEntry struct {
	connKey int64
	fetch   FetchDataCallback
}

var (
	cfConnMu    sync.RWMutex
	cfConnByID  = map[uintptr]*cfConnectionEntry{}
	cfConnPaths = map[string]uintptr{}
	cfNextCtxID uintptr = 1

	cfFetchCallbackOnce sync.Once
	cfFetchCallbackPtr  uintptr
	cfCancelCallbackPtr uintptr
	cfExecuteProc       *windows.LazyProc
)

func initCFCallbacks(dll *windows.LazyDLL) {
	cfFetchCallbackOnce.Do(func() {
		cfExecuteProc = dll.NewProc("CfExecute")
		cfFetchCallbackPtr = syscall.NewCallback(handleCFFetchData)
		cfCancelCallbackPtr = syscall.NewCallback(handleCFCancelFetchData)
	})
}

func handleCFFetchData(infoPtr, paramPtr uintptr) uintptr {
	if infoPtr == 0 || paramPtr == 0 {
		return 0
	}
	info := (*cfCallbackInfo)(unsafe.Pointer(infoPtr))
	params := (*cfCallbackParametersFetch)(unsafe.Pointer(paramPtr))

	cfConnMu.RLock()
	entry := cfConnByID[info.CallbackContext]
	cfConnMu.RUnlock()
	if entry == nil || entry.fetch == nil {
		return 0
	}

	var fileIdentity string
	if info.FileIdentity != nil && info.FileIdentityLength > 0 && info.FileIdentityLength <= 4096 {
		buf := unsafe.Slice(info.FileIdentity, info.FileIdentityLength)
		fileIdentity = string(buf)
	}

	data, err := entry.fetch(fileIdentity, params.RequiredFileOffset, params.RequiredLength)

	opInfo := cfOperationInfo{
		StructSize:    uint32(unsafe.Sizeof(cfOperationInfo{})),
		Type:          cfOperationTypeTransferData,
		ConnectionKey: info.ConnectionKey,
		TransferKey:   info.TransferKey,
		RequestKey:    info.RequestKey,
	}
	opParams := cfOperationParamsTransferData{
		ParamSize: uint32(unsafe.Sizeof(cfOperationParamsTransferData{})),
		Flags:     cfTransferDataFlagNone,
		Offset:    params.RequiredFileOffset,
	}
	if err != nil {
		opParams.CompletionStatus = 0xC0000001 // STATUS_UNSUCCESSFUL
	} else {
		opParams.CompletionStatus = 0 // STATUS_SUCCESS
		opParams.Length = int64(len(data))
		if len(data) > 0 {
			opParams.Buffer = uintptr(unsafe.Pointer(&data[0]))
		}
	}
	if cfExecuteProc != nil && cfExecuteProc.Find() == nil {
		_, _, _ = cfExecuteProc.Call(
			uintptr(unsafe.Pointer(&opInfo)),
			uintptr(unsafe.Pointer(&opParams)),
		)
	}
	return 0
}

func handleCFCancelFetchData(_, _ uintptr) uintptr {
	return 0
}

func (c *cfapiRegistrar) SupportsOnDemand() bool {
	if !c.Available() {
		return false
	}
	return c.dll.NewProc("CfConnectSyncRoot").Find() == nil &&
		c.dll.NewProc("CfCreatePlaceholders").Find() == nil &&
		c.dll.NewProc("CfHydratePlaceholder").Find() == nil &&
		c.dll.NewProc("CfDehydratePlaceholder").Find() == nil
}

func (c *cfapiRegistrar) RegisterRootWithHydration(syncRootID, displayName, localPath string, onDemand bool) error {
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
	hyd := uint16(cfHydrationPolicyAlwaysFull)
	if onDemand {
		hyd = cfHydrationPolicyProgressive
	}
	pol := cfSyncPolicies{
		StructSize:        uint32(unsafe.Sizeof(cfSyncPolicies{})),
		HydrationPrimary:  hyd,
		PopulationPrimary: cfPopulationPolicyAlwaysFull,
		InSync:            0,
	}
	hr, _, _ := c.procRegister.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&reg)),
		uintptr(unsafe.Pointer(&pol)),
		0,
	)
	if int32(hr) < 0 {
		return fmt.Errorf("CfRegisterSyncRoot failed (HRESULT 0x%08x)", uint32(hr))
	}
	return nil
}

func (c *cfapiRegistrar) ConnectSyncRoot(localPath string, fetch FetchDataCallback) error {
	if !c.SupportsOnDemand() || fetch == nil {
		return nil
	}
	clean := filepath.Clean(localPath)
	initCFCallbacks(c.dll)

	cfConnMu.Lock()
	if _, exists := cfConnPaths[clean]; exists {
		cfConnMu.Unlock()
		return nil
	}
	ctxID := cfNextCtxID
	cfNextCtxID++
	entry := &cfConnectionEntry{fetch: fetch}
	cfConnByID[ctxID] = entry
	cfConnPaths[clean] = ctxID
	cfConnMu.Unlock()

	pathPtr, err := windows.UTF16PtrFromString(clean)
	if err != nil {
		return err
	}
	table := []cfCallbackRegistration{
		{Type: cfCallbackTypeFetchData, Callback: cfFetchCallbackPtr},
		{Type: cfCallbackTypeCancelFetchData, Callback: cfCancelCallbackPtr},
		{Type: 0xFFFFFFFF, Callback: 0}, // CF_CALLBACK_REGISTRATION_END
	}
	var connKey int64
	proc := c.dll.NewProc("CfConnectSyncRoot")
	hr, _, _ := proc.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&table[0])),
		ctxID,
		cfConnectFlagRequireFullFile,
		uintptr(unsafe.Pointer(&connKey)),
	)
	if int32(hr) < 0 {
		cfConnMu.Lock()
		delete(cfConnByID, ctxID)
		delete(cfConnPaths, clean)
		cfConnMu.Unlock()
		return fmt.Errorf("CfConnectSyncRoot failed (HRESULT 0x%08x)", uint32(hr))
	}
	cfConnMu.Lock()
	entry.connKey = connKey
	cfConnMu.Unlock()
	return nil
}

func (c *cfapiRegistrar) DisconnectSyncRoot(localPath string) error {
	clean := filepath.Clean(localPath)
	cfConnMu.Lock()
	ctxID, ok := cfConnPaths[clean]
	var connKey int64
	if ok {
		if entry := cfConnByID[ctxID]; entry != nil {
			connKey = entry.connKey
		}
		delete(cfConnByID, ctxID)
		delete(cfConnPaths, clean)
	}
	cfConnMu.Unlock()
	if !ok || connKey == 0 || !c.Available() {
		return nil
	}
	proc := c.dll.NewProc("CfDisconnectSyncRoot")
	if proc.Find() == nil {
		_, _, _ = proc.Call(uintptr(connKey))
	}
	return nil
}

func (c *cfapiRegistrar) CreatePlaceholder(localRoot, relPath, fileIdentity string, sizeBytes int64, mtimeNs int64) error {
	if !c.SupportsOnDemand() {
		return errors.New("cfapi on-demand unavailable")
	}
	rootPtr, err := windows.UTF16PtrFromString(filepath.Clean(localRoot))
	if err != nil {
		return err
	}
	relPtr, err := windows.UTF16PtrFromString(filepath.FromSlash(relPath))
	if err != nil {
		return err
	}
	idBytes := []byte(fileIdentity)
	if len(idBytes) == 0 {
		idBytes = []byte(relPath)
	}
	// Convert Unix nanoseconds to Windows FILETIME (100ns ticks since 1601-01-01).
	const epochDiff = int64(116444736000000000)
	ft := epochDiff + mtimeNs/100
	if mtimeNs <= 0 {
		ft = epochDiff
	}
	info := cfPlaceholderCreateInfo{
		RelativeFileName:   relPtr,
		FileIdentity:       &idBytes[0],
		FileIdentityLength: uint32(len(idBytes)),
		Flags:              cfPlaceholderCreateFlagMarkSync,
	}
	info.FsMetadata.FileSize = sizeBytes
	info.FsMetadata.BasicInfo.CreationTime = ft
	info.FsMetadata.BasicInfo.LastAccessTime = ft
	info.FsMetadata.BasicInfo.LastWriteTime = ft
	info.FsMetadata.BasicInfo.ChangeTime = ft
	info.FsMetadata.BasicInfo.FileAttributes = windows.FILE_ATTRIBUTE_NORMAL

	var processed uint32
	proc := c.dll.NewProc("CfCreatePlaceholders")
	hr, _, _ := proc.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		uintptr(unsafe.Pointer(&info)),
		1,
		cfCreateFlagNone,
		uintptr(unsafe.Pointer(&processed)),
	)
	if int32(hr) < 0 {
		return errors.New("CfCreatePlaceholders failed")
	}
	return nil
}

func (c *cfapiRegistrar) HydrateFile(localPath string) error {
	if !c.SupportsOnDemand() {
		return nil
	}
	pathPtr, err := windows.UTF16PtrFromString(localPath)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(
		pathPtr,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	proc := c.dll.NewProc("CfHydratePlaceholder")
	// Offset = 0, Length = -1 (entire file)
	hr, _, _ := proc.Call(uintptr(h), 0, ^uintptr(0), cfHydrateFlagNone, 0)
	if int32(hr) < 0 {
		return fmt.Errorf("cfapi hydrate failed (HRESULT 0x%08x)", uint32(hr))
	}
	return nil
}

func (c *cfapiRegistrar) DehydrateFile(localPath string) error {
	if !c.SupportsOnDemand() {
		return errors.New("cfapi on-demand unavailable")
	}
	pathPtr, err := windows.UTF16PtrFromString(localPath)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(
		pathPtr,
		windows.FILE_WRITE_DATA|windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	proc := c.dll.NewProc("CfDehydratePlaceholder")
	// Offset = 0, Length = -1 (entire file)
	hr, _, _ := proc.Call(uintptr(h), 0, ^uintptr(0), cfDehydrateFlagNone, 0)
	if int32(hr) < 0 {
		return fmt.Errorf("cfapi dehydrate failed (HRESULT 0x%08x)", uint32(hr))
	}
	return nil
}
