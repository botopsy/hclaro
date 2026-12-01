package plan

import (
	"reflect"
	"sort"
)

// MoveSuggestion says that deleting From and creating To look like one renamed object. It
// carries addresses and fixed reason codes only; the attribute values it was scored from stay
// inside this package.
type MoveSuggestion struct {
	From       string   `json:"from"`
	To         string   `json:"to"`
	Type       string   `json:"type"`
	Confidence string   `json:"confidence"`
	Reasons    []string `json:"reasons"`
}

// Reason codes of a MoveSuggestion. The web UI words them; they never contain values.
const (
	ReasonIdentity   = "same_identity_attribute"
	ReasonAttributes = "most_attributes_equal"
	ReasonIndexAdded = "index_added"
	ReasonIndexGone  = "index_removed"
	ReasonIndex      = "index_changed"
	ReasonModule     = "moved_into_module"
	ReasonRenamed    = "renamed_in_module"
)

const (
	maxSuggestions = 50
	// highShare is the share of comparable top-level attributes that must be equal for a
	// high-confidence pair without an equal identity attribute; mediumShare for a medium one.
	highShare, mediumShare = 0.8, 0.6
	// identityShare is the share an equal identity attribute still needs: a bucket with the
	// same name but otherwise different settings is not offered as a rename.
	identityShare = 0.5
	// minCompared is how many attributes must be comparable for a share-only match.
	minCompared = 3
)

// identityAttributes are top-level attributes that name an object, so an equal value on both
// sides is strong evidence of one object.
var identityAttributes = map[string]bool{
	"name": true, "bucket": true, "identifier": true, "function_name": true, "cluster_name": true,
	"table_name": true, "queue_name": true, "topic_name": true, "domain_name": true, "repository_name": true,
	"db_name": true, "filename": true, "key": true, "display_name": true,
}

// suggestMoves pairs deleted and created objects of one type that look like the same object.
// Raw values are read here and nowhere else. A pair is offered only when each side is the
// other's unique best match, so ambiguity yields no suggestion.
func suggestMoves(raws []rawResourceChange) []MoveSuggestion {
	var dels, adds []rawResourceChange
	for _, r := range raws {
		if r.Mode != "managed" || r.Deposed != "" || r.Change.Importing != nil {
			continue
		}
		switch Classify(r.Change.Actions) {
		case Delete:
			dels = append(dels, r)
		case Create:
			if r.PreviousAddress == "" {
				adds = append(adds, r)
			}
		}
	}
	type pair struct {
		d, a       int
		score      float64
		confidence string
		reasons    []string
	}
	var pairs []pair
	bestD, bestA := map[int]float64{}, map[int]float64{}
	countD, countA := map[int]int{}, map[int]int{}
	for i, d := range dels {
		for j, a := range adds {
			if d.Type != a.Type || d.Provider != a.Provider || d.Address == a.Address {
				continue
			}
			score, conf, reasons := scoreMove(d, a)
			if conf == "" {
				continue
			}
			pairs = append(pairs, pair{i, j, score, conf, reasons})
			for _, side := range []struct {
				best  map[int]float64
				count map[int]int
				k     int
			}{{bestD, countD, i}, {bestA, countA, j}} {
				switch {
				case score > side.best[side.k]:
					side.best[side.k], side.count[side.k] = score, 1
				case score == side.best[side.k]:
					side.count[side.k]++
				}
			}
		}
	}
	out := []MoveSuggestion{}
	for _, p := range pairs {
		if p.score == bestD[p.d] && countD[p.d] == 1 && p.score == bestA[p.a] && countA[p.a] == 1 {
			out = append(out, MoveSuggestion{From: dels[p.d].Address, To: adds[p.a].Address, Type: dels[p.d].Type, Confidence: p.confidence, Reasons: p.reasons})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Confidence != out[j].Confidence {
			return out[i].Confidence == "high"
		}
		return out[i].From < out[j].From
	})
	if len(out) > maxSuggestions {
		out = out[:maxSuggestions]
	}
	return out
}

// scoreMove scores one delete/create pair. The confidence is "" when the pair is not offered.
func scoreMove(d, a rawResourceChange) (float64, string, []string) {
	before, _ := d.Change.Before.(map[string]any)
	after, _ := a.Change.After.(map[string]any)
	unknown, _ := a.Change.AfterUnknown.(map[string]any)
	beforeSens, _ := d.Change.BeforeSensitive.(map[string]any)
	afterSens, _ := a.Change.AfterSensitive.(map[string]any)
	compared, equal, identity := 0, 0, false
	for k, av := range after {
		bv, ok := before[k]
		if !ok || unknown[k] == true || beforeSens[k] == true || afterSens[k] == true || trivial(av) || trivial(bv) {
			continue
		}
		compared++
		if reflect.DeepEqual(av, bv) {
			equal++
			identity = identity || identityAttributes[k]
		}
	}
	if compared == 0 || equal == 0 {
		return 0, "", nil
	}
	share := float64(equal) / float64(compared)
	reasons := []string{}
	conf := ""
	switch {
	case identity && share >= identityShare:
		conf, reasons = "high", append(reasons, ReasonIdentity)
	case compared >= minCompared && share >= highShare:
		conf, reasons = "high", append(reasons, ReasonAttributes)
	case compared >= minCompared && share >= mediumShare:
		conf, reasons = "medium", append(reasons, ReasonAttributes)
	default:
		return 0, "", nil
	}
	score := share
	if identity {
		score += 1
	}
	switch {
	case d.Name == a.Name && d.Module == a.Module && d.Index == nil && a.Index != nil:
		reasons = append(reasons, ReasonIndexAdded)
		score += 0.1
	case d.Name == a.Name && d.Module == a.Module && d.Index != nil && a.Index == nil:
		reasons = append(reasons, ReasonIndexGone)
		score += 0.1
	case d.Name == a.Name && d.Module == a.Module && !reflect.DeepEqual(d.Index, a.Index):
		reasons = append(reasons, ReasonIndex)
		score += 0.1
	case d.Name == a.Name && d.Module != a.Module:
		reasons = append(reasons, ReasonModule)
		score += 0.1
	case d.Name != a.Name && d.Module == a.Module:
		reasons = append(reasons, ReasonRenamed)
		score += 0.05
	}
	return score, conf, reasons
}

// trivial values (null, empty string, empty collection) are equal on most objects and say nothing.
func trivial(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}
