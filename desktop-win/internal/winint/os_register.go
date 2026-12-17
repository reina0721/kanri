package winint

// Canonical Windows application identifiers used across installer, registry, shortcuts, and Toast notifications.
const (
	AppUserModelID       = "Kanri.Desktop"
	URIProtocolScheme    = "kanri"
	ExplorerNavPaneCLSID = "{6B616E72-6957-494E-9153-796E63526F10}"
	UninstallRegKeyName  = "KanriDesktop"
)

// OSIntegrationStatus reports the live Windows installation and registry binding state.
type OSIntegrationStatus struct {
	Supported              bool   `json:"supported"`
	Installed              bool   `json:"installed"`
	InstallDir             string `json:"installDir,omitempty"`
	InstallScope           string `json:"installScope,omitempty"` // "user" | "machine" | "portable"
	ExecutablePath         string `json:"executablePath,omitempty"`
	ProtocolRegistered     bool   `json:"protocolRegistered"`
	AppPathsRegistered     bool   `json:"appPathsRegistered"`
	ExplorerMenuRegistered bool   `json:"explorerMenuRegistered"`
	NavPaneRegistered      bool   `json:"navPaneRegistered"`
	AutoStartRegistered    bool   `json:"autoStartRegistered"`
	PreconfiguredServerURL string `json:"preconfiguredServerUrl,omitempty"`
	WorkspaceRoot          string `json:"workspaceRoot,omitempty"`
}

// PostInstallOptions controls the OS registration steps performed by --post-install or Settings -> Repair.
type PostInstallOptions struct {
	ExePath            string
	InstallDir         string
	Version            string
	InstallScope       string // "user" | "machine"
	Locale             string
	ServerURL          string
	WorkspaceRoot      string
	EnableAutoStart    bool
	EnableExplorer     bool
	EnableNavPane      bool
	CreateStartMenu    bool
	CreateDesktopLnk   bool
	WriteUninstallMeta bool
}

// PreUninstallOptions controls cleanup performed by --pre-uninstall.
type PreUninstallOptions struct {
	WipeUserData bool
	DataDir      string
}
