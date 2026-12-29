package nwa

import (
	"FactFinder/emulator"
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestNWAReadAndReconnect(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	host, port, _ := net.SplitHostPort(l.Addr().String())
	c := NewClient(host, port)
	defer func() { _ = c.Close() }()
	done := make(chan error, 1)
	go func() {
		serve := func(first bool) error {
			conn, err := l.Accept()
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				return err
			}
			in := bufio.NewReader(conn)
			exchange := func(want, reply string) error {
				line, err := in.ReadString('\n')
				if err != nil {
					return err
				}
				if line != want+"\n" {
					return fmt.Errorf("got %q, want %q", line, want)
				}
				_, err = conn.Write([]byte(reply))
				return err
			}
			if err := exchange("EMULATOR_INFO 0", "\nname: Mock\nversion: 1\n\n"); err != nil {
				return err
			}
			if first {
				if err := exchange("CORE_READ WRAM;$AB;2", "\nerror: not_allowed\nreason: no game\n\n"); err != nil {
					return err
				}
				return exchange("CORE_READ WRAM;$AB;2", "\x00\xff\xff\xff\xff")
			}
			if err := exchange("CORE_READ WRAM;$AB;2", "\x00\x00\x00"); err != nil {
				return err
			}
			if _, err := conn.Write([]byte{0, 2, 0x34, 0x12}); err != nil {
				return err
			}
			return exchange("CORE_READ SRAM;$AB;1", "\x00\x00\x00\x00\x01\x42")
		}
		if err := serve(true); err != nil {
			done <- err
			return
		}
		done <- serve(false)
	}()
	p := c.CompileReadPlan(&emulator.ReadPlan{Watches: []emulator.ReadSpec{{Bank: emulator.WRAM, Address: 0xab, Type: emulator.U16}}})
	if c.ConnectEmulator() != emulator.Connected || !strings.Contains(c.StatusMessage(), "Mock") {
		t.Fatal(c.StatusMessage())
	}
	if _, err := c.GetValues(p); err == nil || !strings.Contains(err.Error(), "no game") || c.EmulatorConnected() != emulator.Connected || c.GameConnected() {
		t.Fatalf("protocol error: %v", err)
	}
	if _, err := c.GetValues(p); err == nil || c.EmulatorConnected() != emulator.Disconnected {
		t.Fatalf("bad length: %v", err)
	}
	if c.ConnectEmulator() != emulator.Connected {
		t.Fatal(c.StatusMessage())
	}
	v, err := c.GetValues(p)
	if err != nil || len(v) != 1 || v[0].Unsigned != 0x1234 || !c.GameConnected() {
		t.Fatalf("reconnect: %v %v", v, err)
	}
	p = c.CompileReadPlan(&emulator.ReadPlan{Watches: []emulator.ReadSpec{{Bank: emulator.SRAM, Address: 0xab, Type: emulator.U8}}})
	v, err = c.GetValues(p)
	if err != nil || len(v) != 1 || v[0].Unsigned != 0x42 {
		t.Fatalf("changed plan: %v %v", v, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
