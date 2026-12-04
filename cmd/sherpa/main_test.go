package main

import (
	"reflect"
	"testing"
	"time"
)

func TestSplitRoleIDs(t *testing.T) {
	got := splitRoleIDs(" 123,456 789,, ")
	want := []string{"123", "456", "789"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitRoleIDs = %v, want %v", got, want)
	}
}

func TestRefreshInterval(t *testing.T) {
	cases := []struct {
		hours int
		want  time.Duration
	}{
		{-1, 0},
		{0, 0},
		{6, 6 * time.Hour},
		{24, 24 * time.Hour},
	}
	for _, tc := range cases {
		if got := refreshInterval(tc.hours); got != tc.want {
			t.Fatalf("refreshInterval(%d) = %s, want %s", tc.hours, got, tc.want)
		}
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
