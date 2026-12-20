package vm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWSL2DistroOf(t *testing.T) {
	for name, want := range map[string]string{
		"base-build":        "lee-sandbox-base-build",
		"lee-sandbox-sbx-1": "lee-sandbox-sbx-1",
		"my sandbox":        "lee-sandbox-my-sandbox",
	} {
		if got := distroOf(name); got != want {
			t.Errorf("distroOf(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestWSL2ValidateName(t *testing.T) {
	w := &WSL2{}
	for _, ok := range []string{"base-build", "lee-sandbox-sbx-65b036fc5e34b189", "a1_b.c"} {
		if err := w.ValidateName(ok); err != nil {
			t.Errorf("ValidateName(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", "-lead", "a b", "汉字", strings.Repeat("a", 65)} {
		if err := w.ValidateName(bad); err == nil {
			t.Errorf("ValidateName(%q) accepted", bad)
		}
	}
}

func TestWSL2ResolveRootfs(t *testing.T) {
	home := t.TempDir()
	w := &WSL2{home: home}
	t.Setenv("LEE_SANDBOX_ROOTFS", "")
	if _, err := w.ResolveRootfs(""); err == nil {
		t.Fatal("no image anywhere: ResolveRootfs should fail")
	}
	image := filepath.Join(home, "rootfs.tar")
	if err := os.WriteFile(image, []byte("tar"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ask := range []string{"", "default"} {
		got, err := w.ResolveRootfs(ask)
		if err != nil || got != image {
			t.Errorf("ResolveRootfs(%q) = %q, %v; want %q", ask, got, err, image)
		}
	}
	// An explicit path wins over the image under home.
	other := filepath.Join(home, "other.tar")
	_ = os.WriteFile(other, []byte("tar"), 0o600)
	if got, err := w.ResolveRootfs(other); err != nil || got != other {
		t.Errorf("ResolveRootfs(%q) = %q, %v", other, got, err)
	}
	if _, err := w.ResolveRootfs(filepath.Join(home, "missing.tar")); err == nil {
		t.Error("a path that is not a file should fail")
	}
}

func TestWSL2UnderDir(t *testing.T) {
	home := t.TempDir()
	if !underDir(home, filepath.Join(home, "lee-sandbox-x")) {
		t.Error("a folder inside home should be under it")
	}
	for _, p := range []string{home, filepath.Dir(home), home + "-other"} {
		if underDir(home, p) {
			t.Errorf("%q should not be under home", p)
		}
	}
}

func TestWSL2Unsupported(t *testing.T) {
	w := &WSL2{}
	if err := w.unsupported(Settings{}); err != nil {
		t.Errorf("empty settings refused: %v", err)
	}
	for _, s := range []Settings{{CPUs: 4}, {MemoryGiB: 8}, {DiskGiB: 20}} {
		if err := w.unsupported(s); err == nil {
			t.Errorf("settings %+v accepted", s)
		}
	}
}
