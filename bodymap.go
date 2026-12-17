package main

// The body map on the Medical page: a see-through figure with a numbered dot
// for each condition on the claim list, placed by body region and side. The
// region comes from words in the condition's name, so it needs no setup and
// follows renames. A condition with no body region (a general one) still gets
// its number in the key, just no dot.

import (
	"strings"
	"unicode"
)

type bodyPoint struct{ X, Y float64 }

// bodyRegion is one place on the figure. Paired regions give the patient's
// right side; the left side mirrors it. The figure faces you, so the
// patient's right is on your left.
type bodyRegion struct {
	keys   []string // a word starting with one of these, or a phrase with a space
	at     bodyPoint
	paired bool
	both   bool // with no side named, mark both sides (hearing, ears)
}

// bodyRegions is checked in order and the first match wins, so a more specific
// region (radiculopathy) comes before a broader one (back).
var bodyRegions = []bodyRegion{
	{keys: []string{"migraine", "headache", "tbi", "brain", "concussion", "mental", "anxiety", "adhd", "ptsd", "depress", "insomnia", "cognitive", "bipolar"}, at: bodyPoint{100, 30}},
	{keys: []string{"tinnitus", "hearing", "ear", "vestibular", "vertigo", "meniere"}, at: bodyPoint{72, 38}, paired: true, both: true},
	{keys: []string{"eye", "vision", "visual"}, at: bodyPoint{93, 32}, paired: true, both: true},
	{keys: []string{"sinus", "rhinitis", "nose", "nasal"}, at: bodyPoint{100, 42}},
	{keys: []string{"sleep apnea", "apnea", "throat", "airway"}, at: bodyPoint{100, 58}},
	{keys: []string{"neck", "cervical"}, at: bodyPoint{100, 74}},
	{keys: []string{"shoulder", "rotator"}, at: bodyPoint{66, 90}, paired: true},
	{keys: []string{"elbow"}, at: bodyPoint{52, 150}, paired: true},
	{keys: []string{"wrist", "hand", "finger", "carpal", "thumb"}, at: bodyPoint{38, 226}, paired: true},
	{keys: []string{"heart", "cardiac", "hypertension", "arrhythmia"}, at: bodyPoint{112, 116}},
	{keys: []string{"lung", "asthma", "respiratory", "copd", "bronch"}, at: bodyPoint{88, 116}},
	{keys: []string{"thoracic", "upper back"}, at: bodyPoint{100, 98}},
	{keys: []string{"radiculopathy", "sciatica", "thigh"}, at: bodyPoint{84, 262}, paired: true},
	{keys: []string{"lumbar", "low back", "lower back", "back", "spine", "spinal"}, at: bodyPoint{100, 190}},
	{keys: []string{"gerd", "reflux", "stomach", "ibs", "bowel", "abdom", "hernia", "gastr"}, at: bodyPoint{100, 160}},
	{keys: []string{"hip", "fai", "trochanteric"}, at: bodyPoint{76, 218}, paired: true},
	{keys: []string{"hypogonad", "testosterone", "erectile", "urinary", "bladder", "prostate", "kidney"}, at: bodyPoint{100, 214}},
	{keys: []string{"knee", "patell", "menisc"}, at: bodyPoint{86, 312}, paired: true},
	{keys: []string{"ankle"}, at: bodyPoint{87, 408}, paired: true},
	{keys: []string{"foot", "feet", "plantar", "pes", "toe", "mtp", "morton", "onychomycosis", "phalanx", "heel", "bunion", "hallux"}, at: bodyPoint{86, 428}, paired: true},
	{keys: []string{"varicose", "venous", "leg", "shin", "calf"}, at: bodyPoint{86, 360}, paired: true},
}

type BodyDot struct {
	N       int
	X, Y    float64
	Name    string
	Percent int
	Rated   bool
	New     bool    // found in the records by the latest analysis
	Delay   float64 // seconds before a new dot pops in, one after another
	Animate bool
}

type BodyKey struct {
	N       int
	Name    string
	Percent int
	Rated   bool
	New     bool
	Placed  bool
}

type BodyMap struct {
	Dots []BodyDot
	Key  []BodyKey
	New  int
}

func nameWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// regionFor finds the body region for a condition name and which sides to
// mark: -1 the patient's right, 1 the left, 0 the middle.
func regionFor(name string) (bodyRegion, []int, bool) {
	words := nameWords(name)
	flat := " " + strings.Join(words, " ") + " "
	has := func(w string) bool {
		for _, x := range words {
			if x == w {
				return true
			}
		}
		return false
	}
	for _, rg := range bodyRegions {
		hit := false
		for _, k := range rg.keys {
			if strings.Contains(k, " ") {
				hit = hit || strings.Contains(flat, " "+k)
				continue
			}
			for _, w := range words {
				hit = hit || strings.HasPrefix(w, k)
			}
		}
		if !hit {
			continue
		}
		if !rg.paired {
			return rg, []int{0}, true
		}
		left, right := has("left"), has("right")
		switch {
		case has("bilateral") || has("both") || (left && right):
			return rg, []int{-1, 1}, true
		case left:
			return rg, []int{1}, true
		case right:
			return rg, []int{-1}, true
		case rg.both:
			return rg, []int{-1, 1}, true
		default:
			return rg, []int{0}, true
		}
	}
	return bodyRegion{}, nil, false
}

// clusterOffsets spread dots that land on the same spot. A dot on one side
// spreads away from the middle of the body (sideOffsets, mirrored on the
// left), so it never runs into the middle or the other side.
var clusterOffsets = []bodyPoint{{0, 0}, {16, 0}, {-16, 0}, {0, -16}, {16, -16}, {-16, -16}, {0, 16}, {16, 16}, {-16, 16}, {32, 0}, {-32, 0}}
var sideOffsets = []bodyPoint{{0, 0}, {-16, 0}, {0, -16}, {-16, -16}, {-32, 0}, {0, 16}, {-16, 16}, {-32, -16}, {-32, 16}}

func bodyMap(conds []Condition, an *ClaimAnalysis, justAnalyzed bool) BodyMap {
	var bm BodyMap
	used := map[bodyPoint]int{}
	for i, c := range conds {
		k := BodyKey{N: i + 1, Name: c.Name}
		if an != nil {
			for _, it := range an.Items {
				if sameCondition(it.Name, c.Name) {
					k.Percent, k.Rated, k.New = it.Percent, true, it.New
					break
				}
			}
		}
		if k.New {
			bm.New++
		}
		rg, sides, ok := regionFor(c.Name)
		for _, side := range sides {
			p := rg.at
			switch {
			case side == 1:
				p.X = 200 - p.X
			case side == 0 && rg.paired:
				p.X = 100
			}
			off := clusterOffsets[used[p]%len(clusterOffsets)]
			if p.X != 100 {
				off = sideOffsets[used[p]%len(sideOffsets)]
				if p.X > 100 {
					off.X = -off.X
				}
			}
			used[p]++
			d := BodyDot{N: k.N, X: p.X + off.X, Y: p.Y + off.Y, Name: c.Name, Percent: k.Percent, Rated: k.Rated, New: k.New}
			if justAnalyzed && k.New {
				d.Animate, d.Delay = true, 0.6+0.35*float64(bm.New-1)
			}
			bm.Dots = append(bm.Dots, d)
		}
		k.Placed = ok
		bm.Key = append(bm.Key, k)
	}
	return bm
}
