package linuxmem

import (
	"FactFinder/emulator"
	"encoding/binary"
	"os"
	"testing"
)

func TestMonoCollections(t *testing.T) {
	mem, err := os.CreateTemp(t.TempDir(), "mono")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mem.Close() }()
	p := process{mem: mem, pointerSize: 4}
	buf := make([]byte, 4096)
	put := func(addr int, value uint32) { binary.LittleEndian.PutUint32(buf[addr:], value) }
	str := func(addr int, value string) {
		put(addr+8, uint32(len(value)))
		for i, b := range []byte(value) {
			buf[addr+12+i*2] = b
		}
	}
	write := func() {
		if _, err := mem.WriteAt(buf, 0); err != nil {
			t.Fatal(err)
		}
	}

	// Inline upgrade IDs. The third slot is allocated but outside List.Count.
	put(0x108, 0x140)
	put(0x110, 2)
	put(0x14c, 3)
	put(0x158, 0x200)
	put(0x178, 0x240)
	put(0x198, 0x280)
	str(0x200, "armor_1")
	str(0x240, "sword_2")
	str(0x280, "stale")
	write()
	l := emulator.MonoList{Stride: 32, Field: 8}
	if got, err := p.readMonoList(0x100, l); err != nil || got != "armor_1, sword_2" {
		t.Fatal(got, err)
	}
	put(0x110, 4)
	write()
	if _, err := p.readMonoList(0x100, l); err == nil {
		t.Fatal("accepted count above capacity")
	}

	// A branch, a duplicate leaf reference, and a cycle.
	class := func(obj, vt int, name string) {
		put(obj, uint32(vt))
		put(vt, uint32(vt+8))
		put(vt+8+0x2c, uint32(vt+0x40))
		copy(buf[vt+0x40:], name)
	}
	class(0x300, 0x800, "Branch")
	class(0x400, 0x900, "Leaf")
	class(0x500, 0xa00, "Switch")
	put(0x324, 0x340)
	put(0x34c, 3)
	put(0x350, 0x400)
	put(0x354, 0x400)
	put(0x358, 0x300)
	put(0x424, 0x440)
	put(0x448, 0x480)
	put(0x450, 1)
	put(0x48c, 1)
	put(0x490, 0x500)
	put(0x50c, 0x540)
	put(0x548, 0x580)
	str(0x580, "floor")
	put(0x514, 42)
	put(0x528, 0x600)
	str(0x600, "raised")
	str(0x640, "pressed")
	tree := emulator.MonoTree{ClassName: 0x2c, Branch: "Branch", Leaf: "Leaf", Object: "Switch", Children: 0x24, Items: 0x24, Producer: 12, Name: 8, ID: 20, State: 40}
	check := func(name, want string) {
		t.Helper()
		write()
		got, err := p.readMonoTree(0x300, tree, []string{name})
		if err != nil || got != want {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
	check("wall", "")
	check("floor", "42=raised")
	put(0x528, 0x640)
	check("floor", "42=pressed")
	put(0x514, 99)
	check("floor", "")
	check("floor", "99=pressed")
}
