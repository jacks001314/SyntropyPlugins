package flashcard

import (
	"strings"
	"testing"
)

func TestValidateBatchAssignsUniqueIDsWhenOmitted(t *testing.T) {
	first := []Card{{Front: "a", Back: "b"}, {Front: "c", Back: "d"}}
	second := []Card{{Front: "e", Back: "f"}}
	if err := ValidateBatch(first); err != nil {
		t.Fatalf("first batch: %v", err)
	}
	if err := ValidateBatch(second); err != nil {
		t.Fatalf("second batch: %v", err)
	}
	seen := map[string]bool{}
	for _, card := range append(first, second...) {
		if card.ID == "" || seen[card.ID] {
			t.Fatalf("card id not unique: %#v", card.ID)
		}
		if !strings.HasPrefix(card.ID, "card-") {
			t.Fatalf("unexpected id prefix: %q", card.ID)
		}
		seen[card.ID] = true
	}
}
