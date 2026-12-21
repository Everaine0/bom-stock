// Package matching implements component name/footprint equivalence rules.
package matching

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const numPattern = `[0-9]+(?:\.[0-9]+)?`

var (
	capRe = regexp.MustCompile(`(?i)(` + numPattern + `)(p|n|u|m)f`)
	indRe = regexp.MustCompile(`(?i)(` + numPattern + `)(n|u|m)h`)

	milliOhmRe = regexp.MustCompile(`^(` + numPattern + `)m(?:Ω|Ω|ω|ohm|r|R)$`)
	megaOhmRe  = regexp.MustCompile(`^(` + numPattern + `)(?:M|[mM][eE][gG])(?:Ω|Ω|ω|ohm)?$`)
	bareMegaRe = regexp.MustCompile(`^(` + numPattern + `)m$`)
	kiloOhmRe  = regexp.MustCompile(`^(` + numPattern + `)(?:k|K)(?:Ω|Ω|ω|ohm)?$`)
	ohmRe      = regexp.MustCompile(`^(` + numPattern + `)(?:r|R)?(?:Ω|Ω|ω|ohm)?$`)

	shorthandRRe = regexp.MustCompile(`^(\d+)[rR](\d+)$`)
	shorthandKRe = regexp.MustCompile(`^(\d+)[kK](\d+)$`)
	shorthandMRe = regexp.MustCompile(`^(\d+)[mM](\d+)$`)

	eiaRe     = regexp.MustCompile(`^\d{3,4}$`)
	variantRe = regexp.MustCompile(`_\d+$`)
	smdRe     = regexp.MustCompile(`^(?:r|c|l|f|led-)(0201|0402|0603|0805|1206|1210|1812|2010|2512)$`)

	aliasParseRe = regexp.MustCompile(`^(\d+\.?\d*)(p|n|u|m)f$`)
	indParseRe   = regexp.MustCompile(`^(\d+\.?\d*)(n|u|m)h$`)
	resParseRe   = regexp.MustCompile(`^(\d+\.?\d*)(k|meg|m)?(?:Ω|ω|ohm)?$`)
	resRParseRe  = regexp.MustCompile(`^(\d+)r(\d+)$`)

	unitTokenRe = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?[A-Za-zΩΩω]*`)

	footResRe = regexp.MustCompile(`^r(0201|0402|0603|0805|1206|1210|2010|2512)`)
	footCapRe = regexp.MustCompile(`^c(0201|0402|0603|0805|1206|1210|1812|2512)`)
	footIndRe = regexp.MustCompile(`^l(0201|0402|0603|0805|1008|1206|1210|2512)`)
)

var smdSizes = map[string]struct{}{
	"0201": {}, "0402": {}, "0603": {}, "0805": {}, "1206": {},
	"1210": {}, "1812": {}, "2010": {}, "2512": {},
}

// MatchTarget is the minimal component information needed for matching.
type MatchTarget struct {
	ID        int64
	Name      string
	Footprint string
	Aliases   []string
}

// Norm normalises a name for comparison.
func Norm(s string) string {
	t := strings.TrimSpace(s)
	t = strings.ToLower(t)
	t = strings.ReplaceAll(t, " ", "")
	t = strings.ReplaceAll(t, "\u3000", "")
	t = strings.ReplaceAll(t, "µ", "u")
	t = strings.ReplaceAll(t, "μ", "u")
	t = strings.ReplaceAll(t, "欧姆", "")
	t = strings.ReplaceAll(t, "欧", "")
	t = strings.ReplaceAll(t, "ohm", "")
	for _, ch := range []string{"Ω", "Ω", "ω"} {
		t = strings.ReplaceAll(t, ch, "")
	}
	return t
}

// FootprintsMatch compares two footprint strings. The exact flag is true only
// when both normalised strings are identical; a blank side matches for
// backward compatibility.
func FootprintsMatch(a, b string) (ok bool, exact bool) {
	na, nb := Norm(a), Norm(b)
	if na == "" || nb == "" {
		return true, false
	}
	if na == nb {
		return true, true
	}
	if variantRe.ReplaceAllString(na, "") == variantRe.ReplaceAllString(nb, "") {
		return true, false
	}
	isBare := func(s string) bool {
		_, hit := smdSizes[s]
		return hit
	}
	if isBare(na) && smdRe.MatchString(nb) {
		return true, false
	}
	if isBare(nb) && smdRe.MatchString(na) {
		return true, false
	}
	return false, false
}

func canonValue(v float64, unit string) string {
	return strconv.FormatFloat(v, 'g', 10, 64) + unit
}

func addCandidate(out map[string]struct{}, v float64, unit string) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	out[canonValue(v, unit)] = struct{}{}
}

func parseFloat(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// CanonicalCandidates converts a value/name into every possible canonical
// representation. Case is inspected before lower-casing so that `M` (mega) and
// `mΩ`/`mR` (milli) do not collide.
func CanonicalCandidates(name string) map[string]struct{} {
	out := map[string]struct{}{}
	t := strings.TrimSpace(name)
	t = strings.ReplaceAll(t, " ", "")
	t = strings.ReplaceAll(t, "\u3000", "")
	t = strings.ReplaceAll(t, "µ", "u")
	t = strings.ReplaceAll(t, "μ", "u")
	if t == "" {
		return out
	}

	if m := capRe.FindStringSubmatch(t); m != nil {
		if v, ok := parseFloat(m[1]); ok {
			mult := map[string]float64{"p": 1e-12, "n": 1e-9, "u": 1e-6, "m": 1e-3}[strings.ToLower(m[2])]
			addCandidate(out, v*mult, "F")
		}
	}

	if m := indRe.FindStringSubmatch(t); m != nil {
		if v, ok := parseFloat(m[1]); ok {
			mult := map[string]float64{"n": 1e-9, "u": 1e-6, "m": 1e-3}[strings.ToLower(m[2])]
			addCandidate(out, v*mult, "H")
		}
	}

	if m := milliOhmRe.FindStringSubmatch(t); m != nil {
		if v, ok := parseFloat(m[1]); ok {
			addCandidate(out, v*1e-3, "Ω")
		}
	}
	if m := megaOhmRe.FindStringSubmatch(t); m != nil {
		if v, ok := parseFloat(m[1]); ok {
			addCandidate(out, v*1e6, "Ω")
		}
	}
	for _, re := range []*regexp.Regexp{bareMegaRe, kiloOhmRe, ohmRe} {
		if m := re.FindStringSubmatch(t); m != nil {
			if v, ok := parseFloat(m[1]); ok {
				switch re {
				case bareMegaRe:
					addCandidate(out, v*1e6, "Ω")
				case kiloOhmRe:
					addCandidate(out, v*1e3, "Ω")
				default:
					addCandidate(out, v, "Ω")
				}
			}
		}
	}

	for _, re := range []*regexp.Regexp{shorthandRRe, shorthandKRe, shorthandMRe} {
		if m := re.FindStringSubmatch(t); m != nil {
			whole, ok1 := parseFloat(m[1])
			frac, ok2 := parseFloat("0." + m[2])
			if !ok1 || !ok2 {
				continue
			}
			v := whole + frac
			switch re {
			case shorthandRRe:
				addCandidate(out, v, "Ω")
			case shorthandKRe:
				addCandidate(out, v*1e3, "Ω")
			default:
				addCandidate(out, v*1e6, "Ω")
			}
		}
	}

	if eiaRe.MatchString(t) {
		n, err := strconv.Atoi(t)
		if err == nil {
			mantissa := n / 10
			exponent := n % 10
			value := float64(mantissa)
			for i := 0; i < exponent; i++ {
				value *= 10
			}
			addCandidate(out, value*1e-12, "F")
			addCandidate(out, value, "Ω")
			addCandidate(out, float64(n), "Ω")
		}
	}

	return out
}

func parseAliases(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var aliases []string
	if err := json.Unmarshal([]byte(raw), &aliases); err != nil {
		return nil
	}
	return aliases
}

// MatchRow compares one BOM row against one component.
func MatchRow(bomName, bomFoot string, comp MatchTarget) (rank int, exactFoot bool, method string) {
	ok, exact := FootprintsMatch(bomFoot, comp.Footprint)
	if !ok {
		return 0, false, ""
	}
	exactFoot = exact

	bn := Norm(bomName)
	if bn != "" && bn == Norm(comp.Name) {
		return 3, exactFoot, "exact"
	}
	for _, alias := range comp.Aliases {
		if bn != "" && Norm(alias) == bn {
			return 2, exactFoot, "alias"
		}
	}

	bcan := CanonicalCandidates(bomName)
	if len(bcan) > 0 {
		if overlaps(bcan, CanonicalCandidates(comp.Name)) {
			return 1, exactFoot, "canonical"
		}
		for _, alias := range comp.Aliases {
			if overlaps(bcan, CanonicalCandidates(alias)) {
				return 1, exactFoot, "canonical"
			}
		}
	}
	return 0, false, ""
}

func overlaps(a, b map[string]struct{}) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	for k := range a {
		if _, ok := b[k]; ok {
			return true
		}
	}
	return false
}

// FindBestMatch scans every component, preferring exact > alias > canonical,
// then an exact footprint, then the lowest id.
func FindBestMatch(bomName, bomFoot string, comps []MatchTarget) (id int64, method string) {
	bestRank := 0
	bestExact := false
	bestID := int64(math.MaxInt64)
	for _, c := range comps {
		rank, exact, how := MatchRow(bomName, bomFoot, c)
		if rank == 0 {
			continue
		}
		better := rank > bestRank ||
			(rank == bestRank && exact && !bestExact) ||
			(rank == bestRank && exact == bestExact && c.ID < bestID)
		if better {
			bestRank, bestExact, bestID, method = rank, exact, c.ID, how
		}
	}
	if bestRank == 0 {
		return 0, ""
	}
	if method == "" {
		method = "none"
	}
	return bestID, method
}

var designatorCategories = []struct {
	prefix string
	cat    string
}{
	{"LED", "LED"},
	{"SW", "开关"},
	{"CN", "连接器"},
	{"BT", "电池"},
	{"TP", "测试点"},
	{"R", "电阻"},
	{"C", "电容"},
	{"L", "电感"},
	{"U", "IC"},
	{"D", "二极管"},
	{"Q", "晶体管"},
	{"J", "连接器"},
	{"P", "连接器"},
	{"X", "晶振"},
	{"Y", "晶振"},
	{"CR", "晶振"},
	{"F", "保险丝"},
	{"T", "变压器"},
	{"B", "电池"},
	{"K", "开关"},
	{"M", "电机"},
	{"E", "其他"},
}

// InferCategory guesses a component category from designator then value unit.
func InferCategory(name, designator string) string {
	d := Norm(designator)
	if d != "" {
		for _, entry := range designatorCategories {
			if len(entry.prefix) > 1 && strings.HasPrefix(d, strings.ToLower(entry.prefix)) {
				return entry.cat
			}
		}
		if ch := d[0]; ch >= 'a' && ch <= 'z' {
			for _, entry := range designatorCategories {
				if len(entry.prefix) == 1 && strings.ToLower(entry.prefix) == string(ch) {
					return entry.cat
				}
			}
		}
	}
	for candidate := range CanonicalCandidates(name) {
		switch {
		case strings.HasSuffix(candidate, "Ω"):
			return "电阻"
		case strings.HasSuffix(candidate, "F"):
			return "电容"
		case strings.HasSuffix(candidate, "H"):
			return "电感"
		}
	}
	return "其他"
}

// InferCategoryWithFootprint guesses a component category from name, designator,
// and footprint.
func InferCategoryWithFootprint(name, footprint, designator string) string {
	if cat := InferCategory(name, designator); cat != "其他" {
		return cat
	}
	nf := Norm(footprint)
	switch {
	case strings.HasPrefix(nf, "led"):
		return "LED"
	case footResRe.MatchString(nf) || strings.HasPrefix(nf, "res"):
		return "电阻"
	case footCapRe.MatchString(nf) || strings.HasPrefix(nf, "cap"):
		return "电容"
	case footIndRe.MatchString(nf) || strings.HasPrefix(nf, "ind"):
		return "电感"
	}
	return "其他"
}

type parsedUnit struct {
	kind string
	base float64
}

func parseNumUnit(value string) *parsedUnit {
	t := strings.ToLower(strings.TrimSpace(value))
	t = strings.ReplaceAll(t, "μ", "u")
	t = strings.ReplaceAll(t, "µ", "u")
	t = strings.ReplaceAll(t, " ", "")
	if t == "" {
		return nil
	}
	if m := aliasParseRe.FindStringSubmatch(t); m != nil {
		if v, ok := parseFloat(m[1]); ok {
			return &parsedUnit{kind: "cap", base: v * map[string]float64{"p": 1, "n": 1e3, "u": 1e6, "m": 1e9}[m[2]]}
		}
	}
	if m := indParseRe.FindStringSubmatch(t); m != nil {
		if v, ok := parseFloat(m[1]); ok {
			return &parsedUnit{kind: "ind", base: v * map[string]float64{"n": 1, "u": 1e3, "m": 1e6}[m[2]]}
		}
	}
	if m := resParseRe.FindStringSubmatch(t); m != nil {
		if v, ok := parseFloat(m[1]); ok {
			prefix := m[2]
			base := v
			switch prefix {
			case "k":
				base = v * 1e3
			case "m", "meg":
				base = v * 1e6
			}
			return &parsedUnit{kind: "res", base: base}
		}
	}
	if m := resRParseRe.FindStringSubmatch(t); m != nil {
		if whole, ok1 := parseFloat(m[1]); ok1 {
			if frac, ok2 := parseFloat("0." + m[2]); ok2 {
				return &parsedUnit{kind: "res", base: whole + frac}
			}
		}
	}
	return nil
}

func tidyFloat(n float64) string {
	s := strconv.FormatFloat(n, 'f', 10, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

func eia3(base float64) string {
	n := math.Round(base)
	if n <= 0 {
		return ""
	}
	exp := int(math.Floor(math.Log10(n))) - 1
	mant := n / math.Pow(10, float64(exp))
	if mant < 10 || mant >= 100 || exp < 0 || exp > 9 {
		return ""
	}
	mm := math.Round(mant)
	if math.Abs(mant-mm) > 1e-6 {
		return ""
	}
	return strconv.Itoa(int(mm)) + strconv.Itoa(exp)
}

// GenAliases generates equivalent value aliases for capacitors, resistors and
// inductors. Other categories return an empty slice.
func GenAliases(value, category string) []string {
	if category != "电容" && category != "电阻" && category != "电感" {
		return []string{}
	}
	p := parseNumUnit(value)
	if p == nil {
		return []string{}
	}
	out := []string{}
	add := func(s string) {
		if s == "" {
			return
		}
		for _, existing := range out {
			if existing == s {
				return
			}
		}
		out = append(out, s)
	}

	switch p.kind {
	case "cap":
		pf := p.base
		add(tidyFloat(pf) + "pf")
		if math.Mod(pf, 1e3) == 0 {
			add(tidyFloat(pf/1e3) + "nf")
		}
		if math.Mod(pf, 1e6) == 0 {
			add(tidyFloat(pf/1e6) + "uf")
		}
		if math.Mod(pf, 1e9) == 0 {
			add(tidyFloat(pf/1e9) + "mf")
		}
		add(eia3(pf))
	case "res":
		ohm := p.base
		add(tidyFloat(ohm) + "Ω")
		if math.Mod(ohm, 1e3) == 0 && math.Mod(ohm, 1e6) != 0 {
			add(tidyFloat(ohm/1e3) + "k")
			add(tidyFloat(ohm/1e3) + "kΩ")
		}
		if math.Mod(ohm, 1e6) == 0 {
			add(tidyFloat(ohm/1e6) + "M")
			add(tidyFloat(ohm/1e6) + "MΩ")
		}
		if ohm > 0 && ohm < 10 && math.Mod(math.Round(ohm*1000), 1000) != 0 {
			s := tidyFloat(math.Round(ohm*1000) / 1000)
			if ip := strings.IndexByte(s, '.'); ip > 0 && len(s)-ip-1 <= 3 {
				add(s[:ip] + "R" + s[ip+1:])
			}
		}
	case "ind":
		nh := p.base
		add(tidyFloat(nh) + "nH")
		if math.Mod(nh, 1e3) == 0 {
			add(tidyFloat(nh/1e3) + "uH")
		}
		if math.Mod(nh, 1e6) == 0 {
			add(tidyFloat(nh/1e6) + "mH")
		}
	}
	return out
}

// UnitEqMatch reports whether the query value has a canonical form that
// appears among the tokens of text.
func UnitEqMatch(query, text string) bool {
	q := CanonicalCandidates(query)
	if len(q) == 0 {
		return false
	}
	for _, token := range unitTokenRe.FindAllString(text, -1) {
		if overlaps(q, CanonicalCandidates(token)) {
			return true
		}
	}
	return false
}
