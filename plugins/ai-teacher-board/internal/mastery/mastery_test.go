package mastery

import (
	"testing"
	"time"
)

func TestConfidenceChangesKnowledgeEstimate(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	base := New("cpt", "概念")
	sureCorrect := Apply(base, Evidence{Correct: true, Confidence: "sure"}, now)
	guessCorrect := Apply(base, Evidence{Correct: true, Confidence: "guess"}, now)
	if sureCorrect.PKnown <= guessCorrect.PKnown {
		t.Fatalf("sure correct should teach more than a guess: sure=%v guess=%v", sureCorrect.PKnown, guessCorrect.PKnown)
	}
	sureWrong := Apply(base, Evidence{Correct: false, Confidence: "sure"}, now)
	guessWrong := Apply(base, Evidence{Correct: false, Confidence: "guess"}, now)
	if sureWrong.PKnown >= guessWrong.PKnown {
		t.Fatalf("confident mistake should lower mastery more: sure=%v guess=%v", sureWrong.PKnown, guessWrong.PKnown)
	}
	if len(sureWrong.Misconceptions) != 1 || sureWrong.Misconceptions[0] != "confident-error" {
		t.Fatalf("confident mistake was not recorded: %#v", sureWrong)
	}
}

func TestTwoConfidentCorrectAnswersClearMisconception(t *testing.T) {
	now := time.Now().UTC()
	state := Apply(New("cpt", "概念"), Evidence{Correct: false, Confidence: "sure"}, now)
	state = Apply(state, Evidence{Correct: true, Confidence: "sure"}, now)
	if len(state.Misconceptions) == 0 {
		t.Fatal("one correct answer cleared the misconception")
	}
	state = Apply(state, Evidence{Correct: true, Confidence: "sure"}, now)
	if len(state.Misconceptions) != 0 {
		t.Fatalf("two correct answers did not clear misconception: %#v", state.Misconceptions)
	}
}

func TestStagesAndRecommendation(t *testing.T) {
	if Stage(New("a", "a")) != "new" {
		t.Fatal("a new concept should have stage new")
	}
	weak := State{ConceptID: "a", PKnown: .2, Attempts: 2}
	if Stage(weak) != "weak" {
		t.Fatalf("weak stage = %s", Stage(weak))
	}
	mastered := State{ConceptID: "a", PKnown: .95, Attempts: 5, Correct: 5}
	if Stage(mastered) != "mastered" {
		t.Fatalf("mastered stage = %s", Stage(mastered))
	}
	if Recommendation([]State{{ConceptID: "a", PKnown: .3, Attempts: 1}}) != "remediate" {
		t.Fatal("weak concept should recommend remediation")
	}
	if Recommendation([]State{mastered}) != "advance" {
		t.Fatal("mastered concept should allow advancing")
	}
}
