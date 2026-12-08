package riven

import (
	"testing"
)

func TestStaticWeapons(t *testing.T) {
	weapons := StaticWeapons("Soma Prime", "")
	if len(weapons) != 1 || weapons[0].Class != Rifle {
		t.Fatalf("Soma Prime = %+v", weapons)
	}
	if weapons[0].IPS == "" {
		t.Fatal("Soma Prime should have IPS data")
	}
	weapons = StaticWeapons("Vinquibus (melee)", Melee)
	if len(weapons) != 1 || weapons[0].Class != Melee {
		t.Fatalf("Vinquibus (melee) = %+v", weapons)
	}
	if got := StaticWeapons("Vinquibus", Rifle); len(got) != 1 || got[0].Class != Rifle {
		t.Fatalf("Vinquibus rifle = %+v", got)
	}
	if got := StaticWeapons("Ack & Brunt", Melee); len(got) != 1 {
		t.Fatalf("Ack & Brunt = %+v", got)
	}
}

func TestClassForItem(t *testing.T) {
	cases := []struct {
		category string
		itemType string
		want     Class
		ok       bool
	}{
		{"Primary", "Rifle", Rifle, true},
		{"Primary", "Shotgun", Shotgun, true},
		{"Primary", "Pistol", Pistol, true},
		{"Secondary", "Pistol", Pistol, true},
		{"Melee", "Melee", Melee, true},
		{"Arch-Gun", "Arch-Gun", Archgun, true},
		{"Arch-Melee", "Arch-Melee", "", false},
		{"Mods", "Rifle", "", false},
	}
	for _, c := range cases {
		got, ok := ClassForItem(c.category, c.itemType)
		if got != c.want || ok != c.ok {
			t.Errorf("ClassForItem(%q, %q) = %q, %v; want %q, %v", c.category, c.itemType, got, ok, c.want, c.ok)
		}
	}
}

func TestNormalizeNameVariants(t *testing.T) {
	cases := map[string]string{
		"MK1-Braton":        "mk1 braton",
		"Mk1-Braton":        "mk1 braton",
		"Ack & Brunt":       "ack and brunt",
		"Vinquibus (melee)": "vinquibus (melee)",
		"Ax-52":             "ax 52",
	}
	for raw, want := range cases {
		if got := NormalizeName(raw); got != want {
			t.Errorf("NormalizeName(%q) = %q, want %q", raw, got, want)
		}
	}
}
