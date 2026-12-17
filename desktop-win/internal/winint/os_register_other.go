//go:build !windows

package winint

func SetCurrentProcessAppUserModelID()                                       {}
func SetHelloParentHWND(_ uintptr)                                           {}
func PreconfiguredServerURL() string                                         { return "" }
func DefaultWorkspaceRoot() string                                           { return "" }
func InspectOSIntegration(_ string) OSIntegrationStatus                      { return OSIntegrationStatus{Supported: false, InstallScope: "portable"} }
func RegisterURIProtocol(_ string) error                                     { return nil }
func UnregisterURIProtocol() error                                           { return nil }
func RegisterAppPaths(_ string) error                                        { return nil }
func UnregisterAppPaths() error                                              { return nil }
func RegisterExplorerNavPane(_, _, _ string) error                           { return nil }
func UnregisterExplorerNavPane() error                                       { return nil }
func WriteInstallRegistry(_, _, _, _, _ string, _ bool) error                { return nil }
func CreateShortcutWithAUMID(_, _, _, _, _, _ string) error                  { return nil }
func PostInstall(_ PostInstallOptions) error                                 { return nil }
func PreUninstall(_ PreUninstallOptions) error                               { return nil }
