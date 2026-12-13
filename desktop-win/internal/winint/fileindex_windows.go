//go:build windows

package winint

import (
	"golang.org/x/sys/windows"
)

// GetFileIdentity inspects a file or directory handle via GetFileInformationByHandle
// to obtain its NTFS VolumeSerialNumber + FileIndexHigh + FileIndexLow.
func GetFileIdentity(path string) FileIdentity {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return FileIdentity{}
	}
	// FILE_FLAG_BACKUP_SEMANTICS allows opening directory handles as well as regular files.
	h, err := windows.CreateFile(
		ptr,
		0, // metadata-only access; does not conflict with Office/Word read/write locks
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return FileIdentity{}
	}
	defer windows.CloseHandle(h)

	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return FileIdentity{}
	}
	if info.VolumeSerialNumber == 0 && info.FileIndexHigh == 0 && info.FileIndexLow == 0 {
		return FileIdentity{}
	}
	return FileIdentity{
		VolumeSerial: info.VolumeSerialNumber,
		FileIndexHi:  info.FileIndexHigh,
		FileIndexLo:  info.FileIndexLow,
		Valid:        true,
	}
}
