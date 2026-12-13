// Package lesson defines the durable teaching model used by the isolated plugin.
package lesson

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const SchemaVersion = 1

var (
	maxSteps = 200
	opTypes  = map[string]struct{}{
		"title": {}, "h": {}, "p": {}, "note": {}, "math": {}, "list": {},
		"table": {}, "code": {}, "mark": {}, "col": {}, "page": {}, "svg": {},
	}
	allowedSVGElements = map[string]struct{}{
		"svg": {}, "g": {}, "title": {}, "line": {}, "polyline": {}, "polygon": {},
		"circle": {}, "rect": {}, "path": {}, "text": {}, "tspan": {},
	}
	allowedSVGAttributes = map[string]struct{}{
		"xmlns": {}, "viewBox": {}, "width": {}, "height": {}, "x": {}, "y": {},
		"x1": {}, "y1": {}, "x2": {}, "y2": {}, "cx": {}, "cy": {}, "r": {},
		"rx": {}, "ry": {}, "points": {}, "d": {}, "fill": {}, "stroke": {},
		"stroke-width": {}, "stroke-linecap": {}, "stroke-linejoin": {},
		"stroke-dasharray": {}, "opacity": {}, "fill-opacity": {},
		"stroke-opacity": {}, "font-size": {}, "font-family": {}, "font-weight": {},
		"text-anchor": {}, "dominant-baseline": {}, "transform": {},
	}
	safeSVGPath = regexp.MustCompile(`^[A-Za-z0-9+\-.,\s]*$`)
)

type Concept struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Source struct {
	Label      string `json:"label"`
	Reference  string `json:"reference,omitempty"`
	PageNumber int    `json:"pageNumber,omitempty"`
}

type Aside struct {
	AnchorStepID string `json:"anchorStepId"`
	Kind         string `json:"kind,omitempty"`
}

type Op struct {
	Type    string     `json:"type"`
	Text    string     `json:"text,omitempty"`
	TeX     string     `json:"tex,omitempty"`
	Caption string     `json:"caption,omitempty"`
	Code    string     `json:"code,omitempty"`
	Items   []string   `json:"items,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
	SVG     string     `json:"svg,omitempty"`
	Ordered bool       `json:"ordered,omitempty"`
	At      int        `json:"at,omitempty"`
}

type Check struct {
	ID          string   `json:"id,omitempty"`
	Kind        string   `json:"kind"`
	Prompt      string   `json:"prompt"`
	Options     []string `json:"options,omitempty"`
	Answer      any      `json:"answer,omitempty"`
	Tolerance   float64  `json:"tolerance,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	Rubric      []string `json:"rubric,omitempty"`
	Difficulty  int      `json:"difficulty,omitempty"`
	Hints       []string `json:"hints,omitempty"`
	Explanation string   `json:"explanation,omitempty"`
	ConceptIDs  []string `json:"conceptIds,omitempty"`
}

type Step struct {
	ID         string   `json:"id"`
	Title      string   `json:"title,omitempty"`
	Say        string   `json:"say"`
	Source     string   `json:"source,omitempty"`
	Goal       int      `json:"goal,omitempty"`
	ConceptIDs []string `json:"conceptIds,omitempty"`
	Ops        []Op     `json:"ops"`
	Aside      *Aside   `json:"aside,omitempty"`
	Check      *Check   `json:"check,omitempty"`
}

type Lesson struct {
	ID               string    `json:"id,omitempty"`
	IdempotencyKey   string    `json:"idempotencyKey,omitempty"`
	Title            string    `json:"title"`
	CourseID         string    `json:"courseId,omitempty"`
	UnitID           string    `json:"unitId,omitempty"`
	LectureID        string    `json:"lectureId,omitempty"`
	OutlineLessonID  string    `json:"outlineLessonId,omitempty"`
	CourseTitle      string    `json:"courseTitle,omitempty"`
	UnitTitle        string    `json:"unitTitle,omitempty"`
	Summary          string    `json:"summary,omitempty"`
	Language         string    `json:"language,omitempty"`
	Level            string    `json:"level,omitempty"`
	Kind             string    `json:"kind,omitempty"`
	Depth            string    `json:"depth,omitempty"`
	EstimatedMinutes int       `json:"estimatedMinutes,omitempty"`
	Tags             []string  `json:"tags,omitempty"`
	Objectives       []string  `json:"objectives,omitempty"`
	Concepts         []Concept `json:"concepts,omitempty"`
	Sources          []Source  `json:"sources,omitempty"`
	Steps            []Step    `json:"steps"`
	SourceFormat     string    `json:"sourceFormat,omitempty"`
	CreatedAt        time.Time `json:"createdAt,omitempty"`
	UpdatedAt        time.Time `json:"updatedAt,omitempty"`
}

func NewID(prefix string) (string, error) {
	random := make([]byte, 10)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return prefix + "-" + hex.EncodeToString(random), nil
}

func (l *Lesson) Normalize() error {
	l.ID = clean(l.ID, 120)
	l.Title = clean(l.Title, 300)
	if l.Title == "" {
		return errors.New("lesson title is required")
	}
	l.CourseID = clean(l.CourseID, 120)
	l.UnitID = clean(l.UnitID, 120)
	l.LectureID = clean(l.LectureID, 120)
	l.OutlineLessonID = clean(l.OutlineLessonID, 120)
	l.CourseTitle = clean(l.CourseTitle, 300)
	l.UnitTitle = clean(l.UnitTitle, 300)
	l.Summary = clean(l.Summary, 1600)
	l.Language = clean(l.Language, 32)
	if l.Language == "" {
		l.Language = "zh-CN"
	}
	l.IdempotencyKey = clean(l.IdempotencyKey, 160)
	l.Level = clean(l.Level, 64)
	l.Kind = strings.ToLower(clean(l.Kind, 32))
	if l.Kind == "" {
		l.Kind = "lesson"
	}
	switch l.Kind {
	case "lesson", "remedial", "review", "challenge":
	default:
		return fmt.Errorf("unsupported lesson kind %q", l.Kind)
	}
	l.Depth = strings.ToLower(clean(l.Depth, 32))
	switch l.Depth {
	case "", "intuition", "definition", "derivation", "application", "extension":
	default:
		return fmt.Errorf("unsupported lesson depth %q", l.Depth)
	}
	if l.EstimatedMinutes < 0 {
		l.EstimatedMinutes = 0
	}
	if l.EstimatedMinutes > 240 {
		l.EstimatedMinutes = 240
	}
	l.Tags = cleanList(l.Tags, 24, 80)
	l.Objectives = cleanList(l.Objectives, 16, 600)
	l.Concepts = cleanConcepts(l.Concepts)
	l.Sources = cleanSources(l.Sources)
	l.SourceFormat = clean(l.SourceFormat, 120)
	if len(l.Steps) == 0 || len(l.Steps) > maxSteps {
		return fmt.Errorf("lesson requires between 1 and %d steps", maxSteps)
	}
	seenSteps := map[string]struct{}{}
	seenChecks := map[string]struct{}{}
	for stepIndex := range l.Steps {
		step := &l.Steps[stepIndex]
		step.ID = clean(step.ID, 120)
		if step.ID == "" {
			step.ID = fmt.Sprintf("step-%d", stepIndex+1)
		}
		if _, duplicate := seenSteps[step.ID]; duplicate {
			return fmt.Errorf("duplicate lesson step %q", step.ID)
		}
		seenSteps[step.ID] = struct{}{}
		step.Title = clean(step.Title, 300)
		step.Say = clean(step.Say, 6000)
		if step.Say == "" {
			return fmt.Errorf("step %q requires teaching text", step.ID)
		}
		step.Source = clean(step.Source, 1200)
		step.ConceptIDs = cleanList(step.ConceptIDs, 16, 120)
		if step.Goal < 0 {
			step.Goal = 0
		}
		if len(step.Ops) > 48 {
			step.Ops = step.Ops[:48]
		}
		for opIndex := range step.Ops {
			if err := normalizeOp(&step.Ops[opIndex]); err != nil {
				return fmt.Errorf("step %q operation %d: %w", step.ID, opIndex+1, err)
			}
		}
		if step.Aside != nil {
			step.Aside.AnchorStepID = clean(step.Aside.AnchorStepID, 120)
			step.Aside.Kind = clean(step.Aside.Kind, 32)
			if step.Aside.AnchorStepID == "" {
				return fmt.Errorf("step %q aside requires an anchor step", step.ID)
			}
			if step.Aside.Kind == "" {
				step.Aside.Kind = "question"
			}
		}
		if step.Check != nil {
			if err := normalizeCheck(step.Check, stepIndex); err != nil {
				return fmt.Errorf("step %q check: %w", step.ID, err)
			}
			if _, duplicate := seenChecks[step.Check.ID]; duplicate {
				return fmt.Errorf("duplicate check id %q", step.Check.ID)
			}
			seenChecks[step.Check.ID] = struct{}{}
		}
	}
	return nil
}

func normalizeOp(op *Op) error {
	op.Type = strings.ToLower(clean(op.Type, 32))
	if _, ok := opTypes[op.Type]; !ok {
		return fmt.Errorf("unsupported operation %q", op.Type)
	}
	op.Text = clean(op.Text, 6000)
	op.TeX = clean(op.TeX, 6000)
	if op.Type == "math" && op.TeX == "" {
		op.TeX = op.Text
	}
	op.Caption = clean(op.Caption, 600)
	op.Code = clean(op.Code, 12000)
	op.Items = cleanList(op.Items, 40, 1200)
	if len(op.Rows) > 32 {
		op.Rows = op.Rows[:32]
	}
	for row := range op.Rows {
		if len(op.Rows[row]) > 16 {
			op.Rows[row] = op.Rows[row][:16]
		}
		for cell := range op.Rows[row] {
			op.Rows[row][cell] = clean(op.Rows[row][cell], 700)
		}
	}
	if op.Type == "svg" {
		op.SVG = clean(op.SVG, 120000)
		if err := validateSVG(op.SVG); err != nil {
			return err
		}
	}
	if op.At < 0 {
		op.At = 0
	}
	return nil
}

func normalizeCheck(check *Check, stepIndex int) error {
	check.Kind = strings.ToLower(clean(check.Kind, 32))
	switch check.Kind {
	case "choice", "blank", "number", "short", "work":
	default:
		return fmt.Errorf("unsupported check kind %q", check.Kind)
	}
	check.ID = clean(check.ID, 120)
	if check.ID == "" {
		check.ID = fmt.Sprintf("check-%d", stepIndex+1)
	}
	check.Prompt = clean(check.Prompt, 2000)
	if check.Prompt == "" {
		return errors.New("check prompt is required")
	}
	check.Options = cleanList(check.Options, 12, 600)
	check.Unit = clean(check.Unit, 32)
	check.Rubric = cleanList(check.Rubric, 8, 600)
	check.Hints = cleanList(check.Hints, 6, 1200)
	check.Explanation = clean(check.Explanation, 3000)
	check.ConceptIDs = cleanList(check.ConceptIDs, 16, 120)
	if check.Difficulty < 1 {
		check.Difficulty = 1
	}
	if check.Difficulty > 5 {
		check.Difficulty = 5
	}
	if check.Tolerance < 0 {
		check.Tolerance = 0
	}
	if check.Kind == "choice" && len(check.Options) < 2 {
		return errors.New("choice checks require at least two options")
	}
	if (check.Kind == "choice" || check.Kind == "blank" || check.Kind == "number") && answerCount(check.Answer) == 0 {
		return errors.New("check answer is required")
	}
	if check.Kind == "choice" {
		for _, optionIndex := range numericCandidates(check.Answer) {
			if optionIndex < 0 || optionIndex >= len(check.Options) {
				return fmt.Errorf("choice answer index %d is outside the option list", optionIndex)
			}
		}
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

func cleanList(values []string, max, limit int) []string {
	if len(values) > max {
		values = values[:max]
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = clean(value, limit); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func cleanSources(values []Source) []Source {
	if len(values) > 24 {
		values = values[:24]
	}
	result := make([]Source, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value.Label = clean(value.Label, 300)
		value.Reference = clean(value.Reference, 1200)
		if value.Label == "" && value.Reference == "" {
			continue
		}
		if value.Label == "" {
			value.Label = value.Reference
		}
		key := value.Label + "\x00" + value.Reference
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		if value.PageNumber < 0 {
			value.PageNumber = 0
		}
		result = append(result, value)
	}
	return result
}

func cleanConcepts(values []Concept) []Concept {
	if len(values) > 80 {
		values = values[:80]
	}
	result := make([]Concept, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value.ID = clean(value.ID, 120)
		value.Label = clean(value.Label, 300)
		if value.ID == "" {
			continue
		}
		if _, duplicate := seen[value.ID]; duplicate {
			continue
		}
		seen[value.ID] = struct{}{}
		if value.Label == "" {
			value.Label = value.ID
		}
		result = append(result, value)
	}
	return result
}

func answerCount(answer any) int {
	switch value := answer.(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			return 1
		}
	case float64, float32, int, int64, json.Number:
		return 1
	case []any:
		return len(value)
	case []string:
		return len(value)
	}
	return 0
}

func numericCandidates(answer any) []int {
	var result []int
	add := func(value any) {
		switch candidate := value.(type) {
		case float64:
			if candidate >= 0 && candidate == float64(int(candidate)) {
				result = append(result, int(candidate))
			}
		case int:
			result = append(result, candidate)
		case json.Number:
			if number, err := candidate.Int64(); err == nil && number >= 0 {
				result = append(result, int(number))
			}
		}
	}
	add(answer)
	if values, ok := answer.([]any); ok {
		for _, value := range values {
			add(value)
		}
	}
	return result
}

func validateSVG(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("SVG content is required")
	}
	if len(value) > 120000 {
		return errors.New("SVG exceeds the size limit")
	}
	decoder := xml.NewDecoder(strings.NewReader(value))
	foundRoot := false
	depth := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid SVG: %w", err)
		}
		switch item := token.(type) {
		case xml.StartElement:
			depth++
			name := strings.ToLower(item.Name.Local)
			if !foundRoot {
				if name != "svg" {
					return errors.New("SVG must have an svg root element")
				}
				foundRoot = true
			}
			if _, allowed := allowedSVGElements[name]; !allowed {
				return fmt.Errorf("SVG element %q is not allowed", name)
			}
			for _, attribute := range item.Attr {
				attrName := attribute.Name.Local
				if strings.HasPrefix(strings.ToLower(attrName), "on") || strings.EqualFold(attrName, "href") {
					return fmt.Errorf("SVG attribute %q is not allowed", attrName)
				}
				if _, allowed := allowedSVGAttributes[attrName]; !allowed {
					return fmt.Errorf("SVG attribute %q is not allowed", attrName)
				}
				lowerValue := strings.ToLower(attribute.Value)
				if strings.Contains(lowerValue, "javascript:") || strings.Contains(lowerValue, "data:") || strings.Contains(lowerValue, "url(") {
					return errors.New("SVG attribute contains an active resource")
				}
				if attrName == "d" && !safeSVGPath.MatchString(attribute.Value) {
					return errors.New("SVG path data contains unsupported characters")
				}
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(item)) != "" {
				return errors.New("SVG text is outside the root element")
			}
		case xml.Comment:
			// Comments are inert and are accepted by the browser image decoder.
		case xml.ProcInst, xml.Directive:
			return errors.New("SVG processing instructions are not allowed")
		}
	}
	if !foundRoot || depth != 0 {
		return errors.New("SVG document is incomplete")
	}
	return nil
}
