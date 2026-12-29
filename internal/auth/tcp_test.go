package auth

import "testing"

func TestParseProcAddr(t *testing.T) {
	a, err := parseProcAddr("0100007F:1F90")
	if err != nil || a.String() != "127.0.0.1:8080" {
		t.Fatalf("%v %v", a, err)
	}
	a, err = parseProcAddr("00000000000000000000000001000000:0050")
	if err != nil || a.String() != "[::1]:80" {
		t.Fatalf("%v %v", a, err)
	}
}
