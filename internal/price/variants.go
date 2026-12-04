package price

import (
	"fmt"
	"strconv"
	"strings"
)

const maxPriceVariants = 8

// VariantFilter narrows a lookup to one item state. Zero values mean the
// default variants for that item.
type VariantFilter struct {
	Rank       *int   `json:"rank,omitempty"`
	Subtype    string `json:"subtype,omitempty"`
	AmberStars *int   `json:"amber_stars,omitempty"`
	CyanStars  *int   `json:"cyan_stars,omitempty"`
	Charges    *int   `json:"charges,omitempty"`
}

func (f VariantFilter) explicit() bool {
	return f.Rank != nil || f.Subtype != "" || f.AmberStars != nil || f.CyanStars != nil || f.Charges != nil
}

type variantKey struct {
	rank    *int
	subtype string
	amber   *int
	cyan    *int
	charges *int
}

func (k variantKey) String() string {
	return rankKey(k.rank) + "|" + k.subtype + "|" + intKey(k.amber) + "|" + intKey(k.cyan) + "|" + intKey(k.charges)
}

func intKey(value *int) string {
	if value == nil {
		return ""
	}
	return strconv.Itoa(*value)
}

func orderKey(order marketOrder) variantKey {
	return variantKey{
		rank:    order.Rank,
		subtype: order.Subtype,
		amber:   order.AmberStars,
		cyan:    order.CyanStars,
		charges: order.Charges,
	}
}

func statisticKey(entry statisticEntry) variantKey {
	return variantKey{
		rank:    entry.ModRank,
		subtype: entry.Subtype,
		amber:   entry.AmberStars,
		cyan:    entry.CyanStars,
		charges: entry.Charges,
	}
}

func validateFilter(found item, filter VariantFilter) error {
	if filter.Rank != nil {
		if found.MaxRank == nil {
			return fmt.Errorf("%s does not use ranks", found.Name)
		}
		if *filter.Rank < 0 || *filter.Rank > *found.MaxRank {
			return fmt.Errorf("rank %d is out of range for %s", *filter.Rank, found.Name)
		}
	}
	if filter.Subtype != "" {
		if len(found.Subtypes) == 0 {
			return fmt.Errorf("%s does not use subtypes", found.Name)
		}
		if !containsString(found.Subtypes, filter.Subtype) {
			return fmt.Errorf("subtype %q is not valid for %s; use one of %s", filter.Subtype, found.Name, strings.Join(found.Subtypes, ", "))
		}
	}
	if filter.AmberStars != nil {
		if found.MaxAmberStars == nil {
			return fmt.Errorf("%s has no amber stars", found.Name)
		}
		if *filter.AmberStars < 0 || *filter.AmberStars > *found.MaxAmberStars {
			return fmt.Errorf("amber stars %d is out of range for %s", *filter.AmberStars, found.Name)
		}
	}
	if filter.CyanStars != nil {
		if found.MaxCyanStars == nil {
			return fmt.Errorf("%s has no cyan stars", found.Name)
		}
		if *filter.CyanStars < 0 || *filter.CyanStars > *found.MaxCyanStars {
			return fmt.Errorf("cyan stars %d is out of range for %s", *filter.CyanStars, found.Name)
		}
	}
	return nil
}

// candidateVariantKeys returns the variants to look up. Defaults are rank 0
// and max rank, every subtype the item supports, and fully filled sculptures.
func candidateVariantKeys(found item, filter VariantFilter) []variantKey {
	ranks := []*int{nil}
	if filter.Rank != nil {
		ranks = []*int{filter.Rank}
	} else if found.MaxRank != nil && *found.MaxRank > 0 {
		zero := 0
		max := *found.MaxRank
		ranks = []*int{&zero, &max}
	}

	subtypes := []string{""}
	if filter.Subtype != "" {
		subtypes = []string{filter.Subtype}
	} else if len(found.Subtypes) > 0 {
		subtypes = found.Subtypes
	}

	type starSet struct {
		amber *int
		cyan  *int
	}
	starSets := []starSet{{}}
	if filter.AmberStars != nil || filter.CyanStars != nil {
		starSets = []starSet{{filter.AmberStars, filter.CyanStars}}
	} else if found.MaxAmberStars != nil || found.MaxCyanStars != nil {
		var amber, cyan *int
		if found.MaxAmberStars != nil {
			value := *found.MaxAmberStars
			amber = &value
		}
		if found.MaxCyanStars != nil {
			value := *found.MaxCyanStars
			cyan = &value
		}
		starSets = []starSet{{amber, cyan}}
	}

	charges := []*int{nil}
	if filter.Charges != nil {
		charges = []*int{filter.Charges}
	}

	keys := make([]variantKey, 0, len(ranks)*len(subtypes)*len(starSets))
	for _, rank := range ranks {
		for _, subtype := range subtypes {
			for _, stars := range starSets {
				for _, charge := range charges {
					keys = append(keys, variantKey{
						rank:    rank,
						subtype: subtype,
						amber:   stars.amber,
						cyan:    stars.cyan,
						charges: charge,
					})
				}
			}
		}
	}
	return keys
}

func variantLabel(key variantKey) string {
	parts := make([]string, 0, 4)
	if key.subtype != "" {
		parts = append(parts, key.subtype)
	}
	if key.rank != nil {
		parts = append(parts, fmt.Sprintf("rank %d", *key.rank))
	}
	if key.amber != nil || key.cyan != nil {
		amber, cyan := 0, 0
		if key.amber != nil {
			amber = *key.amber
		}
		if key.cyan != nil {
			cyan = *key.cyan
		}
		parts = append(parts, fmt.Sprintf("%d amber %d cyan stars", amber, cyan))
	}
	if key.charges != nil {
		parts = append(parts, fmt.Sprintf("%d charges", *key.charges))
	}
	return strings.Join(parts, ", ")
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func rankKey(rank *int) string {
	if rank == nil {
		return "all"
	}
	return strconv.Itoa(*rank)
}
