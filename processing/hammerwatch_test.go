package processing

import (
	"FactFinder/emulator"
	"os"
	"path/filepath"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// Use the actual provider when the separate providers repository is available.
// Capture commands locally so replaying a run never drives a real timer.
func TestHammerwatch(t *testing.T) {
	dir := os.Getenv("HAMMERWATCH_PROVIDER")
	if dir == "" {
		t.Skip("set HAMMERWATCH_PROVIDER to the PC/Any% (Proton) directory")
	}
	f, err := os.Open(filepath.Join(dir, "readplan.yml"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	plan, err := emulator.NewReadPlan(f)
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{}
	if err := e.LoadFile(filepath.Join(dir, "factbuilder.lua"), plan); err != nil {
		t.Fatal(err)
	}
	defer e.L.Close()
	commands := ""
	for _, name := range []string{"split", "reset"} {
		e.L.SetGlobal(name, e.L.NewFunction(func(*lua.LState) int { commands += name; return 0 }))
	}
	var deaths int64
	var locks [3]string
	sample := func(level string, hp int64, visible bool, boss float32, header, want string) {
		t.Helper()
		values := make([]emulator.Value, len(plan.Watches))
		for i, w := range plan.Watches {
			v := emulator.Value{Name: w.Name, Type: w.Type}
			switch w.Name {
			case "player1":
				v.Bool = level != ""
			case "currentLevel":
				v.String = level
			case "playerHP":
				v.Signed = hp
			case "playerDeaths":
				v.Signed = deaths
			case "bossLock1":
				v.String = locks[0]
			case "bossLock2":
				v.String = locks[1]
			case "bossLock3":
				v.String = locks[2]
			case "bossHP":
				v.Float32 = boss
			case "showBossHP":
				v.Bool = visible
			case "endMenuHeader":
				v.String = header
			}
			values[i] = v
		}
		for i := 0; i < 2; i++ {
			if err := e.ProcessValues(values); err != nil {
				t.Fatal(err)
			}
		}
		if got := e.L.GetField(e.L.GetGlobal("state"), "playerDeaths"); got != lua.LNumber(deaths) {
			t.Fatalf("playerDeaths = %v, want %d", got, deaths)
		}
		if commands != want {
			t.Fatalf("level %q got %q, want %q", level, commands, want)
		}
		commands = ""
	}
	sample("", 0, false, 0, "", "")
	sample("1", 75, false, 0, "", "split")
	sample("3", 75, false, 0, "", "split")
	deaths++
	sample("3", 0, false, 0, "", "split")
	sample("11", 75, false, 0, "", "")
	sample("boss_4", 75, true, 1, "", "split")
	sample("boss_4", 75, false, 0, "", "")
	sample("boss_4", 75, true, 0, "", "split")
	sample("boss_4", 75, false, 0, "e.win-congrats", "split")
	deaths = 0
	sample("", 0, false, 0, "", "reset")
	// The door indicators can mirror a seal from another floor. A loaded
	// open seal is a baseline, and each new opening should split once.
	const locked = "1=deactivate"
	const open = "1=activate"
	locks = [3]string{locked, locked, open}
	sample("3", 75, false, 0, "", "split") // start only
	locks[0] = "1=activate, 2=activate"
	sample("3", 75, false, 0, "", "split")
	locks[1] = ""
	sample("3", 75, false, 0, "", "")
	locks[1] = open
	sample("3", 75, false, 0, "", "split")
	locks = [3]string{locked, "", ""}
	sample("1", 75, false, 0, "", "")
	locks[0] = open
	sample("1", 75, false, 0, "", "") // already credited in Act 1

	locks = [3]string{locked, locked, locked}
	sample("4", 75, false, 0, "", "")
	locks = [3]string{open, open, open}
	sample("4", 75, false, 0, "", "splitsplitsplit")
	sample("", 0, false, 0, "", "reset")
	locks = [3]string{locked, "", ""}
	sample("1", 75, false, 0, "", "split")
	locks[0] = open
	sample("1", 75, false, 0, "", "split") // new run
	sample("", 0, false, 0, "", "reset")

	// Set inventory and world states without creating any timer transitions.
	if err := e.L.DoString(`
		money, vendorCoins, currentPotion = 123, 5, 2
		bronzeKeys, silverKeys, goldKeys = 1, 2, 3
		usesSharedLives, sharedLives, personalLives = true, 4, 1
		classUpgradeCount, classUpgrades = 2, "sword, armor"
		floorSwitches = "12=pressed, 13=raised, 14=activate"
		wallSwitches = "42=activate"
		bossLock1, bossLock2, bossLock3 = "1=activate", "2=activate", "3=deactivate"
		bossDoorButton = "4=disabled"
		onTick()
		assert(state.money == 123 and state.vendorCoins == 5 and state.currentPotion == "Rejuvenation")
		assert(state.bronzeKeys == 1 and state.silverKeys == 2 and state.goldKeys == 3)
		assert(state.lives == 4 and state.classUpgradeCount == 2 and state.classUpgrades == "sword, armor")
		assert(state.floorSwitches == 2 and state.floorSwitchTotal == 3 and state.wallSwitches == 1)
		assert(state.bossDoorLocked == true and state.bossLock3 == "Locked")
		usesSharedLives, bossDoorButton, bossLock3 = false, "4=raised", "3=activate"
		onTick()
		assert(state.lives == 1 and state.bossDoorLocked == false)
		infiniteLives, bossDoorButton = true, ""
		onTick()
		assert(state.lives == "Infinite" and state.bossDoorLocked == false)
		bossLock1, bossLock2, bossLock3 = "", "", ""
		onTick()
		assert(state.bossDoorLocked == "Unknown")
	`); err != nil {
		t.Fatal(err)
	}
	if commands != "" {
		t.Fatalf("watch update sent %s", commands)
	}

}
