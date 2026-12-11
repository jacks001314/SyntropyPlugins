// Package mastery turns assessment evidence into durable concept strength.
// It uses Bayesian knowledge tracing with confidence and hint adjustments so a
// lucky guess counts for little and a confident mistake stays visible.
package mastery

import (
	"math"
	"strings"
	"time"
)

type State struct {
	ConceptID      string    `json:"conceptId"`
	Label          string    `json:"label"`
	PKnown         float64   `json:"pKnown"`
	Attempts       int       `json:"attempts"`
	Correct        int       `json:"correct"`
	Streak         int       `json:"streak"`
	Fragile        int       `json:"fragile"`
	Misconceptions []string  `json:"misconceptions,omitempty"`
	LastSeen       time.Time `json:"lastSeen,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt,omitempty"`
}

type Evidence struct {
	Correct    bool
	Confidence string
	HintsUsed  int
}

const (
	pInitial = 0.20
	pTransit = 0.15
	pSlip    = 0.10
	pGuess   = 0.20
)

func New(conceptID, label string) State {
	if strings.TrimSpace(label) == "" {
		label = conceptID
	}
	return State{ConceptID: conceptID, Label: label, PKnown: pInitial}
}

func Apply(state State, evidence Evidence, now time.Time) State {
	if state.ConceptID == "" {
		state = New("", "")
	}
	state = clone(state)
	slip := pSlip
	guess := pGuess
	switch evidence.Confidence {
	case "guess":
		guess = 0.50
	case "unsure":
		guess = 0.32
	case "sure":
		slip = 0.05
	}
	hints := evidence.HintsUsed
	if hints < 0 {
		hints = 0
	}
	if hints > 5 {
		hints = 5
	}
	guess += float64(hints) * 0.08
	slip = clamp(slip, 0.01, 0.40)
	guess = clamp(guess, 0.05, 0.65)

	prior := clamp(state.PKnown, 0.01, 0.99)
	pCorrect := prior*(1-slip) + (1-prior)*guess
	posteriorIfCorrect := prior * (1 - slip) / pCorrect
	posteriorIfWrong := prior * slip / (1 - pCorrect)
	posterior := posteriorIfWrong
	if evidence.Correct {
		posterior = posteriorIfCorrect
	}
	state.PKnown = round4(clamp(posterior+(1-posterior)*pTransit, 0.01, 0.99))
	state.Attempts++
	if evidence.Correct {
		state.Correct++
		state.Streak++
		if evidence.Confidence == "unsure" || evidence.Confidence == "guess" {
			state.Fragile++
		}
		if state.Streak >= 2 && evidence.Confidence != "guess" {
			state.Misconceptions = nil
		}
	} else {
		state.Streak = 0
		if evidence.Confidence == "sure" {
			state.Misconceptions = prependUnique(state.Misconceptions, "confident-error")
		}
	}
	state.LastSeen = now.UTC()
	state.UpdatedAt = now.UTC()
	return state
}

func Percent(state State) int {
	return int(math.Round(clamp(state.PKnown, 0, 1) * 100))
}

func Stage(state State) string {
	if state.Attempts == 0 {
		return "new"
	}
	switch percent := Percent(state); {
	case percent >= 90:
		return "mastered"
	case percent >= 70:
		return "proficient"
	case percent >= 40:
		return "learning"
	default:
		return "weak"
	}
}

func Recommendation(states []State) string {
	if len(states) == 0 {
		return "continue"
	}
	for _, state := range states {
		if len(state.Misconceptions) > 0 && state.PKnown < 0.9 {
			return "remediate"
		}
	}
	for _, state := range states {
		if state.Attempts > 0 && state.PKnown < 0.4 {
			return "remediate"
		}
	}
	for _, state := range states {
		if state.PKnown < 0.7 || state.Fragile > state.Correct/2 {
			return "review"
		}
	}
	return "advance"
}

func clone(state State) State {
	state.Misconceptions = append([]string(nil), state.Misconceptions...)
	return state
}

func prependUnique(values []string, value string) []string {
	result := []string{value}
	for _, existing := range values {
		if existing != value {
			result = append(result, existing)
		}
	}
	if len(result) > 10 {
		result = result[:10]
	}
	return result
}

func clamp(value, minimum, maximum float64) float64 {
	return math.Min(maximum, math.Max(minimum, value))
}

func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}
