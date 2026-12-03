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

func TestMergeSeedsDedupesNormalizedTitles(t *testing.T) {
	got := mergeSeeds(
		[]string{"Condition_Overload_(Mechanic)", "Serration"},
		[]string{"condition overload (mechanic)", " Galvanized_Aptitude "},
	)
	want := []string{"Condition_Overload_(Mechanic)", "Serration", "Galvanized_Aptitude"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mergeSeeds = %#v, want %#v", got, want)
	}
}
