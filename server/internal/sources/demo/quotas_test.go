package demo

import (
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
)

func TestQuotasGoThroughLevels(t *testing.T) {
	var got []core.Quota
	s := &Source{Quotas: func(q core.Quota) { got = append(got, q) }}
	levels := map[display.Level]bool{}
	now := time.Now()
	for i := range quotaSteps {
		got = nil
		s.quotas(i)
		if len(got) != 2 || !got[0].Test || !got[1].Test {
			t.Fatalf("pas %d : %+v", i, got)
		}
		if d := got[0].NextAt.Sub(got[0].MeasuredAt); d != 10*time.Minute {
			t.Errorf("Claude : prochaine mesure dans %s", d)
		}
		if d := got[1].NextAt.Sub(got[1].MeasuredAt); d != 2*time.Minute {
			t.Errorf("Copilot : prochaine mesure dans %s", d)
		}
		levels[display.WindowLevel(got[0].Windows[1], false, now)] = true
	}
	for _, lv := range []display.Level{display.Normal, display.Warning, display.Critical} {
		if !levels[lv] {
			t.Errorf("niveau %s jamais atteint", lv)
		}
	}
}
