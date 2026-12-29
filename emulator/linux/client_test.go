package linuxmem

import (
	"FactFinder/emulator"
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
)

func TestProcessMatch(t *testing.T) {
	for _, tc := range []struct {
		args string
		want bool
	}{
		{"Z:\\Games\\My Folder\\Hammerwatch.EXE\x00", true},
		{"wine64\x00D:\\Steam Library\\Hammerwatch.exe\x00", true},
		{"python3\x00proton\x00run\x00/home/game/Hammerwatch.exe", false},
		{"steam\x00Hammerwatch.exe", false},
		{"OtherHammerwatch.exe", false},
	} {
		if got := matchesProcess("Hammerwatch.exe", "wine", []byte(tc.args)); got != tc.want {
			t.Errorf("match %q = %t", tc.args, got)
		}
	}
}

func TestExecutableSignature(t *testing.T) {
	maps := parseMaps("0-100 rw-p 00000000 00:00 0 /Steam Library/Game File.exe (deleted)\n100-11000 rwxp 00000000 00:00 0\n")
	if base, err := moduleBase(maps, "game file.EXE"); err != nil || base != 0 {
		t.Fatal(base, err)
	}
	buf := make([]byte, 0x11000)
	start := 0x100 + chunkSize - 2
	copy(buf[start:], []byte{0xab, 0xcd, 0xef, 0xff})
	copy(buf, buf[start:start+4])
	got, err := scanPattern(bytes.NewReader(buf), maps, "? CD ?? FF")
	if err != nil || got != uint64(start) {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"", "? ??", "gg", "11 22 33"} {
		if _, err := scanPattern(bytes.NewReader(buf), maps, bad); err == nil {
			t.Errorf("matched %q", bad)
		}
	}
}

func TestManagedWatches(t *testing.T) {
	rp, err := emulator.NewReadPlan(strings.NewReader(`
ProcessName: Game.exe
FPS: 60
PointerSize: 4
pattern: "B8 ?? ?? ?? ?? 89 18"
offset: 1
deref: true
Watches:
  - {name: menu, type: String, offsets: [0, 8, 0], stringLength: 16}
  - {name: hp, type: F32, offsets: [0, 0x10], when: {menu: GameHUD}}
  - {name: level, type: String, offsets: [0, 0x14, 0]}
  - {name: player, type: Bool, size: 4, offsets: [0, 0x18]}
  - {name: value, type: U32, module: Game.dll, address: 0x10}
`))
	if err != nil {
		t.Fatal(err)
	}
	mem, err := os.CreateTemp(t.TempDir(), "memory")
	if err != nil {
		t.Fatal(err)
	}
	p := &process{mem: mem, pointerSize: rp.PointerSize, modules: map[string]uint64{"Game.dll": 0x200}}
	c := NewClient()
	plan := c.CompileReadPlan(rp)
	c.process = p
	defer func() { _ = c.Close() }()
	buf := make([]byte, 0x400)
	put := func(off int, v uint32) { binary.LittleEndian.PutUint32(buf[off:], v) }
	copy(buf, []byte{0xb8, 0x00, 0x01, 0, 0, 0x89, 0x18})
	put(0x100, 0x200)
	put(0x208, 0x300)
	copy(buf[0x300:], "GameHUD")
	put(0x210, math.Float32bits(0.5))
	put(0x214, 0x320)
	put(0x218, 0x1000)
	put(0x328, 3)
	copy(buf[0x32c:], []byte{'1', 0, 0x3d, 0xd8, 0x00, 0xde})
	if _, err := mem.WriteAt(buf, 0); err != nil {
		t.Fatal(err)
	}
	p.base, err = p.gameBase(rp, []MemoryMap{{0, 0x100, "rwxp", ""}})
	if err != nil || p.base != 0x100 {
		t.Fatal(p.base, err)
	}
	v, err := c.GetValues(plan)
	if err != nil || len(v) != 5 || v[0].String != "GameHUD" || v[1].Float32 != 0.5 || v[2].String != "1😀" || !v[3].Bool || v[4].Unsigned != 0x3f000000 {
		t.Fatal(v, err)
	}

	// The managed root moves. An empty string and a null reference clear old values.
	put(0x100, 0x240)
	put(0x250, math.Float32bits(1))
	put(0x254, 0x320)
	put(0x328, 0)
	if _, err := mem.WriteAt(buf, 0); err != nil {
		t.Fatal(err)
	}
	v, err = c.GetValues(plan)
	if err != nil || v[0].String != "" || v[1].Float32 != 0 || v[2].String != "" || v[3].Bool {
		t.Fatal(v, err)
	}
	if err := mem.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetValues(plan); !errors.Is(err, emulator.ErrGameNotLoaded) || c.GameConnected() {
		t.Fatal(err)
	}
}

func TestMono64(t *testing.T) {
	mem, err := os.CreateTemp(t.TempDir(), "mem")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mem.Close() }()
	if _, err := mem.WriteAt([]byte{1, 0, 0, 0, '7', 0}, 16); err != nil {
		t.Fatal(err)
	}
	p := process{mem: mem, pointerSize: 8}
	if s, err := p.readString(0, 0); err != nil || s != "7" {
		t.Fatal(s, err)
	}
}
