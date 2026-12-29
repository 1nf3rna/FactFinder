package linuxmem

import (
	"FactFinder/emulator"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
)

func TestReadChildProcess(t *testing.T) {
	// Model Wine's argv[0] with a real child and the ELF header as known data.
	name := fmt.Sprintf("Game-%d.exe", os.Getpid())
	child := exec.Command("/bin/sleep", "10")
	child.Args[0] = "Z:\\Steam Library\\" + name
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := child.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Error(err)
		}
		// Killing the child normally makes Wait return an ExitError.
		var exitErr *exec.ExitError
		if err := child.Wait(); err != nil && !errors.As(err, &exitErr) {
			t.Error(err)
		}
	}()

	c := NewClient()
	defer func() { _ = c.Close() }()
	plan := c.CompileReadPlan(&emulator.ReadPlan{
		ProcessName: name,
		Watches: []emulator.ReadSpec{
			{Name: "elf", Module: "sleep", Bank: emulator.ProcessMemory, Type: emulator.U32},
		},
	})
	if c.ConnectEmulator() != emulator.Connected {
		t.Fatal(c.StatusMessage())
	}
	v, err := c.GetValues(plan)
	if err != nil || len(v) != 1 || v[0].Unsigned != 0x464c457f {
		t.Fatal(v, err)
	}
	c.SetReadPlan(nil)
	if c.GameConnected() {
		t.Fatal("old process still connected after plan change")
	}
}
