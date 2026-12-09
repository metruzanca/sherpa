package riven

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testService(t *testing.T) *Service {
	t.Helper()
	now := func() time.Time { return time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC) }
	svc, err := NewService(Config{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestGradeFelarx(t *testing.T) {
	svc := testService(t)
	report, err := svc.Grade(GradeRequest{
		Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"},
		Stats: []StatInput{
			{Stat: "Multishot", Value: "+130%"},
			{Stat: "Viral", Value: "+100%"},
			{Stat: "Toxin", Value: "+100%"},
			{Stat: "Crit Chance", Value: "-80%"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.MarshalIndent(report, "", "  ")
	t.Log(string(data))
	if report.Shape != "3p1n (+++-)" {
		t.Errorf("shape = %s", report.Shape)
	}
	if report.Average == nil {
		t.Fatal("expected an average")
	}
	if len(report.Stats) != 4 {
		t.Fatalf("expected 4 stats, got %d", len(report.Stats))
	}
	if report.Recommended == nil {
		t.Fatal("expected recommended rolls")
	}
	if report.Recommended.TopRoll.Positives[0] != "Multishot" {
		t.Errorf("top roll = %+v", report.Recommended.TopRoll)
	}
	if report.Recommended.Comparison.NegativeMatches == nil || !*report.Recommended.Comparison.NegativeMatches {
		t.Errorf("negative should match the top curse: %+v", report.Recommended.Comparison)
	}
}

func TestGradeImpossibleValue(t *testing.T) {
	svc := testService(t)
	report, err := svc.Grade(GradeRequest{
		Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"},
		Stats: []StatInput{
			{Stat: "Multishot", Value: "+999%"},
			{Stat: "Toxin", Value: "+130%"},
			{Stat: "Crit Chance", Value: "-50%"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Average == nil {
		t.Fatal("the possible stats should still produce an average")
	}
	possible := false
	for _, stat := range report.Stats {
		if stat.StatID == "multishot" && !stat.Possible {
			possible = true
		}
	}
	if !possible {
		t.Fatal("multishot should be flagged impossible")
	}
	if len(report.Warnings) == 0 {
		t.Fatal("expected warnings")
	}
	found := false
	for _, warning := range report.Warnings {
		if strings.Contains(warning, "outside") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected an outside-range warning, got %v", report.Warnings)
	}
}

func TestGradeShapeOverride(t *testing.T) {
	svc := testService(t)
	report, err := svc.Grade(GradeRequest{
		Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"},
		Stats: []StatInput{
			{Stat: "Multishot", Value: "+180%"},
			{Stat: "Toxin", Value: "+130%"},
		},
		Shape: "2p1n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Shape != "2p1n (++-)" {
		t.Errorf("shape = %s", report.Shape)
	}
	if len(report.Warnings) == 0 {
		t.Fatal("expected a missing-slot warning")
	}
}

func TestCurseScoringChangesGrade(t *testing.T) {
	svc := testService(t)
	base := GradeRequest{
		Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"},
		Stats: []StatInput{
			{Stat: "Multishot", Value: "+180%"},
			{Stat: "Toxin", Value: "+130%"},
			{Stat: "Crit Chance", Value: "-50%"},
		},
		Shape: "2p1n",
	}
	size, err := svc.Grade(base)
	if err != nil {
		t.Fatal(err)
	}
	base.Curse = CurseMild
	mild, err := svc.Grade(base)
	if err != nil {
		t.Fatal(err)
	}
	if size.Stats[2].Grade == mild.Stats[2].Grade {
		t.Fatalf("size and mild should differ for this curse: %s", size.Stats[2].Grade)
	}
}

func TestPicksFelarx(t *testing.T) {
	svc := testService(t)
	report, err := svc.Picks(PicksRequest{Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"}})
	if err != nil {
		t.Fatal(err)
	}
	if report.Family != "Felarx" {
		t.Errorf("family = %s", report.Family)
	}
	if len(report.Rows) == 0 {
		t.Fatal("expected rows")
	}
	if len(report.TopRoll.Positives) != 3 || report.TopRoll.Positives[0] != "Multishot" {
		t.Errorf("top roll = %+v", report.TopRoll)
	}
	if report.TopRoll.Negative != "Critical Chance" {
		t.Errorf("negative = %s", report.TopRoll.Negative)
	}
	if report.Source.Name == "" {
		t.Error("expected a source name")
	}
}

func TestPicksNoFamily(t *testing.T) {
	svc := testService(t)
	report, err := svc.Picks(PicksRequest{Weapon: Weapon{Name: "Definitely Not A Weapon", Class: Rifle}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Warnings) == 0 {
		t.Fatal("expected a no-row warning")
	}
}

func TestStatWeaponsWeakpointDamage(t *testing.T) {
	svc := testService(t)
	report, err := svc.StatWeapons(StatWeaponsRequest{Stat: "WPD"})
	if err != nil {
		t.Fatal(err)
	}
	if report.StatID != "weakpointDamage" {
		t.Errorf("stat id = %s", report.StatID)
	}
	if report.Total != 3 || report.Count != 3 {
		t.Fatalf("total = %d, count = %d; want 3", report.Total, report.Count)
	}
	want := []string{"Perigale", "Vadarya Prime", "Vectis"}
	for i, family := range want {
		if report.Weapons[i].Family != family {
			t.Errorf("weapon %d = %s; want %s", i, report.Weapons[i].Family, family)
		}
		if report.Weapons[i].Side != "positive" {
			t.Errorf("%s side = %s", family, report.Weapons[i].Side)
		}
	}
	if report.Note == "" {
		t.Error("expected the priority note")
	}
}

func TestStatWeaponsClassFilter(t *testing.T) {
	svc := testService(t)
	report, err := svc.StatWeapons(StatWeaponsRequest{Stat: "WPD", Class: Rifle})
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 3 {
		t.Fatalf("rifle total = %d; want 3", report.Total)
	}
	for _, weapon := range report.Weapons {
		if weapon.Class != Rifle {
			t.Errorf("%s class = %s; want rifle", weapon.Family, weapon.Class)
		}
	}
	pistols, err := svc.StatWeapons(StatWeaponsRequest{Stat: "WPD", Class: Pistol})
	if err != nil {
		t.Fatal(err)
	}
	if pistols.Total != 0 {
		t.Fatalf("pistol total = %d; want 0", pistols.Total)
	}
}

func TestStatWeaponsNegative(t *testing.T) {
	svc := testService(t)
	report, err := svc.StatWeapons(StatWeaponsRequest{Stat: "Zoom", Side: "negative"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Total == 0 {
		t.Fatal("expected negative zoom picks")
	}
	for _, weapon := range report.Weapons {
		if weapon.Side != "negative" || weapon.Slot != 0 {
			t.Errorf("negative hit = %+v", weapon)
		}
	}
}

func TestStatWeaponsMeleeName(t *testing.T) {
	svc := testService(t)
	report, err := svc.StatWeapons(StatWeaponsRequest{Stat: "Initial Combo"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Total == 0 {
		t.Fatal("expected melee initial combo picks")
	}
	for _, weapon := range report.Weapons {
		if weapon.Class != Melee || weapon.Stat != "Initial Combo" {
			t.Errorf("melee hit = %+v", weapon)
		}
	}
}

func TestStatWeaponsEfficiencyNeedsClass(t *testing.T) {
	svc := testService(t)
	if _, err := svc.StatWeapons(StatWeaponsRequest{Stat: "eff"}); err == nil {
		t.Fatal("eff without a class should be ambiguous")
	}
	report, err := svc.StatWeapons(StatWeaponsRequest{Stat: "eff", Class: Melee})
	if err != nil {
		t.Fatal(err)
	}
	if report.StatID != "heavyEfficiency" {
		t.Fatalf("melee eff = %s", report.StatID)
	}
}

func TestStatWeaponsUnknownStat(t *testing.T) {
	svc := testService(t)
	if _, err := svc.StatWeapons(StatWeaponsRequest{Stat: "nonsense"}); err == nil {
		t.Fatal("expected an unknown-stat error")
	}
}

func TestLoaderRefreshesAndKeepsOldOnFailure(t *testing.T) {
	first := `Name,Positives (P),,,,,Negatives,,NOTES,,
,,,,,,,,,,
[Test Gun],MS,CD,TOX,,,CC,,first note,
`
	second := `Name,Positives (P),,,,,Negatives,,NOTES,,
,,,,,,,,,,
[Test Gun],MS,CD,VIR,,,CC,,second note,
`
	body := first
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body == "" {
			http.Error(w, "offline", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()

	loader, err := NewLoader(LoaderConfig{
		URL:         server.URL,
		MinFamilies: 1,
		Client:      server.Client(),
		Now:         func() time.Time { return time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if loader.Current().Source.Fallback != true {
		t.Fatal("expected the fallback to be active at start")
	}
	if err := loader.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if loader.Current().Source.Fallback {
		t.Fatal("expected the live copy after refresh")
	}
	if got := loader.Current().Families["Test Gun"].Rows[0].Notes[0]; got != "first note" {
		t.Fatalf("first note = %q", got)
	}

	body = second
	if err := loader.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := loader.Current().Families["Test Gun"].Rows[0].Notes[0]; got != "second note" {
		t.Fatalf("second note = %q", got)
	}

	body = ""
	if err := loader.Refresh(context.Background()); err == nil {
		t.Fatal("expected a refresh error")
	}
	if got := loader.Current().Families["Test Gun"].Rows[0].Notes[0]; got != "second note" {
		t.Fatalf("old copy should survive a failed refresh, got %q", got)
	}
}

func TestSheetRejectsBadLayout(t *testing.T) {
	if _, err := ParseSheet([]byte("hello,world\n1,2\n"), time.Now(), false); err == nil {
		t.Fatal("expected a missing-header error")
	}
	if _, err := ParseSheet([]byte("<html>login</html>"), time.Now(), false); err == nil {
		t.Fatal("expected an empty-sheet error")
	}
}

func TestGradeUnknownStat(t *testing.T) {
	svc := testService(t)
	_, err := svc.Grade(GradeRequest{
		Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"},
		Stats:  []StatInput{{Stat: "nonsense", Value: "+10%"}, {Stat: "Toxin", Value: "+100%"}},
	})
	if err == nil {
		t.Fatal("expected an unknown-stat error")
	}
}

func TestGradeDuplicateStat(t *testing.T) {
	svc := testService(t)
	_, err := svc.Grade(GradeRequest{
		Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"},
		Stats:  []StatInput{{Stat: "Toxin", Value: "+100%"}, {Stat: "Toxin", Value: "+101%"}},
	})
	if err == nil {
		t.Fatal("expected a duplicate-stat error")
	}
}

func TestGradeShapeError(t *testing.T) {
	svc := testService(t)
	_, err := svc.Grade(GradeRequest{
		Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"},
		Stats: []StatInput{
			{Stat: "Multishot", Value: "+180%"},
			{Stat: "Toxin", Value: "+130%"},
			{Stat: "Viral", Value: "+130%"},
		},
		Shape: "2p1n",
	})
	if err == nil {
		t.Fatal("expected a shape error")
	}
}

func TestGradeSplices(t *testing.T) {
	svc := testService(t)
	report, err := svc.Grade(GradeRequest{
		Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"},
		Stats: []StatInput{
			{Stat: "Toxin", Value: "+130%"},
			{Stat: "Cold", Value: "+130%"},
			{Stat: "Crit Chance", Value: "-50%"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, splice := range report.Splices {
		if splice.Stat == "Viral" {
			found = true
			if splice.AtLeast {
				t.Errorf("Viral should be exact with both parents: %+v", splice)
			}
		}
	}
	if !found {
		t.Fatalf("expected a Viral splice, got %+v", report.Splices)
	}
}

func TestPicksRowNames(t *testing.T) {
	svc := testService(t)
	report, err := svc.Picks(PicksRequest{Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"}})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, pick := range report.Rows[0].Positives[0].Tiers[0] {
		if pick.Code == "MS" {
			found = true
			if pick.Name != "Multishot" {
				t.Errorf("MS name = %q", pick.Name)
			}
		}
	}
	if !found {
		t.Fatal("expected MS in the first slot")
	}
}

func TestLoaderRejectsTinySheet(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("Name,Positives (P),,,,,Negatives,,NOTES,,\n[One],MS,,,,,,,\n"))
	}))
	defer server.Close()
	loader, err := NewLoader(LoaderConfig{URL: server.URL, MinFamilies: 100, Client: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if err := loader.Refresh(context.Background()); err == nil {
		t.Fatal("expected a small-sheet error")
	}
	if !loader.Current().Source.Fallback {
		t.Fatal("the fallback should survive a rejected refresh")
	}
}

func TestParseSheetUnknownCode(t *testing.T) {
	body := []byte("Name,Positives (P),,,,,Negatives,,NOTES,,\n[Test Gun],MS,XYZ,,,,CC,,,\n")
	ds, err := ParseSheet(body, time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds.Source.UnknownCodes) != 1 || ds.Source.UnknownCodes[0] != "XYZ" {
		t.Fatalf("unknown codes = %v", ds.Source.UnknownCodes)
	}
}

func TestGradeWrongClassStat(t *testing.T) {
	svc := testService(t)
	report, err := svc.Grade(GradeRequest{
		Weapon: Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"},
		Stats: []StatInput{
			{Stat: "Initial Combo", Value: "+30"},
			{Stat: "Toxin", Value: "+100%"},
		},
		Shape: "2p1n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Stats[0].Possible {
		t.Fatal("Initial Combo is not a shotgun stat")
	}
	found := false
	for _, warning := range report.Warnings {
		if strings.Contains(warning, "not a shotgun stat") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a wrong-class warning, got %v", report.Warnings)
	}
}
