package main

import "testing"

func TestTheCodeMatchesTheRFC6238SHA1Vector(t *testing.T) {
	secret := []byte("12345678901234567890")
	for step, want := range map[int64]string{1: "287082", 37037036: "081804", 37037037: "050471", 41152263: "005924"} {
		if got := totp(secret, step); got != want {
			t.Errorf("step %d: got %s, want %s", step, got, want)
		}
	}
}
