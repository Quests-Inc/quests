package config

import "testing"

func TestIsLoopbackAddrAndHost(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:8766", "[::1]:8766", "localhost:8766", "127.0.1.1:8766"} {
		if !IsLoopbackAddr(ok) {
			t.Errorf("IsLoopbackAddr(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{"0.0.0.0:8766", "192.168.1.10:8766", "100.64.1.2:8766", "not-an-addr", ""} {
		if IsLoopbackAddr(bad) {
			t.Errorf("IsLoopbackAddr(%q) = true, want false", bad)
		}
	}
	if !(Config{Host: "127.0.0.1"}).IsLoopbackBind() {
		t.Fatalf("127.0.0.1 must be loopback")
	}
	if (Config{Host: "0.0.0.0"}).IsLoopbackBind() {
		t.Fatalf("0.0.0.0 must not be loopback")
	}
}
