package scenario

import (
	"strings"
	"testing"
	"time"
)

func newPlayer() (*Player, *strings.Builder, *strings.Builder, *[]time.Duration) {
	var port, console strings.Builder
	var slept []time.Duration
	return &Player{
		Port:      &port,
		Console:   &console,
		ShotPause: 4 * time.Second,
		Sleep:     func(d time.Duration) { slept = append(slept, d) },
	}, &port, &console, &slept
}

func TestPlaysAScenario(t *testing.T) {
	p, port, console, slept := newPlayer()
	err := p.Play(strings.NewReader(`// commentaire
{"quota":{"provider":"claude","five_hour":{"used":0.4}}}

@wait 200
  {}
@shot .pio/captures/x.bmp
@touch 240 240
@swipe left
@inconnue
`))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\"quota\":{\"provider\":\"claude\",\"five_hour\":{\"used\":0.4}}}\n{}\n"
	if port.String() != want {
		t.Errorf("envoyé :\n%q\nattendu :\n%q", port.String(), want)
	}
	if len(*slept) != 2 || (*slept)[0] != 200*time.Millisecond || (*slept)[1] != 4*time.Second {
		t.Errorf("pauses %v, attendu [200ms 4s]", *slept)
	}
	for _, part := range []string{"> {}", "regarder l'écran : .pio/captures/x.bmp", "@touch ignoré", "@swipe ignoré", "commande inconnue : @inconnue"} {
		if !strings.Contains(console.String(), part) {
			t.Errorf("console sans %q :\n%s", part, console.String())
		}
	}
}

func TestQuitStops(t *testing.T) {
	p, port, _, _ := newPlayer()
	if err := p.Play(strings.NewReader("{}\n@quit\n{\"jamais\":1}\n")); err != nil {
		t.Fatal(err)
	}
	if port.String() != "{}\n" {
		t.Errorf("après @quit, rien ne doit partir : %q", port.String())
	}
}

func TestInvalidWaitIsIgnored(t *testing.T) {
	p, _, console, slept := newPlayer()
	if more, err := p.RunLine("@wait demain"); !more || err != nil {
		t.Fatalf("more=%v err=%v", more, err)
	}
	if len(*slept) != 0 || !strings.Contains(console.String(), "@wait invalide") {
		t.Errorf("pauses %v, console %q", *slept, console.String())
	}
}

func TestStopInterruptsBeforeNextLine(t *testing.T) {
	p, port, _, _ := newPlayer()
	stop := make(chan struct{})
	p.Stop = stop
	p.Sleep = func(time.Duration) { close(stop) } // Ctrl-C pendant la pause
	if err := p.Play(strings.NewReader("{}\n@wait 1000\n{\"jamais\":1}\n")); err != nil {
		t.Fatal(err)
	}
	if port.String() != "{}\n" {
		t.Errorf("après l'arrêt, rien ne doit partir : %q", port.String())
	}
}
