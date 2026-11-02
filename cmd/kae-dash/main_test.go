package main

import "testing"

func TestIsLoopbackAddr(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:8099", true},
		{"localhost:8099", true},
		{"[::1]:8099", true},
		{"0.0.0.0:8099", false},
		{":8099", false},
		{"192.168.1.10:8099", false},
		{"example.com:8099", false},
	}
	for _, c := range cases {
		if got := isLoopbackAddr(c.addr); got != c.want {
			t.Fatalf("isLoopbackAddr(%q) = %v, want %v", c.addr, got, c.want)
		}
	}
}
