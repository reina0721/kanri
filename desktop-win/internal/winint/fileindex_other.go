//go:build !windows

package winint

func GetFileIdentity(_ string) FileIdentity {
	return FileIdentity{}
}
