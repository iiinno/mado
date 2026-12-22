package main

import "testing"

func TestProcAddr(t *testing.T) {
	for in, want := range map[string]string{"0100007F:1435": "127.0.0.1:5173", "00000000:0BB8": "127.0.0.1:3000", "00000000000000000000000001000000:1435": "[::1]:5173", "00000000000000000000000000000000:0BB8": "[::1]:3000", "0000000000000000FFFF00000100007F:0BB8": "127.0.0.1:3000"} {
		if a, ok := parseAddr(in); !ok || a.String() != want {
			t.Errorf("%s → %s、期待は %s", in, a, want)
		}
	}
}
