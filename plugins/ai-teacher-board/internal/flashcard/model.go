// Package flashcard defines durable spaced-repetition cards.
package flashcard

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

type Card struct {
	ID           string    `json:"id,omitempty"`
	CourseID     string    `json:"courseId,omitempty"`
	LessonID     string    `json:"lessonId,omitempty"`
	ConceptID    string    `json:"conceptId,omitempty"`
	Front        string    `json:"front"`
	Back         string    `json:"back"`
	Ease         float64   `json:"ease,omitempty"`
	IntervalDays int       `json:"intervalDays,omitempty"`
	Reps         int       `json:"reps,omitempty"`
	Lapses       int       `json:"lapses,omitempty"`
	DueAt        time.Time `json:"dueAt,omitempty"`
	CreatedAt    time.Time `json:"createdAt,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt,omitempty"`
}

func (c *Card) Normalize() error {
	c.ID = clean(c.ID, 120)
	c.CourseID = clean(c.CourseID, 120)
	c.LessonID = clean(c.LessonID, 120)
	c.ConceptID = clean(c.ConceptID, 120)
	c.Front = clean(c.Front, 2000)
	c.Back = clean(c.Back, 8000)
	if c.Front == "" || c.Back == "" {
		return errors.New("flashcard front and back are required")
	}
	if c.Ease == 0 {
		c.Ease = 2.5
	}
	if c.Ease < 1.3 {
		c.Ease = 1.3
	}
	if c.Ease > 3.2 {
		c.Ease = 3.2
	}
	if c.IntervalDays < 0 {
		c.IntervalDays = 0
	}
	if c.IntervalDays > 3650 {
		c.IntervalDays = 3650
	}
	if c.Reps < 0 {
		c.Reps = 0
	}
	if c.Lapses < 0 {
		c.Lapses = 0
	}
	return nil
}

func Review(card Card, rating int, now time.Time) Card {
	rating = clamp(rating, 0, 3)
	card.Reps += 1
	if rating == 0 {
		card.Lapses += 1
		card.Ease = math.Max(1.3, card.Ease-0.2)
		card.IntervalDays = 0
		card.DueAt = now.Add(10 * time.Minute)
		card.UpdatedAt = now
		return card
	}
	if rating == 1 {
		card.Ease = math.Max(1.3, card.Ease-0.15)
	} else if rating == 3 {
		card.Ease = math.Min(3.2, card.Ease+0.15)
	}
	switch {
	case card.Reps == 1:
		card.IntervalDays = 1
	case card.Reps == 2:
		card.IntervalDays = 3
	default:
		factor := card.Ease
		if rating == 1 {
			factor = math.Max(1.2, factor-0.35)
		}
		card.IntervalDays = int(math.Round(math.Max(1, float64(card.IntervalDays)*factor)))
	}
	card.DueAt = now.AddDate(0, 0, card.IntervalDays)
	card.UpdatedAt = now
	return card
}

func ValidateBatch(cards []Card) error {
	if len(cards) == 0 || len(cards) > 120 {
		return fmt.Errorf("create between 1 and 120 flashcards")
	}
	seen := map[string]struct{}{}
	for index := range cards {
		if err := cards[index].Normalize(); err != nil {
			return fmt.Errorf("flashcard %d: %w", index+1, err)
		}
		if cards[index].ID == "" {
			id, err := newCardID()
			if err != nil {
				return fmt.Errorf("flashcard %d: generate id: %w", index+1, err)
			}
			cards[index].ID = id
		}
		if _, duplicate := seen[cards[index].ID]; duplicate {
			return fmt.Errorf("duplicate flashcard id %q", cards[index].ID)
		}
		seen[cards[index].ID] = struct{}{}
	}
	return nil
}

func clean(value string, limit int) string {
	value = strings.TrimSpace(value)
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}

func clamp(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func newCardID() (string, error) {
	random := make([]byte, 10)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return "card-" + hex.EncodeToString(random), nil
}
