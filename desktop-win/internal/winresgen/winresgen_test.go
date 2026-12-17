package winresgen

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tc-hib/winres"
)

func TestWriteICOAndSyso(t *testing.T) {
	dir := t.TempDir()

	icoPath := filepath.Join(dir, "kanri.ico")
	if err := WriteICO(icoPath); err != nil {
		t.Fatalf("WriteICO: %v", err)
	}
	f, err := os.Open(icoPath)
	if err != nil {
		t.Fatalf("open ico: %v", err)
	}
	defer f.Close()
	if _, err := winres.LoadICO(f); err != nil {
		t.Fatalf("LoadICO roundtrip failed: %v", err)
	}

	for _, arch := range []string{"amd64", "arm64"} {
		sysoPath := filepath.Join(dir, "rsrc_windows_"+arch+".syso")
		if err := WriteSyso(SysoOptions{
			OutputPath:       sysoPath,
			Arch:             arch,
			Version:          "0.1.0-rc.19",
			FileDescription:  "Kanri Desktop",
			ProductName:      "Kanri Desktop",
			InternalName:     "kanri-desktop",
			OriginalFilename: "kanri-desktop.exe",
			IncludeIcon:      true,
		}); err != nil {
			t.Fatalf("WriteSyso(%s): %v", arch, err)
		}
		st, err := os.Stat(sysoPath)
		if err != nil || st.Size() < 1024 {
			t.Fatalf("expected non-empty syso for %s, err=%v size=%d", arch, err, st.Size())
		}
	}
}

func TestParseVersionTuple(t *testing.T) {
	got := parseVersionTuple("v0.1.0-rc.19")
	want := [4]uint16{0, 1, 0, 19}
	if got != want {
		t.Fatalf("parseVersionTuple = %v, want %v", got, want)
	}
}
