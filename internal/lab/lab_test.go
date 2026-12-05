package lab

import (
	"os"
	"runtime"
	"testing"
)

func TestSyntheticCheckpoint(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Linux lab only")
	}
	if _, e := Run(); e != nil {
		t.Fatal(e)
	}
}
func TestInheritedGitEnvironmentIgnored(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Linux lab only")
	}
	d := t.TempDir()
	t.Setenv("GIT_DIR", d)
	t.Setenv("GIT_INDEX_FILE", d+"/unexpected-index")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.hooksPath")
	t.Setenv("GIT_CONFIG_VALUE_0", d)
	if _, e := Run(); e != nil {
		t.Fatal(e)
	}
	files, e := os.ReadDir(d)
	if e != nil || len(files) != 0 {
		t.Fatal("external fixture touched")
	}
}
