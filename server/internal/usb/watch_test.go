package usb

import (
	"errors"
	"testing"
)

func TestWatcherSignalsChangesOnly(t *testing.T) {
	ports := []Port{{Path: "/dev/cu.usbmodem101", VID: 0x303A, PID: 0x1001}}
	var err error
	calls := 0
	w := &Watcher{
		List:     func() ([]Port, error) { return ports, err },
		OnChange: func() { calls++ },
	}
	if _, _, at := w.Ports(); !at.IsZero() {
		t.Fatal("relevé avant Refresh")
	}
	w.Refresh()
	w.Refresh() // même liste : pas de signal
	if calls != 1 {
		t.Fatalf("OnChange appelée %d fois, attendu 1", calls)
	}
	got, gotErr, at := w.Ports()
	if len(got) != 1 || gotErr != nil || at.IsZero() {
		t.Fatalf("Ports = %v, %v, %v", got, gotErr, at)
	}
	ports = nil
	w.Refresh()
	err = errors.New("ioreg : absent")
	w.Refresh()
	w.Refresh()
	if calls != 3 {
		t.Fatalf("OnChange appelée %d fois, attendu 3", calls)
	}
	if _, gotErr, _ := w.Ports(); gotErr == nil {
		t.Fatal("erreur perdue")
	}
}
