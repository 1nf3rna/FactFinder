package emulator

import (
	"strings"
	"testing"
	"time"
)

func TestReadPlanTiming(t *testing.T) {
	for _, tc := range []struct {
		setting string
		want    time.Duration
	}{
		{"ReadInterval: 8", 8 * time.Millisecond},
		{"FPS: 60", 16666667 * time.Nanosecond},
		{"FPS: 59.94", 16683350 * time.Nanosecond},
		{"FPS: 120", 8333333 * time.Nanosecond},
		{"FPS: 0.5", 2 * time.Second},
	} {
		t.Run(tc.setting, func(t *testing.T) {
			p, err := NewReadPlan(strings.NewReader(tc.setting))
			if err != nil {
				t.Fatal(err)
			}
			if got := p.PollInterval(); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReadPlanRejectsInvalidTiming(t *testing.T) {
	for _, setting := range []string{
		"Name: noTiming", "FPS: 60\nReadInterval: 8",
		"ReadInterval: 0", "ReadInterval: -1", "ReadInterval: 9223372036855",
		"FPS: 0", "FPS: -60", "FPS: .nan", "FPS: .inf", "FPS: 1e-20", "FPS: 1000000001",
	} {
		if _, err := NewReadPlan(strings.NewReader(setting)); err == nil {
			t.Errorf("accepted %q", setting)
		}
	}
}
