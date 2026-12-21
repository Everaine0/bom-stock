package matching

import (
	"strings"
	"testing"
)

func hasCandidate(set map[string]struct{}, want string) bool {
	_, ok := set[want]
	return ok
}

func TestCanonicalCandidatesValues(t *testing.T) {
	tests := []struct {
		name string
		want []string
	}{
		{"1M", []string{"1000000Ω"}},
		{"1mΩ", []string{"0.001Ω"}},
		{"1000k", []string{"1000000Ω"}},
		{"1m", []string{"1000000Ω"}},
		{"10k", []string{"10000Ω"}},
		{"10kΩ", []string{"10000Ω"}},
		{"4R7", []string{"4.7Ω"}},
		{"4k7", []string{"4700Ω"}},
		{"2M2", []string{"2200000Ω"}},
		{"0.1uF", []string{"1e-07F"}},
		{"100nF", []string{"1e-07F"}},
		{"104", []string{"1e-07F", "100000Ω", "104Ω"}},
		{"10uH", []string{"1e-05H"}},
		{"1mF", []string{"0.001F"}},
	}
	for _, tc := range tests {
		cans := CanonicalCandidates(tc.name)
		for _, want := range tc.want {
			if !hasCandidate(cans, want) {
				t.Errorf("CanonicalCandidates(%q) = %v, missing %q", tc.name, cans, want)
			}
		}
	}
}

func TestCanonicalCandidatesMegaVsMilli(t *testing.T) {
	if hasCandidate(CanonicalCandidates("1mΩ"), "1000000Ω") {
		t.Fatal("1mΩ must not be treated as megaohm")
	}
	if hasCandidate(CanonicalCandidates("1M"), "0.001Ω") {
		t.Fatal("1M must not be treated as milliohm")
	}
	if !hasCandidate(CanonicalCandidates("1m"), "1000000Ω") {
		t.Fatal("bare lowercase m should be megaohm")
	}
}

func TestFootprintsMatch(t *testing.T) {
	tests := []struct {
		a, b  string
		ok    bool
		exact bool
	}{
		{"0603", "R0603", true, false},
		{"R0603", "0603", true, false},
		{"0603", "C0603", true, false},
		{"0603", "LED-0603", true, false},
		{"R0402_1", "R0402", true, false},
		{"R0603", "C0603", false, false},
		{"R0603", "r0603", true, true},
		{"", "R0603", true, false},
		{"0805", "0805", true, true},
	}
	for _, tc := range tests {
		ok, exact := FootprintsMatch(tc.a, tc.b)
		if ok != tc.ok || exact != tc.exact {
			t.Errorf("FootprintsMatch(%q,%q) = (%v,%v), want (%v,%v)", tc.a, tc.b, ok, exact, tc.ok, tc.exact)
		}
	}
}

func TestMatchRowPriorityAndFindBest(t *testing.T) {
	comps := []MatchTarget{
		{ID: 20, Name: "unrelated", Footprint: "0603"},
		{ID: 2, Name: "something", Footprint: "0603", Aliases: []string{"10K"}},
		{ID: 8, Name: "10k", Footprint: ""},
		{ID: 3, Name: "10k", Footprint: "0603"},
		{ID: 1, Name: "10k", Footprint: "0603"},
	}
	id, method := FindBestMatch("10k", "0603", comps)
	if id != 1 || method != "exact" {
		t.Fatalf("FindBestMatch = (%d,%q), want (1,exact)", id, method)
	}

	rank, exact, method := MatchRow("10k", "0603", comps[1])
	if rank != 2 || !exact || method != "alias" {
		t.Fatalf("alias match = (%d,%v,%q), want (2,true,alias)", rank, exact, method)
	}

	rank, exact, method = MatchRow("100nF", "", MatchTarget{ID: 9, Name: "0.1uF"})
	if rank != 1 || exact || method != "canonical" {
		t.Fatalf("canonical match = (%d,%v,%q), want (1,false,canonical)", rank, exact, method)
	}

	if id, _ := FindBestMatch("none", "", comps); id != 0 {
		t.Fatalf("unexpected match id %d", id)
	}
}

func TestFindBestDoesNotStopAtFirstMatch(t *testing.T) {
	comps := []MatchTarget{
		{ID: 1, Name: "x", Aliases: []string{"abc"}},
		{ID: 2, Name: "abc"},
	}
	id, method := FindBestMatch("abc", "", comps)
	if id != 2 || method != "exact" {
		t.Fatalf("FindBestMatch = (%d,%q), want exact later component", id, method)
	}
}

func TestGenAliases(t *testing.T) {
	capAliases := GenAliases("0.1uF", "电容")
	for _, want := range []string{"100000pf", "100nf", "104"} {
		if !contains(capAliases, want) {
			t.Errorf("cap aliases %v missing %q", capAliases, want)
		}
	}
	ufAliases := GenAliases("1uF", "电容")
	for _, want := range []string{"1000000pf", "1000nf", "1uf", "105"} {
		if !contains(ufAliases, want) {
			t.Errorf("1uF aliases %v missing %q", ufAliases, want)
		}
	}
	resAliases := GenAliases("10k", "电阻")
	for _, want := range []string{"10000Ω", "10k", "10kΩ"} {
		if !contains(resAliases, want) {
			t.Errorf("res aliases %v missing %q", resAliases, want)
		}
	}
	if got := GenAliases("4R7", "电阻"); !contains(got, "4.7Ω") || !contains(got, "4R7") {
		t.Errorf("4R7 aliases = %v", got)
	}
	indAliases := GenAliases("10uH", "电感")
	for _, want := range []string{"10000nH", "10uH"} {
		if !contains(indAliases, want) {
			t.Errorf("ind aliases %v missing %q", indAliases, want)
		}
	}
	if got := GenAliases("LM358", "IC"); len(got) != 0 {
		t.Errorf("IC aliases = %v, want empty", got)
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestInferCategory(t *testing.T) {
	tests := []struct {
		name, designator, want string
	}{
		{"10k", "R5", "电阻"},
		{"100nF", "C1", "电容"},
		{"10uH", "L1", "电感"},
		{"LM358", "U1", "IC"},
		{"unknown", "", "其他"},
		{"10k", "", "电阻"},
		{"100nF", "", "电容"},
		{"10uH", "", "电感"},
		{"S8050", "Q1", "晶体管"},
		{"LED_RED", "D1", "二极管"},
	}
	for _, tc := range tests {
		if got := InferCategory(tc.name, tc.designator); got != tc.want {
			t.Errorf("InferCategory(%q,%q) = %q, want %q", tc.name, tc.designator, got, tc.want)
		}
	}
}

func TestNorm(t *testing.T) {
	if a, b := Norm(" 10 KΩ "), Norm("10k"); a != b {
		t.Fatalf("Norm mismatch: %q vs %q", a, b)
	}
	if a, b := Norm("0.1µF"), Norm("0.1uF"); a != b {
		t.Fatalf("micro normalisation failed: %q vs %q", a, b)
	}
	if strings.Contains(Norm("100 ohm"), "ohm") {
		t.Fatal("ohm suffix not removed")
	}
}

func TestUnitEqMatch(t *testing.T) {
	tests := []struct {
		query, text string
		want        bool
	}{
		{"1k", "库存 1000 个", true},
		{"100nF", "0.1uF", true},
		{"1uF", "0.1uF/50V", false},
		{"1mΩ", "0.001Ω", true},
		{"10k", "R0603 10KΩ 电阻", true},
		{"2.2uH", "2u2 电感", false},
	}
	for _, tc := range tests {
		if got := UnitEqMatch(tc.query, tc.text); got != tc.want {
			t.Errorf("UnitEqMatch(%q,%q) = %v, want %v", tc.query, tc.text, got, tc.want)
		}
	}
}

func TestInferCategoryWithFootprint(t *testing.T) {
	tests := []struct {
		name, footprint, designator, want string
	}{
		{"0.1u", "C0603", "", "电容"},
		{"10k", "R0603", "", "电阻"},
		{"LED", "LED0603-RD", "", "LED"},
		{"10uH", "L1008", "", "电感"},
		{"PART", "RES0603", "", "电阻"},
		{"PART", "CAP-0805", "", "电容"},
		{"PART", "IND0805", "", "电感"},
		{"PART", "LED-0805", "", "LED"},
		{"LM358", "SOP-8", "U1", "IC"},
		{"unknown", "UNKNOWN-FP", "", "其他"},
	}
	for _, tc := range tests {
		if got := InferCategoryWithFootprint(tc.name, tc.footprint, tc.designator); got != tc.want {
			t.Errorf("InferCategoryWithFootprint(%q,%q,%q) = %q, want %q",
				tc.name, tc.footprint, tc.designator, got, tc.want)
		}
	}
}
