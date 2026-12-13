package winint

// FileIdentity holds stable OS-level file identity (NTFS VolumeSerial + 64-bit FileIndex on Windows).
type FileIdentity struct {
	VolumeSerial uint32
	FileIndexHi  uint32
	FileIndexLo  uint32
	Valid        bool
}

func (f FileIdentity) Key() (uint32, uint32, uint32) {
	return f.VolumeSerial, f.FileIndexHi, f.FileIndexLo
}
