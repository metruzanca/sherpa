package main

import (
	"reflect"
	"testing"
)

func TestSplitRoleIDs(t *testing.T) {
	got := splitRoleIDs(" 123,456 789,, ")
	want := []string{"123", "456", "789"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitRoleIDs = %v, want %v", got, want)
	}
}
