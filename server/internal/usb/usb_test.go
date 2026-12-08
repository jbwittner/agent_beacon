package usb

import (
	"os"
	"reflect"
	"runtime"
	"testing"
)

// testdata/ioreg.txt : le rond branché directement, un pont WCH derrière un
// hub (et répété comme racine, ce que fait `ioreg -r`), un appareil sans port.
func TestParse(t *testing.T) {
	f, err := os.Open("testdata/ioreg.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ports, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	want := []Port{
		{Path: "/dev/cu.usbmodem101", VID: 0x303A, PID: 0x1001, Product: "USB JTAG/serial debug unit", Serial: "AA:BB:CC:DD:EE:01"},
		{Path: "/dev/cu.wchusbserial10", VID: 0x1A86, PID: 0x7522, Product: "USB Serial"},
	}
	if !reflect.DeepEqual(ports, want) {
		t.Errorf("ports :\n%+v\nattendu :\n%+v", ports, want)
	}
}

func TestGuess(t *testing.T) {
	cases := map[Port]string{
		{VID: 0x303A, PID: 0x1001}: "écran rond ESP32-S3 ?",
		{VID: 0x1A86, PID: 0x7522}: "CrowPanel 10.1\" ESP32-P4 ?",
		{VID: 0x0403, PID: 0x6001}: "",
	}
	for p, want := range cases {
		if got := Guess(p); got != want {
			t.Errorf("%s : %q, attendu %q", p.ID(), got, want)
		}
	}
}

func TestID(t *testing.T) {
	if got := (Port{VID: 0x303A, PID: 0x1001}).ID(); got != "303A:1001" {
		t.Errorf("ID = %s", got)
	}
}

// Sur le Mac : ioreg répond et sa sortie se lit (le contenu dépend de ce qui
// est branché).
func TestListOnMac(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS seulement")
	}
	if _, err := List(); err != nil {
		t.Fatal(err)
	}
}
