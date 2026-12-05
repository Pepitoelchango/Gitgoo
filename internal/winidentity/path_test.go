package winidentity

import (
	"errors"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestOrdinaryDriveAbsolute(t *testing.T) {
	for _, path := range []string{`c:\Users\repo space ñ\.git`, `C:/Users/repo space ñ/.git`} {
		root, parts, e := parsePath(path)
		if e != nil || root != `C:\` || !reflect.DeepEqual(parts, []string{"Users", "repo space ñ", ".git"}) {
			t.Fatalf("unexpected result %q %+v %v", root, parts, e)
		}
	}
}

func TestRejectAmbiguousWindowsPaths(t *testing.T) {
	for name, path := range map[string]string{
		"relative": `repo\file`, "drive_relative": `C:repo`, "root": `C:\`, "root_relative": `\repo`,
		"unc": `\\server\share\repo`, "extended": `\\?\C:\repo`, "device": `\\.\C:\repo`,
		"traversal": `C:\repo\..\other`, "dot": `C:\repo\.\file`, "empty_segment": `C:\repo\\file`,
		"trailing_separator": `C:\repo\`, "ads": `C:\repo:file`, "trailing_space": `C:\repo `, "trailing_dot": `C:\repo.`,
		"nul": "C:\\repo\x00", "control": "C:\\repo\n", "invalid_utf8": "C:\\\xff", "wildcard": `C:\repo\*`,
		"pipe": `C:\repo\a|b`, "quote": `C:\repo\a"b`, "reserved": `C:\repo\nul.txt`, "reserved_space": `C:\repo\AUX .txt`,
		"superscript": `C:\repo\COM².txt`, "printer": `C:\repo\LPT9`, "console": `C:\repo\CONIN$`,
		"long": `C:\` + strings.Repeat("x", 260), "long_utf16": `C:\` + strings.Repeat("\U0001f600", 130),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, e := parsePath(path); !errors.Is(e, ErrPath) {
				t.Fatalf("accepted %q", path)
			}
		})
	}
}

func TestNativeProbe(t *testing.T) {
	r, e := Run()
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		if !errors.Is(e, ErrPlatform) {
			t.Fatal("native result claimed on unsupported platform")
		}
		return
	}
	if e != nil || !r.SameDirectory || !r.SeparateDirectories || !r.MissingRejected || !r.RegularFileRejected {
		t.Fatalf("native disposable identity probe failed: %v %+v", e, r)
	}
}
