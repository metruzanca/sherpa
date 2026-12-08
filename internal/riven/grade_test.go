package riven

import (
	"math"
	"testing"
)

func near(t *testing.T, got, want, tol float64, msg string) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s: got %.6f, want %.6f", msg, got, want)
	}
}

func TestRangesMatchSheets(t *testing.T) {
	cases := []struct {
		id       string
		cls      Class
		shape    Shape
		sign     Sign
		at0, at1 float64
	}{
		{"ammoMax", Rifle, Shape2P1N, Positive, 66.76, 81.59},
		{"ammoMax", Rifle, Shape2P1N, Negative, -26.7, -32.64},
		{"critChance", Rifle, Shape2P1N, Negative, -80.19, -98.01},
		{"damage", Pistol, Shape2P1N, Positive, 293.5, 358.72},
		{"damage", Pistol, Shape2P1N, Negative, -117.4, -143.49},
		{"recoil", Rifle, Shape2P1N, Positive, -120.29, -147.02},
		{"recoil", Rifle, Shape2P1N, Negative, 48.11, 58.81},
		{"comboDuration", Melee, Shape2P1N, Negative, -4.33, -5.29},
		{"chanceToGainCombo", Melee, Shape2P1N, Negative, -56.05, -68.51},
		{"range", Melee, Shape2P1N, Negative, -1.04, -1.27},
		{"corpus", Shotgun, Shape2P1N, Positive, 1.6, 1.74},
		{"corpus", Shotgun, Shape2P1N, Negative, 0.76, 0.71},
		{"ammoEfficiency", Shotgun, Shape2P1N, Positive, 60.14, 73.51},
		{"ammoMax", Rifle, Shape3P1N, Positive, 50.57, 61.81},
		{"ammoMax", Rifle, Shape3P1N, Negative, -40.46, -49.45},
		{"damage", Rifle, Shape3P1N, Negative, -133.65, -163.35},
		{"zoom", Shotgun, Shape3P1N, Negative, -34.02, -41.57},
		{"initialCombo", Melee, Shape3P1N, Positive, 24.81, 30.32},
		{"comboDuration", Melee, Shape3P1N, Positive, 8.2, 10.02},
		{"chanceToGainCombo", Melee, Shape3P1N, Negative, -84.93, -103.8},
		{"corpus", Archgun, Shape3P1N, Positive, 1.46, 1.56},
		{"corpus", Archgun, Shape3P1N, Negative, 0.64, 0.55},
		{"punchThrough", Archgun, Shape3P1N, Positive, 2.73, 3.34},
		{"weakpointCrit", Pistol, Shape3P1N, Positive, 250.59, 306.28},
		{"parryAngle", Melee, Shape3P1N, Positive, 82.01, 100.24},
	}
	for _, c := range cases {
		stat := StatByID[c.id]
		r, err := Range(stat, c.cls, c.shape, c.sign, MaxRank)
		if err != nil {
			t.Fatalf("%s: %v", c.id, err)
		}
		tol := 0.0051
		if stat.Unit == UnitMult {
			tol = 0.006
		}
		near(t, r.At0, c.at0, tol, c.id+" u=0")
		near(t, r.At1, c.at1, tol, c.id+" u=1")
	}
}

func TestInGameDisplay(t *testing.T) {
	cases := []struct {
		id   string
		cls  Class
		sign Sign
		fp   float64
		rank int
		want string
	}{
		{"damage", Rifle, Positive, 1023126307, 8, "+267.2%"},
		{"electricity", Rifle, Positive, 741268739, 8, "+138.7%"},
		{"ammoMax", Rifle, Negative, 910199365, 8, "-31.7%"},
		{"critDamage", Melee, Positive, 363944839, 8, "+129.3%"},
		{"statusChance", Melee, Positive, 87457298, 8, "+122.5%"},
		{"finisher", Melee, Negative, 86463855, 8, "-65.1%"},
		{"critDamage", Melee, Positive, 363944839, 0, "+14.4%"},
		{"statusChance", Melee, Positive, 87457298, 0, "+13.6%"},
		{"finisher", Melee, Negative, 86463855, 0, "-7.2%"},
	}
	for _, c := range cases {
		d, err := DisplayValue(StatByID[c.id], c.cls, Shape2P1N, c.sign, FingerprintToU(c.fp), c.rank)
		if err != nil {
			t.Fatal(err)
		}
		if got := Format(StatByID[c.id], d); got != c.want {
			t.Errorf("%s rank %d: got %s, want %s", c.id, c.rank, got, c.want)
		}
	}
}

func TestInGameShapes(t *testing.T) {
	cases := []struct {
		id    string
		cls   Class
		shape Shape
		sign  Sign
		fp    float64
		want  string
	}{
		{"puncture", Melee, Shape2P0N, Positive, 65769889, "+129.7%"},
		{"additionalCombo", Melee, Shape2P0N, Positive, 837879988, "+73.7%"},
		{"damage", Melee, Shape2P1N, Positive, 973737259, "+264.5%"},
		{"heat", Melee, Shape2P1N, Positive, 625524962, "+135.9%"},
		{"impact", Melee, Shape2P1N, Negative, 1046153858, "-77.8%"},
		{"statusChance", Rifle, Shape3P1N, Positive, 691947666, "+104.2%"},
		{"puncture", Rifle, Shape3P1N, Positive, 343166119, "+130.1%"},
		{"cold", Rifle, Shape3P1N, Positive, 397983968, "+98.6%"},
		{"recoil", Rifle, Shape3P1N, Negative, 420713326, "+79.2%"},
		{"puncture", Rifle, Shape3P1N, Positive, 674991521, "+138.4%"},
	}
	for _, c := range cases {
		d, err := DisplayValue(StatByID[c.id], c.cls, c.shape, c.sign, FingerprintToU(c.fp), MaxRank)
		if err != nil {
			t.Fatal(err)
		}
		if got := Format(StatByID[c.id], d); got != c.want {
			t.Errorf("%s %s: got %s, want %s", c.id, c.shape, got, c.want)
		}
	}
}

func TestGradeRollGolden(t *testing.T) {
	cases := []struct {
		id    string
		cls   Class
		shape Shape
		sign  Sign
		shown float64
		rank  int
		lo    float64
		hi    float64
		mid   float64
	}{
		{"critChance", Rifle, Shape2P1N, Positive, 211.6, 8, 0.24878731466297846, 0.25103207299163827, 0.24990969382730838},
		{"critChance", Rifle, Shape3P1N, Negative, -143.1, 8, 0.7983599433777481, 0.8020637945209231, 0.8002118689493356},
		{"damage", Pistol, Shape2P1N, Positive, 326.1, 8, 0.4991413844835605, 0.5006746279394181, 0.4999080062114893},
		{"grineer", Rifle, Shape2P1N, Positive, 1.64, 8, 0.25121580037426267, 0.3260380613269716, 0.28862693085061714},
		{"corpus", Shotgun, Shape3P0N, Positive, 1.44, 8, 0.8703698503629633, 0.9938265946996018, 0.9320982225312826},
		{"ammoMax", Rifle, Shape2P1N, Negative, -29.1, 8, 0.3954681720019688, 0.4123200417851084, 0.4038941068935386},
		{"multishot", Rifle, Shape2P1N, Positive, 15.4, 0, 0.6683497567148018, 0.7020197778975226, 0.6851847673061622},
		{"recoil", Rifle, Shape2P1N, Positive, -136.3, 8, 0.5972687572805488, 0.6010098703281852, 0.599139313804367},
		{"critChance", Melee, Shape2P0N, Positive, 192.5, 8, 0, 0.002197741133447323, 0.0010988705667236615},
		{"critChance", Melee, Shape2P0N, Positive, 235.2, 8, 0.9982695342899506, 1, 0.9991347671449753},
		{"critChance", Rifle, Shape2P1N, Positive, 99, 3, 0.49767449264786473, 0.5027251995631224, 0.5001998461054936},
		{"viral", Shotgun, Shape3P1N, Positive, 101.3, 8, 0.4999997645249821, 0.504938033571673, 0.5024688990483276},
	}
	for _, c := range cases {
		roll, err := GradeRoll(StatByID[c.id], c.cls, c.shape, c.sign, c.shown, c.rank)
		if err != nil {
			t.Fatal(err)
		}
		tag := c.id + " " + string(c.shape)
		near(t, roll.Lo, c.lo, 1e-12, tag+" lo")
		near(t, roll.Hi, c.hi, 1e-12, tag+" hi")
		near(t, roll.Mid, c.mid, 1e-12, tag+" mid")
		if !roll.Possible {
			t.Errorf("%s should be possible", tag)
		}
	}
}

func TestGradeRollImpossible(t *testing.T) {
	roll, _ := GradeRoll(StatByID["damage"], Rifle, Shape2P1N, Positive, 300, MaxRank)
	if roll.Possible {
		t.Fatal("300% damage should be impossible")
	}
	if roll.Hi != 1 {
		t.Fatalf("impossible high value should clamp to 1, got %v", roll.Hi)
	}
}

func TestLetterGrades(t *testing.T) {
	cases := []struct {
		score float64
		want  string
	}{
		{10, "S"}, {9.5, "S"}, {9.4, "A+"}, {7.5, "A+"}, {5.5, "A"}, {3.5, "A-"}, {1.5, "B+"},
		{0, "B"}, {-1.5, "B"}, {-1.6, "B-"}, {-5.5, "C+"}, {-7.5, "C"}, {-9.5, "C-"}, {-9.6, "F"}, {-10, "F"},
	}
	for _, c := range cases {
		if got := LetterGrade(c.score); got != c.want {
			t.Errorf("LetterGrade(%v) = %s, want %s", c.score, got, c.want)
		}
	}
}

func TestCanRoll(t *testing.T) {
	if CanRoll(StatByID["heat"], Rifle, Shape2P1N, Negative) {
		t.Fatal("heat is positive only")
	}
	if CanRoll(StatByID["chanceToGainCombo"], Melee, Shape2P0N, Positive) {
		t.Fatal("chance to gain combo is negative only, and ++ has no negative")
	}
	if CanRoll(StatByID["damage"], Rifle, Shape2P0N, Negative) {
		t.Fatal("++ has no negative slot")
	}
	if CanRoll(StatByID["zoom"], Melee, Shape2P1N, Positive) {
		t.Fatal("zoom is not a melee stat")
	}
	if !CanRoll(StatByID["fireRate"], Melee, Shape3P1N, Negative) {
		t.Fatal("melee attack speed can roll negative")
	}
}

func TestWeaponCanRoll(t *testing.T) {
	cases := []struct {
		id   string
		ips  string
		want string
	}{
		{"impact", "nyy", "n"},
		{"slash", "nyy", "y"},
		{"puncture", "n?n", "?"},
		{"critChance", "nnn", "y"},
		{"impact", "", "y"},
		{"zoom", "nnnv", "v"},
	}
	for _, c := range cases {
		if got := WeaponCanRoll(StatByID[c.id], c.ips); got != c.want {
			t.Errorf("%s %s = %s, want %s", c.id, c.ips, got, c.want)
		}
	}
}

func TestFittingShapes(t *testing.T) {
	entries := func(items ...[2]any) []Entry {
		out := make([]Entry, 0, len(items))
		for _, item := range items {
			out = append(out, Entry{Stat: StatByID[item[0].(string)], Shown: item[1].(float64)})
		}
		return out
	}
	cc := [2]any{"critChance", 222.7}
	cd := [2]any{"critDamage", 178.2}
	zoom := [2]any{"zoom", -35.6}
	if got := FittingShapes(entries(cc, cd), 1, Rifle, MaxRank); len(got) != 1 || got[0] != Shape2P1N {
		t.Fatalf("expected one ++- shape, got %v", got)
	}
	if got := FittingShapes(entries(cc, cd), 0, Rifle, MaxRank); len(got) != 0 {
		t.Fatalf("expected no shape, got %v", got)
	}
	if got := FittingShapes(entries(cc, cd, zoom), 0, Rifle, MaxRank); len(got) != 1 || got[0] != Shape2P1N {
		t.Fatalf("expected ++-, got %v", got)
	}
	if got := FittingShapes(entries([2]any{"critChance", 999.0}), 1, Rifle, MaxRank); len(got) != 0 {
		t.Fatalf("expected no shape for impossible value, got %v", got)
	}
}

func TestInferSign(t *testing.T) {
	cases := []struct {
		id     string
		cls    Class
		target float64
		want   Sign
	}{
		{"critChance", Rifle, 100, Positive},
		{"critChance", Rifle, -50, Negative},
		{"recoil", Rifle, -120, Positive},
		{"recoil", Rifle, 50, Negative},
		{"grineer", Rifle, 1.5, Positive},
		{"grineer", Rifle, 0.6, Negative},
		{"chanceToGainCombo", Melee, 40, Negative},
		{"comboDuration", Melee, -4, Negative},
		{"viral", Rifle, -5, Positive},
		{"critChance", "", 5, Positive},
		{"critChance", "", -5, Negative},
	}
	for _, c := range cases {
		if got := InferSign(StatByID[c.id], c.cls, c.target); got != c.want {
			t.Errorf("InferSign(%s, %s, %v) = %s, want %s", c.id, c.cls, c.target, got, c.want)
		}
	}
}

func TestParseShown(t *testing.T) {
	cases := map[string]float64{
		"+267.2%": 267.2, "-31.7": -31.7, "x1.45": 1.45, "10.8s": 10.8,
		"4,5m": 4.5, "+30": 30, "x0.58": 0.58,
	}
	for raw, want := range cases {
		got, ok := ParseShown(raw)
		if !ok || got != want {
			t.Errorf("ParseShown(%q) = %v, %v; want %v", raw, got, ok, want)
		}
	}
	if _, ok := ParseShown("none"); ok {
		t.Fatal("ParseShown should reject a value with no number")
	}
}

func TestResolveStat(t *testing.T) {
	cases := []struct {
		input string
		cls   Class
		want  string
	}{
		{"Critical Chance", Rifle, "critChance"},
		{"CC", Rifle, "critChance"},
		{"Crita", Rifle, "critChance"},
		{"Crita-cron", Rifle, "critChance"},
		{"Crit Damage", Rifle, "critDamage"},
		{"Acri-tis", Rifle, "critDamage"},
		{"Multishot", Rifle, "multishot"},
		{"Attack Speed", Melee, "fireRate"},
		{"Melee Damage", Melee, "damage"},
		{"Damage to Grineer", Rifle, "grineer"},
		{"Viral", Shotgun, "viral"},
		{"Toxin", Shotgun, "toxin"},
		{"Ammo Efficiency", Shotgun, "ammoEfficiency"},
		{"EFF", Melee, "heavyEfficiency"},
		{"EFF", Shotgun, "ammoEfficiency"},
		{"Weapon Recoil", Rifle, "recoil"},
	}
	for _, c := range cases {
		stat, _, err := ResolveStat(c.input, c.cls)
		if err != nil {
			t.Errorf("ResolveStat(%q): %v", c.input, err)
			continue
		}
		if stat.ID != c.want {
			t.Errorf("ResolveStat(%q) = %s, want %s", c.input, stat.ID, c.want)
		}
	}
	if _, _, err := ResolveStat("nonsense", Rifle); err == nil {
		t.Fatal("expected an error for an unknown stat")
	}
}
