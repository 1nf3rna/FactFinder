package retroarch

import (
	"FactFinder/emulator"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestRetroArchUDP(t *testing.T) {
	srv, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()
	if err := srv.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(srv.LocalAddr().String())
	c := NewClient("localhost", port)
	defer func() { _ = c.Close() }()
	done := make(chan error, 1)
	go func() {
		for _, step := range []struct {
			cmd     string
			replies []string
		}{
			{"VERSION", []string{"1.22.2\n"}},
			{"READ_CORE_MEMORY 7E0000 1024", []string{"READ_CORE_MEMORY 7e0000 -1 no descriptor for address\n"}},
			{"READ_CORE_MEMORY 7E0000 1024", []string{"READ_CORE_MEMORY 1234 FF\n", "READ_CORE_MEMORY 7e0000" + strings.Repeat(" AB", 1024) + "\n"}},
			{"READ_CORE_MEMORY 7E0400 1", []string{"READ_CORE_MEMORY 7e0400 12\n"}},
			{"READ_CORE_MEMORY 7E0000 1024", []string{"READ_CORE_MEMORY 7e0000 00\n"}},
			{"VERSION", []string{"1.22.2\n"}},
		} {
			buf := make([]byte, 128)
			n, a, err := srv.ReadFrom(buf)
			if err != nil || string(buf[:n]) != step.cmd {
				done <- fmt.Errorf("expected %s got %q: %v", step.cmd, buf[:n], err)
				return
			}
			for _, s := range step.replies {
				if _, err := srv.WriteTo([]byte(s), a); err != nil {
					done <- err
					return
				}
			}
		}
		done <- nil
	}()
	plan := &emulator.ReadPlan{Platform: "SNES"}
	for i := 0; i < 1024; i += 16 {
		plan.Watches = append(plan.Watches, emulator.ReadSpec{Bank: emulator.WRAM, Address: emulator.HexInt(i), Type: emulator.U8})
	}
	plan.Watches = append(plan.Watches, emulator.ReadSpec{Bank: emulator.WRAM, Address: 1023, Type: emulator.U16})
	p := c.CompileReadPlan(plan)
	if c.ConnectEmulator() != emulator.Connected {
		t.Fatal(c.StatusMessage())
	}
	if _, err := c.GetValues(p); !errors.Is(err, emulator.ErrGameNotLoaded) || c.EmulatorConnected() != emulator.Connected || c.GameConnected() {
		t.Fatalf("missing game: %v", err)
	}
	v, err := c.GetValues(p)
	if err != nil || len(v) != 65 || v[64].Unsigned != 0x12ab || !c.GameConnected() {
		t.Fatalf("split watch: %v %v", v, err)
	}
	if v, err := c.GetValues(p); err == nil || v != nil || c.EmulatorConnected() != emulator.Disconnected || c.GameConnected() {
		t.Fatalf("short reply: %v %v", v, err)
	}
	if c.ConnectEmulator() != emulator.Connected {
		t.Fatal(c.StatusMessage())
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRejectMalformedDatagrams(t *testing.T) {
	for _, msg := range []string{"", "VERSION 0 01", "READ_CORE_MEMORY xyz 01", "READ_CORE_MEMORY 0 12ff", "READ_CORE_MEMORY 0 01 02", "READ_CORE_MEMORY 0 2", "READ_CORE_MEMORY 0 zz"} {
		if decodeRetroArchReadCoreMemoryBytes([]byte(msg), make([]byte, 1), 0) == nil {
			t.Errorf("accepted %q", msg)
		}
	}
}
