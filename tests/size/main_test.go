package main

import (
	"strings"
	"testing"
)

func TestParseModes(t *testing.T) {
	for _, list := range []string{"dev,dev", "go,dev,go", "dev,unknown"} {
		if _, err := parseModes(list); err == nil {
			t.Errorf("accepted -modes %s", list)
		}
	}
	const list = "release,dev,go"
	if got, err := parseModes(list); err != nil || strings.Join(got, ",") != list {
		t.Errorf("parseModes(%q) = %v, %v", list, got, err)
	}
}
