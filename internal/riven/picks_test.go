package riven

import (
	"testing"
	"time"
)

func TestParseSlotPriorityAndNotes(t *testing.T) {
	slot := ParseSlot("COR / VIR > TOX / FR / DMG / CC", Shotgun)
	if len(slot) != 2 {
		t.Fatalf("expected 2 tiers, got %d", len(slot))
	}
	if got := slot[0][0].Stat + "," + slot[0][1].Stat; got != "corrosive,viral" {
		t.Errorf("tier 1 = %s", got)
	}
	if got := slot[1][0].Stat + "," + slot[1][1].Stat + "," + slot[1][2].Stat + "," + slot[1][3].Stat; got != "toxin,fireRate,damage,critChance" {
		t.Errorf("tier 2 = %s", got)
	}

	cc := ParseSlot("CC* > PUNC", Shotgun)[0][0]
	if cc.Code != "CC" || cc.Stat != "critChance" || cc.Mark != "*" {
		t.Errorf("CC* parsed as %+v", cc)
	}
	elec := ParseSlot("CD > ELEC(infl)", Melee)[1][0]
	if elec.Stat != "electricity" || elec.Note != "infl" {
		t.Errorf("ELEC(infl) parsed as %+v", elec)
	}
	punc := ParseSlot("IMP > PUNC(0%) / SL(0%) > SLIDE / EFF / FIN", Melee)[1]
	if punc[0].Stat != "puncture" || punc[0].Note != "0%" || punc[1].Stat != "slash" {
		t.Errorf("PUNC(0%%) / SL(0%%) parsed as %+v", punc)
	}
	ammo := ParseSlot("Z > MC(inc) / REC / AMMO(inc)", Rifle)[1]
	if ammo[0].Stat != "magazine" || ammo[0].Note != "inc" || ammo[1].Stat != "recoil" || ammo[2].Stat != "ammoMax" {
		t.Errorf("Z > MC(inc) parsed as %+v", ammo)
	}
}

func TestParseSlotEFFAndCombinedCodes(t *testing.T) {
	if got := ParseSlot("EFF", Shotgun)[0][0].Stat; got != "ammoEfficiency" {
		t.Errorf("EFF on shotgun = %s", got)
	}
	if got := ParseSlot("EFF", Melee)[0][0].Stat; got != "heavyEfficiency" {
		t.Errorf("EFF on melee = %s", got)
	}
	if got := ParseSlot("AS", Melee)[0][0].Stat; got != "fireRate" {
		t.Errorf("AS = %s", got)
	}
	slot := ParseSlot("PUNC > IMP Z > REC", Rifle)
	if len(slot) != 3 || slot[1][0].Stat != "impact" || slot[1][1].Stat != "zoom" {
		t.Errorf("combined codes parsed as %+v", slot)
	}
	any := ParseSlot("ANY (not AS/CCC)", Melee)
	if len(any) != 1 || any[0][0].Stat != "any" || any[0][0].Note != "not AS/CCC" {
		t.Errorf("ANY parsed as %+v", any)
	}
	if got := ParseSlot("IC / NONE", Melee)[0]; len(got) != 2 || got[0].Stat != "initialCombo" || got[1].Stat != "none" {
		t.Errorf("IC / NONE parsed as %+v", got)
	}
	if len(ParseSlot("", Rifle)) != 0 {
		t.Fatal("empty slot should be empty")
	}
}

func TestFallbackSheetParses(t *testing.T) {
	ds, err := ParseSheet(fallbackSheet, time.Time{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds.Families) < 400 {
		t.Fatalf("fallback has %d families, expected at least 400", len(ds.Families))
	}
	if len(ds.Source.UnknownCodes) != 0 {
		t.Fatalf("fallback has unknown codes: %v", ds.Source.UnknownCodes)
	}
	if _, ok := ds.Family("Felarx"); !ok {
		t.Fatal("fallback is missing Felarx")
	}
}

func TestFamilyResolution(t *testing.T) {
	ds, err := ParseSheet(fallbackSheet, time.Time{}, true)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"Braton Prime":      "Braton",
		"Kuva Sobek":        "Sobek",
		"Vinquibus":         "Vinquibus",
		"Vinquibus (melee)": "Vinquibus (melee)",
	}
	for weapon, want := range cases {
		got, ok := ResolveFamily(weapon, ds)
		if !ok || got != want {
			t.Errorf("ResolveFamily(%q) = %q, %v; want %q", weapon, got, ok, want)
		}
	}
}

func TestFamilyClass(t *testing.T) {
	cases := map[string]Class{
		"Felarx":            Shotgun,
		"Vadarya Prime":     Rifle,
		"Vectis":            Rifle,
		"Vinquibus (melee)": Melee,
		"Bubonico":          Shotgun,
	}
	for family, want := range cases {
		got, ok := FamilyClass(family)
		if !ok || got != want {
			t.Errorf("FamilyClass(%q) = %q, %v; want %q", family, got, ok, want)
		}
	}
	if _, ok := FamilyClass("Definitely Not A Family"); ok {
		t.Error("unknown family should not resolve")
	}
}

func TestBestStatHitPriority(t *testing.T) {
	rows := []Row{
		{Positives: [3]Slot{
			ParseSlot("MS", Rifle),
			ParseSlot("CC", Rifle),
			ParseSlot("CD / WPD > FR", Rifle),
		}, Negative: ParseSlot("Z", Rifle)},
		{Positives: [3]Slot{
			ParseSlot("WPD", Rifle),
			ParseSlot("", Rifle),
			ParseSlot("", Rifle),
		}},
	}
	hit, ok := BestStatHit("Test", Rifle, rows, "weakpointDamage", false)
	if !ok {
		t.Fatal("expected a WPD hit")
	}
	if hit.Row != 1 || hit.Tier != 1 || hit.Slot != 3 {
		t.Errorf("best hit should be the first row: %+v", hit)
	}
	neg, ok := BestStatHit("Test", Rifle, rows, "zoom", true)
	if !ok || neg.Side != Negative || neg.Slot != 0 {
		t.Errorf("negative hit = %+v, %v", neg, ok)
	}
	if _, ok := BestStatHit("Test", Rifle, rows, "zoom", false); ok {
		t.Error("zoom should not be a positive hit")
	}
}

func TestTopRollFelarxAndAcceltra(t *testing.T) {
	ds, err := ParseSheet(fallbackSheet, time.Time{}, true)
	if err != nil {
		t.Fatal(err)
	}
	felarx := Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"}
	rows := parsedRows(t, ds, felarx)
	pool := Pools(felarx.Class, felarx.IPS)
	positives, negative := TopRoll(rows[0], pool, felarx.Class, felarx.Name)
	got := idsOf(positives)
	if len(got) != 3 || got[0] != "multishot" || got[1] != "viral" || got[2] != "toxin" {
		t.Errorf("Felarx top roll = %v", got)
	}
	if negative.Stat != "critChance" {
		t.Errorf("Felarx negative = %s", negative.Stat)
	}

	acceltra := Weapon{Name: "Acceltra", Class: Rifle, IPS: "ynn"}
	rows = parsedRows(t, ds, acceltra)
	positives, negative = TopRoll(rows[0], Pools(Rifle, acceltra.IPS), Rifle, acceltra.Name)
	got = idsOf(positives)
	if len(got) != 3 || got[0] != "multishot" || got[1] != "corrosive" || got[2] != "critChance" {
		t.Errorf("Acceltra top roll = %v", got)
	}
	if negative.Stat != "impact" {
		t.Errorf("Acceltra negative = %s", negative.Stat)
	}
}

func TestCommunityFit(t *testing.T) {
	ds, err := ParseSheet(fallbackSheet, time.Time{}, true)
	if err != nil {
		t.Fatal(err)
	}
	felarx := Weapon{Name: "Felarx", Class: Shotgun, IPS: "ynn"}
	rows := parsedRows(t, ds, felarx)
	cases := []struct {
		id       string
		negative bool
		kind     string
	}{
		{"multishot", false, "top"},
		{"fireRate", false, "top"},
		{"critChance", false, "listed"},
		{"critChance", true, "top"},
		{"cold", false, "parent"},
	}
	for _, c := range cases {
		fit := CommunityFit(rows, c.id, c.negative, felarx.Name)
		if fit == nil || fit.Kind != c.kind {
			t.Errorf("community fit %s negative=%v = %+v, want %s", c.id, c.negative, fit, c.kind)
		}
	}
	if fit := CommunityFit(rows, "zoom", false, felarx.Name); fit != nil {
		t.Errorf("zoom should not be listed, got %+v", fit)
	}
}

func TestForWeaponVariantNotes(t *testing.T) {
	imp := ParseSlot("IMP(Vandal) / PUNC(Prime) > Z > REC", Rifle)[0]
	if !forWeapon(imp[0], "Braton Vandal") {
		t.Error("IMP(Vandal) should apply to Braton Vandal")
	}
	if forWeapon(imp[0], "Braton Prime") {
		t.Error("IMP(Vandal) should not apply to Braton Prime")
	}
	if !forWeapon(imp[1], "Braton Prime") {
		t.Error("PUNC(Prime) should apply to Braton Prime")
	}
	if !forWeapon(ParseSlot("AMMO(Inc)", Rifle)[0][0], "Braton") {
		t.Error("AMMO(Inc) should apply to every variant")
	}
}

func parsedRows(t *testing.T, ds *Dataset, weapon Weapon) []Row {
	t.Helper()
	family, ok := ResolveFamily(weapon.Name, ds)
	if !ok {
		t.Fatalf("no family for %s", weapon.Name)
	}
	entry := ds.Families[family]
	var rows []Row
	for _, raw := range entry.Rows {
		rows = append(rows, ParseRow(raw, weapon.Class))
	}
	if len(rows) == 0 {
		t.Fatalf("no rows for %s", weapon.Name)
	}
	return rows
}

func idsOf(choices []Choice) []string {
	out := make([]string, 0, len(choices))
	for _, choice := range choices {
		out = append(out, choice.Stat)
	}
	return out
}
