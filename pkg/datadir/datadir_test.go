package datadir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDefaultIsCwd(t *testing.T) {
	// Default (empty) resolves to the current working directory, not HOME.
	d, err := Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	cwd, _ := os.Getwd()
	if d.Root != cwd {
		t.Fatalf("default should be cwd %q, got %q", cwd, d.Root)
	}
	if !filepath.IsAbs(d.Root) {
		t.Fatal("root not absolute")
	}
}

func TestResolveHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	// --home uses HomeDefault (~/.shadowspray).
	d, err := Resolve(HomeDefault)
	if err != nil {
		t.Fatal(err)
	}
	if d.Root != filepath.Join(home, ".shadowspray") {
		t.Fatalf("got %s", d.Root)
	}
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(d.Root)
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Fatalf("dir: %v %v", st.Mode(), err)
	}
	if d.UsersFile() != filepath.Join(home, ".shadowspray", "users.json") {
		t.Fatal(d.UsersFile())
	}
	custom, _ := Resolve("~/other")
	if custom.Root != filepath.Join(home, "other") {
		t.Fatal(custom.Root)
	}
	rel, _ := Resolve("./x")
	if !filepath.IsAbs(rel.Root) {
		t.Fatal("relative path not made absolute")
	}
}
