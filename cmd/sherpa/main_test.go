package main

import "testing"

func TestMaskKey(t *testing.T) {
	cases := map[string]string{
		"":                          "",
		"short":                     "*****",
		"sk-or-v1-1234567890abcdef": "sk-or-...cdef",
	}
	for input, want := range cases {
		if got := maskKey(input); got != want {
			t.Fatalf("maskKey(%q) = %q, want %q", input, got, want)
		}
	}
}
