package qusb2snes

import (
	"FactFinder/emulator"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestDeviceDiscoveryAndBatchedReads(t *testing.T) {
	var connections atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = ws.Close() }()
		if err := ws.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Error(err)
			return
		}
		attempt := connections.Add(1)
		reads := 0
		for {
			var q USB2SnesQuery
			if err := ws.ReadJSON(&q); err != nil {
				return
			}
			var writeErr error
			switch q.Opcode {
			case "Name":
			case "DeviceList":
				devices := []string{}
				if attempt > 1 {
					devices = []string{"Device A", "Device B"}
				}
				writeErr = ws.WriteJSON(USB2SnesResult{Results: devices})
			case "Attach":
				if !slices.Equal(q.Operands, []string{"Device A"}) {
					t.Errorf("attach: %v", q)
				}
			case "Info":
				writeErr = ws.WriteJSON(USB2SnesResult{Results: []string{"v1", "test", "game"}})
			case "GetAddress":
				if q.Space != "SNES" || !slices.Equal(q.Operands, []string{"E000AB", "1", "F50001", "2"}) {
					t.Errorf("wrong batch: %v", q)
					return
				}
				reads++
				if attempt == 3 {
					continue
				} // simulate a stalled device
				if reads == 1 {
					writeErr = ws.WriteMessage(websocket.BinaryMessage, []byte{42, 0xcd})
					if writeErr == nil {
						writeErr = ws.WriteMessage(websocket.BinaryMessage, []byte{0xab})
					}
				} else {
					writeErr = ws.WriteMessage(websocket.TextMessage, []byte("err"))
				}
			default:
				t.Errorf("unexpected command %q", q.Opcode)
				return
			}
			if writeErr != nil {
				t.Errorf("reply to %s: %v", q.Opcode, writeErr)
				return
			}
		}
	}))
	defer srv.Close()
	host, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	c := NewClient(host, port)
	defer func() { _ = c.Close() }()
	p := c.CompileReadPlan(&emulator.ReadPlan{Platform: "SNES", Watches: []emulator.ReadSpec{
		{Bank: emulator.WRAM, Address: 1, Type: emulator.U16},
		{Bank: emulator.SRAM, Address: 0xab, Type: emulator.U8},
	}})
	if c.ConnectEmulator() != emulator.Disconnected || c.conn != nil || !strings.Contains(c.StatusMessage(), "device") {
		t.Fatal(c.StatusMessage())
	}
	if c.ConnectEmulator() != emulator.Connected || !strings.Contains(c.StatusMessage(), "Device A") {
		t.Fatal(c.StatusMessage())
	}
	got, err := c.GetValues(p)
	if err != nil || len(got) != 2 || got[0].Unsigned != 42 || got[1].Unsigned != 0xabcd || !c.GameConnected() {
		t.Fatalf("bad batch: %v %v", got, err)
	}
	if v, err := c.GetValues(p); err == nil || v != nil || c.conn != nil || c.GameConnected() {
		t.Fatalf("text reply accepted: %v %v", v, err)
	}
	if c.ConnectEmulator() != emulator.Connected {
		t.Fatal(c.StatusMessage())
	}
	start := time.Now()
	if _, err := c.GetValues(p); err == nil || c.conn != nil || time.Since(start) > 2*time.Second {
		t.Fatalf("stalled read: %v", err)
	}
}
