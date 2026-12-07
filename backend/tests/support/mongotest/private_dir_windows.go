package mongotest

import (
	"golang.org/x/sys/windows"
	"testing"
)

// PrivateDir removes inherited group access on this test's fresh directory
// before a key, database, journal or log is created underneath it.
func PrivateDir(t testing.TB) string {
	t.Helper()
	path := t.TempDir()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal("cannot identify test owner")
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		t.Fatal("invalid test access descriptor")
	}
	acl, _, err := sd.DACL()
	if err != nil || windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil) != nil {
		t.Fatal("could not isolate fixture directory")
	}
	return path
}
