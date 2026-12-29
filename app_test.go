package main

import (
	"FactFinder/emulator"
	"FactFinder/processing"
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	lua "github.com/yuin/gopher-lua"
)

type sampleReader struct {
	reads int
	stop  context.CancelFunc
}

func (*sampleReader) ConnectEmulator() emulator.ConnectionStatus   { return emulator.Connected }
func (*sampleReader) EmulatorConnected() emulator.ConnectionStatus { return emulator.Connected }
func (*sampleReader) GameConnected() bool                          { return true }
func (*sampleReader) StatusMessage() string                        { return "Ready" }
func (*sampleReader) Close() error                                 { return nil }
func (*sampleReader) CompileReadPlan(*emulator.ReadPlan) *emulator.CompiledReadPlan {
	return &emulator.CompiledReadPlan{}
}
func (r *sampleReader) GetValues(*emulator.CompiledReadPlan) ([]emulator.Value, error) {
	r.reads++
	if r.reads == 13 {
		r.stop()
	}
	return []emulator.Value{{Name: "coins", Type: emulator.U8, Unsigned: 42}}, nil
}

func TestPollKeepsLuaTicksAndSkipsUnchangedRows(t *testing.T) {
	plan := &emulator.ReadPlan{ReadInterval: 5, Watches: []emulator.ReadSpec{{Name: "coins", Type: emulator.U8}}}
	script := filepath.Join(t.TempDir(), "factbuilder.lua")
	if err := os.WriteFile(script, []byte("ticks=0; state={floor=1}; function onTick() ticks=ticks+1 end"), 0600); err != nil {
		t.Fatal(err)
	}
	a := &App{processingEngine: &processing.Engine{}, readPlan: plan}
	if err := a.processingEngine.LoadFile(script, plan); err != nil {
		t.Fatal(err)
	}
	defer a.processingEngine.L.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	reader := &sampleReader{stop: cancel}
	events := map[string]int{}
	a.poll(ctx, reader, func(name string, payload any) {
		events[name]++
		if name == "emulator:values" && events[name] == 1 && payload.([][]string)[0][1] != "2a" {
			t.Error("expected hex watch")
		}
		if name != "emulator:connection" && events[name] == 2 && len(payload.([][]string)) != 0 {
			t.Error("stale rows")
		}
	})
	if reader.reads != 13 || a.processingEngine.L.GetGlobal("ticks") != lua.LNumber(12) {
		t.Fatalf("expected 12 ticks and one cancelled read, got %d reads", reader.reads)
	}
	if events["emulator:connection"] != 1 || events["emulator:values"] != 2 || events["emulator:state"] != 2 {
		t.Fatal(events)
	}
}

type timedReader struct {
	sampleReader
	starts []time.Time
}

func (r *timedReader) GetValues(*emulator.CompiledReadPlan) ([]emulator.Value, error) {
	r.starts = append(r.starts, time.Now())
	if len(r.starts) == 1 {
		// Overrun the first frame to check that later reads stay on schedule.
		time.Sleep(20 * time.Millisecond)
	}
	return []emulator.Value{{Name: "coins", Type: emulator.U8}}, nil
}

func TestFPSPollingAndProviderSwitch(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "factbuilder.lua"), []byte("function onTick() end"), 0600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		a := &App{processingEngine: &processing.Engine{}}
		load := func(timing string) {
			t.Helper()
			plan := timing + "\nPlatform: NES\nWatches: [{name: coins, type: U8, address: 0x10}]"
			if err := os.WriteFile(filepath.Join(dir, "readplan.yml"), []byte(plan), 0600); err != nil {
				t.Fatal(err)
			}
			if err := a.SetReadPlan(dir); err != nil {
				t.Fatal(err)
			}
		}
		load("FPS: 59.94")
		defer func() { a.processingEngine.L.Close() }()
		ctx, cancel := context.WithCancel(context.Background())
		defer func() { cancel(); synctest.Wait() }()
		reader := &timedReader{}
		start := time.Now()
		go a.poll(ctx, reader, func(string, any) {})
		time.Sleep(40 * time.Millisecond)
		synctest.Wait()
		load("FPS: 0.5")
		synctest.Wait()
		time.Sleep(time.Millisecond)
		load("ReadInterval: 8")
		time.Sleep(10 * time.Millisecond)
		synctest.Wait()
		want := []time.Duration{0, 20 * time.Millisecond, 33366700 * time.Nanosecond, 40 * time.Millisecond, 41 * time.Millisecond, 49 * time.Millisecond}
		if len(reader.starts) != len(want) {
			t.Fatalf("unexpected read times: %v", reader.starts)
		}
		for i, when := range reader.starts {
			if elapsed := when.Sub(start); elapsed != want[i] {
				t.Errorf("read %d at %v, want %v", i, elapsed, want[i])
			}
		}
	})
}
