package repo

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestSetupPaths(t *testing.T) {
	base := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("AppData", base)
	case "darwin":
		t.Setenv("HOME", base)
		base = filepath.Join(base, "Library", "Application Support")
	case "linux":
		t.Setenv("XDG_CONFIG_HOME", base)
	default:
		t.Skip("no temporary config directory configured for this OS")
	}

	paths, err := SetupPaths()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "OpenSplit")
	want := Paths{AppDir: root, ProviderDir: filepath.Join(root, "Providers"), LogDir: filepath.Join(root, "logs")}
	if *paths != want {
		t.Fatalf("got %+v, want %+v", *paths, want)
	}
	for _, dir := range []string{paths.ProviderDir, paths.LogDir} {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Errorf("expected directory %q, stat error %v", dir, err)
		}
	}
}

func TestScanReadPlansMixedLayouts(t *testing.T) {
	root := t.TempDir()
	want := []Provider{
		{filepath.Join(root, "BattleToads All Stages"), "Flat"},
		{filepath.Join(root, "Final Fantasy 6 Randomizer", "Ultros League"), "Two levels"},
		{filepath.Join(root, "Super Metroid", "SNES", "100%"), "First category"},
		{filepath.Join(root, "Super Metroid", "SNES", "Any%"), "Second category"},
	}
	for _, p := range want {
		if err := os.MkdirAll(p.FilePath, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.FilePath, "readplan.yml"), []byte("Name: "+p.Name), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.FilePath, "factbuilder.lua"), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	// An incomplete parent should neither appear nor hide valid children.
	if err := os.WriteFile(filepath.Join(root, "Super Metroid", "readplan.yml"), []byte("Name: Incomplete"), 0644); err != nil {
		t.Fatal(err)
	}
	got, err := ScanReadPlans(root)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
