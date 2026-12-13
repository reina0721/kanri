//go:build !windows

package winint

type noopRegistrar struct{}

func NewCloudFilesRegistrar() SyncRootRegistrar                   { return noopRegistrar{} }
func (noopRegistrar) Available() bool                             { return false }
func (noopRegistrar) RegisterRoot(_, _, _ string) error           { return nil }
func (noopRegistrar) UnregisterRoot(_ string) error               { return nil }
func (noopRegistrar) SetInSync(_ string, _ bool) error            { return nil }

func SetAutoStart(_ bool, _ string) error                         { return nil }
func InstallExplorerContextMenu(_, _ string) error                { return nil }
func UninstallExplorerContextMenu() error                         { return nil }
func OpenURL(_ string) error                                      { return nil }
func OpenFolder(_ string) error                                   { return nil }
func CopyToClipboard(_ string) error                              { return nil }
func OSVersionString() string                                     { return "Non-Windows" }
func DetectSystemLocale() string                                  { return "en" }
func QueryServiceStatus() ServiceStatus                           { return ServiceStatus{Supported: false, State: "unsupported"} }
func InstallService(_, _ string) error                            { return nil }
func UninstallService() error                                     { return nil }
func StartService() error                                         { return nil }
func StopService() error                                          { return nil }
func IsRunningAsService() bool                                    { return false }
