package emulator

import "testing"

func TestMergedWatchesStayInTheirBank(t *testing.T) {
	p := CompileReadPlan(&ReadPlan{Watches: []ReadSpec{
		{Name: "bits", Bank: WRAM, Address: 1, Type: FlagCount, SizeOverride: 2, Mask: 0x8080},
		{Name: "other", Bank: SRAM, Address: 1, Type: U8},
		{Name: "byte", Bank: WRAM, Address: 0, Type: U8},
	}}, BankOffset, nil)
	if len(p.Regions) != 2 || len(p.Buffer) != 4 {
		t.Fatalf("unexpected regions: %+v", p.Regions)
	}
	for _, r := range p.Regions {
		switch r.Bank {
		case SRAM:
			r.Buffer[0] = 7
		case WRAM:
			copy(r.Buffer, []byte{9, 0xff, 0xff})
		}
	}
	got, err := p.DecodeValues()
	if err != nil || len(got) != 3 {
		t.Fatalf("decode: %v, %v", got, err)
	}
	clear(p.Buffer)
	if got[0].Unsigned != 7 || got[1].Unsigned != 9 || got[2].FlagCount != 2 {
		t.Fatalf("bad snapshot: %+v", got)
	}
}
