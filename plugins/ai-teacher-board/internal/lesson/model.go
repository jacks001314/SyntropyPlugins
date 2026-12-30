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
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const SchemaVersion = 1

var (
	maxSteps = 200
	opTypes  = map[string]struct{}{
		"title": {}, "h": {}, "p": {}, "note": {}, "math": {}, "list": {},
		"table": {}, "code": {}, "mark": {}, "col": {}, "page": {}, "svg": {},
		"chart": {}, "plot": {}, "anim": {}, "missing": {}, "empty": {},
	}
	allowedSVGElements = map[string]struct{}{
		"svg": {}, "g": {}, "title": {}, "line": {}, "polyline": {}, "polygon": {},
		"circle": {}, "rect": {}, "path": {}, "text": {}, "tspan": {},
		"ellipse": {}, "defs": {}, "marker": {}, "lineargradient": {}, "radialgradient": {},
		"stop": {}, "clippath": {}, "mask": {}, "pattern": {}, "desc": {}, "textpath": {},
	}
	allowedSVGAttributes = map[string]struct{}{
		"xmlns": {}, "viewbox": {}, "width": {}, "height": {}, "x": {}, "y": {},
		"x1": {}, "y1": {}, "x2": {}, "y2": {}, "cx": {}, "cy": {}, "r": {},
		"rx": {}, "ry": {}, "points": {}, "d": {}, "fill": {}, "stroke": {},
		"stroke-width": {}, "stroke-linecap": {}, "stroke-linejoin": {},
		"stroke-dasharray": {}, "stroke-dashoffset": {}, "stroke-miterlimit": {},
		"opacity": {}, "fill-opacity": {}, "stroke-opacity": {}, "fill-rule": {}, "clip-rule": {},
		"font-size": {}, "font-family": {}, "font-weight": {}, "font-style": {},
		"text-anchor": {}, "dominant-baseline": {}, "alignment-baseline": {},
		"letter-spacing": {}, "text-decoration": {}, "dx": {}, "dy": {}, "rotate": {},
		"transform": {}, "marker-start": {}, "marker-mid": {}, "marker-end": {},
		"refx": {}, "refy": {}, "markerwidth": {}, "markerheight": {}, "markerunits": {}, "orient": {},
		"offset": {}, "stop-color": {}, "stop-opacity": {}, "gradientunits": {}, "gradienttransform": {},
		"fx": {}, "fy": {}, "id": {}, "clip-path": {}, "mask": {}, "preserveaspectratio": {},
		"vector-effect": {}, "patternunits": {}, "patterncontentunits": {}, "startoffset": {},
		"textlength": {}, "lengthadjust": {}, "href": {}, "xlink:href": {},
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
	ID      string     `json:"id,omitempty"`
	Type    string     `json:"type"`
	Text    string     `json:"text,omitempty"`
	TeX     string     `json:"tex,omitempty"`
	Caption string     `json:"caption,omitempty"`
	Code    string     `json:"code,omitempty"`
	Items   []string   `json:"items,omitempty"`
	Head    []string   `json:"head,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
	SVG     string     `json:"svg,omitempty"`
	Ordered bool       `json:"ordered,omitempty"`
	Tone    string     `json:"tone,omitempty"`
	Ref     string     `json:"ref,omitempty"`
	Style   string     `json:"style,omitempty"`
	Lang    string     `json:"lang,omitempty"`
	At      int        `json:"at,omitempty"`
	// Of and Formula describe a figure that could not be drawn. MissingFigure
	// on the DSH board keeps the caption and intended formula in place.
	Of      string `json:"of,omitempty"`
	Formula string `json:"formula,omitempty"`
	// Rich board figures aligned with DSH: chart (data), plot (formulas),
	// anim (sandboxed HTML animation). Stored as raw validated JSON so the
	// plugin keeps the author's shape while the browser renders it exactly.
	Chart json.RawMessage `json:"chart,omitempty"`
	Plot  json.RawMessage `json:"plot,omitempty"`
	Anim  json.RawMessage `json:"anim,omitempty"`
	// T accepts DSH's alternate op type field ("t") during decoding.
	T string `json:"t,omitempty"`
}

// UnmarshalJSON accepts both the plugin's own op shape ({"type":...}) and
// DSH's shorthand ({"t":...}). Chart, plot and anim ops are kept whole as raw
// JSON because their fields are read directly by the browser renderer.
func (op *Op) UnmarshalJSON(data []byte) error {
	type plain Op
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*op = Op(decoded)
	if op.Type == "" && op.T != "" {
		op.Type = op.T
	}
	op.T = ""
	op.Type = strings.ToLower(strings.TrimSpace(op.Type))
	// DSH writes math as {"t":"math","tex":"..."}, while other model runs
	// emit {"type":"math","latex":"..."} or {"formula":"..."}. Accept all of
	// them so a real formula is never dropped into an empty math block.
	if op.Type == "math" && strings.TrimSpace(op.TeX) == "" {
		var extra struct {
			LaTeX   string `json:"latex"`
			Formula string `json:"formula"`
			Math    string `json:"math"`
		}
		if json.Unmarshal(data, &extra) == nil {
			switch {
			case strings.TrimSpace(extra.LaTeX) != "":
				op.TeX = extra.LaTeX
			case strings.TrimSpace(extra.Formula) != "":
				op.TeX = extra.Formula
			case strings.TrimSpace(extra.Math) != "":
				op.TeX = extra.Math
			}
		}
	}
	// DSH uses "rows" together with "head" (or "columns"). Store the header
	// as the first row so the existing table renderer keeps working.
	if len(op.Head) == 0 {
		var extra struct {
			Columns []string `json:"columns"`
		}
		if json.Unmarshal(data, &extra) == nil {
			op.Head = extra.Columns
		}
	}
	switch op.Type {
	case "chart":
		if len(op.Chart) == 0 {
			op.Chart = append(json.RawMessage(nil), data...)
		}
	case "plot":
		if len(op.Plot) == 0 {
			op.Plot = append(json.RawMessage(nil), data...)
		}
	case "anim":
		if len(op.Anim) == 0 {
			op.Anim = append(json.RawMessage(nil), data...)
		}
	}
	return nil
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

// UnmarshalJSON accepts DSH check shapes as well as the plugin's own shape.
// DSH writes options as [{"id":"a","text":"..."}] and answers as option ids
// (for choice) or arrays of ids (for multi), while the browser answers with
// 0-based option indexes. Resolve those ids/texts to stable indexes at decode
// time so both classroom checks and imported practice sets grade consistently.
func (c *Check) UnmarshalJSON(data []byte) error {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	optionsRaw := probe["options"]
	delete(probe, "options")
	clean, err := json.Marshal(probe)
	if err != nil {
		return err
	}
	type plain Check
	var decoded plain
	if err := json.Unmarshal(clean, &decoded); err != nil {
		return err
	}
	*c = Check(decoded)
	if c.Kind == "" {
		var extra struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(data, &extra) == nil {
			c.Kind = extra.Type
		}
	}
	if c.Prompt == "" {
		var extra struct {
			Question string `json:"question"`
		}
		if json.Unmarshal(data, &extra) == nil {
			c.Prompt = extra.Question
		}
	}
	c.Kind = strings.ToLower(strings.TrimSpace(c.Kind))
	if len(optionsRaw) > 0 && string(optionsRaw) != "null" {
		options, ids, err := parseOptionList(optionsRaw)
		if err != nil {
			return err
		}
		c.Options = options
		c.Answer = ResolveOptionAnswer(c.Answer, c.Options, ids, c.Kind == "multi")
	}
	return nil
}

// parseOptionList accepts both ["text"] and DSH's [{id,text,label,name}].
func parseOptionList(raw json.RawMessage) ([]string, []string, error) {
	var plain []string
	if err := json.Unmarshal(raw, &plain); err == nil {
		return plain, nil, nil
	}
	var objects []struct {
		ID    string `json:"id"`
		Text  string `json:"text"`
		Label string `json:"label"`
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(raw, &objects); err != nil {
		return nil, nil, fmt.Errorf("invalid options: %w", err)
	}
	options := make([]string, 0, len(objects))
	ids := make([]string, 0, len(objects))
	for _, item := range objects {
		text := strings.TrimSpace(item.Text)
		if text == "" {
			text = strings.TrimSpace(item.Label)
		}
		if text == "" {
			text = strings.TrimSpace(item.Name)
		}
		if text == "" {
			text = strings.TrimSpace(item.Value)
		}
		if text == "" {
			text = strings.TrimSpace(item.ID)
		}
		if text == "" {
			continue
		}
		options = append(options, text)
		ids = append(ids, strings.TrimSpace(item.ID))
	}
	return options, ids, nil
}

// ResolveOptionAnswer converts a DSH option id/letter/text or an array of
// them into the 0-based index form used by the UI. Unknown values are kept so
// validation can still report a clear error.
func ResolveOptionAnswer(answer any, options []string, ids []string, multi bool) any {
	if answer == nil || len(options) == 0 {
		return answer
	}
	resolveOne := func(value any) (any, bool) {
		switch typed := value.(type) {
		case float64:
			if typed >= 0 && typed == float64(int(typed)) && int(typed) < len(options) {
				return int(typed), true
			}
		case float32:
			number := float64(typed)
			if number >= 0 && number == float64(int(number)) && int(number) < len(options) {
				return int(number), true
			}
		case int:
			if typed >= 0 && typed < len(options) {
				return typed, true
			}
		case int64:
			if typed >= 0 && int(typed) < len(options) {
				return int(typed), true
			}
		case json.Number:
			if number, err := typed.Int64(); err == nil && number >= 0 && int(number) < len(options) {
				return int(number), true
			}
		case string:
			text := strings.TrimSpace(typed)
			if text == "" {
				return value, false
			}
			for index, id := range ids {
				if id != "" && strings.EqualFold(id, text) {
					return index, true
				}
			}
			for index, option := range options {
				if strings.EqualFold(strings.TrimSpace(option), text) {
					return index, true
				}
			}
			if parsed, err := strconv.Atoi(text); err == nil {
				if parsed >= 0 && parsed < len(options) {
					return parsed, true
				}
			}
			if runes := []rune(strings.ToLower(text)); len(runes) == 1 && runes[0] >= 'a' && runes[0] <= 'z' {
				index := int(runes[0] - 'a')
				if index < len(options) {
					return index, true
				}
			}
		}
		return value, false
	}
	if multi {
		var values []any
		switch typed := answer.(type) {
		case []any:
			values = typed
		case []string:
			for _, item := range typed {
				values = append(values, item)
			}
		case []int:
			for _, item := range typed {
				values = append(values, item)
			}
		case string:
			for _, part := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == '，' || r == ';' || r == '；' || unicode.IsSpace(r) }) {
				values = append(values, part)
			}
		default:
			values = []any{answer}
		}
		result := make([]any, 0, len(values))
		seen := map[int]struct{}{}
		for _, item := range values {
			resolved, ok := resolveOne(item)
			if !ok {
				result = append(result, item)
				continue
			}
			index, _ := resolved.(int)
			if _, duplicate := seen[index]; duplicate {
				continue
			}
			seen[index] = struct{}{}
			result = append(result, index)
		}
		return result
	}
	resolved, ok := resolveOne(answer)
	if ok {
		return resolved
	}
	return answer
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
	seenOps := map[string]struct{}{}
	opCounter := 0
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
		keptOps := make([]Op, 0, len(step.Ops))
		for opIndex := range step.Ops {
			if err := normalizeOp(&step.Ops[opIndex]); err != nil {
				return fmt.Errorf("step %q operation %d: %w", step.ID, opIndex+1, err)
			}
			op := &step.Ops[opIndex]
			// A math/chart/plot/anim op with no usable payload is dropped instead
			// of leaving an empty placeholder in the board flow.
			if op.Type == "empty" {
				continue
			}
			opCounter++
			if op.Type != "mark" {
				if op.ID == "" {
					op.ID = fmt.Sprintf("op-%d", opCounter)
				}
				for {
					if _, duplicate := seenOps[op.ID]; !duplicate {
						break
					}
					opCounter++
					op.ID = fmt.Sprintf("op-%d", opCounter)
				}
				seenOps[op.ID] = struct{}{}
			}
			keptOps = append(keptOps, *op)
		}
		// Marks decorate an earlier operation. Resolve them after every op in
		// the lesson has a stable id, then drop orphan marks instead of
		// rendering a stray paragraph.
		for index := range keptOps {
			mark := &keptOps[index]
			if mark.Type != "mark" {
				continue
			}
			if _, ok := seenOps[mark.Ref]; !ok {
				mark.Type = "empty"
				continue
			}
			if mark.ID == "" {
				mark.ID = fmt.Sprintf("mark-%d", index+1)
			}
			for {
				if _, duplicate := seenOps[mark.ID]; !duplicate {
					break
				}
				opCounter++
				mark.ID = fmt.Sprintf("mark-%d", opCounter)
			}
			seenOps[mark.ID] = struct{}{}
		}
		step.Ops = step.Ops[:0]
		for _, op := range keptOps {
			if op.Type != "empty" {
				step.Ops = append(step.Ops, op)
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
	// A mathematical op with no formula at all is noise the model sometimes
	// emits on a step that is carried by the narration. Downgrade it to a
	// harmless placeholder instead of rendering an empty formula block.
	if op.Type == "math" && strings.TrimSpace(op.TeX) == "" {
		op.Type = "empty"
		op.Text = ""
	}
	if op.Type == "chart" || op.Type == "plot" || op.Type == "anim" {
		raw := map[string]json.RawMessage{"chart": op.Chart, "plot": op.Plot, "anim": op.Anim}
		payload := raw[op.Type]
		if len(payload) == 0 {
			op.Type = "empty"
			op.Text = ""
			return nil
		}
		if len(payload) > 64000 {
			return fmt.Errorf("%s figure is too large", op.Type)
		}
		var probe map[string]any
		if err := json.Unmarshal(payload, &probe); err != nil {
			return fmt.Errorf("invalid %s figure: %w", op.Type, err)
		}
	}
	op.ID = clean(op.ID, 120)
	if op.Type == "missing" {
		op.Of = strings.ToLower(clean(op.Of, 24))
		if op.Of == "" {
			op.Of = "figure"
		}
		op.Caption = clean(op.Caption, 600)
		op.Formula = clean(op.Formula, 600)
		op.Text = ""
		op.ID = clean(op.ID, 120)
		return nil
	}
	if op.Type == "mark" {
		op.Style = strings.ToLower(clean(op.Style, 24))
		if op.Style != "circle" && op.Style != "box" && op.Style != "underline" {
			op.Style = "underline"
		}
		op.Ref = clean(op.Ref, 120)
		op.Text = ""
	}
	op.Caption = clean(op.Caption, 600)
	op.Code = clean(op.Code, 12000)
	op.Items = cleanList(op.Items, 40, 1200)
	op.Head = cleanList(op.Head, 16, 700)
	if len(op.Head) > 0 {
		rows := make([][]string, 0, len(op.Rows)+1)
		rows = append(rows, op.Head)
		rows = append(rows, op.Rows...)
		op.Rows = rows
		op.Head = nil
	}
	op.Tone = strings.ToLower(clean(op.Tone, 24))
	op.Ref = clean(op.Ref, 120)
	op.Style = strings.ToLower(clean(op.Style, 24))
	op.Lang = strings.ToLower(clean(op.Lang, 32))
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

// ValidateOperation lets generation/import paths test an op before deciding to
// keep it or replace an invalid figure with a labelled missing placeholder.
func ValidateOperation(op *Op) error {
	copied := *op
	if err := normalizeOp(&copied); err != nil {
		return err
	}
	*op = copied
	return nil
}

func normalizeCheck(check *Check, stepIndex int) error {
	check.Kind = strings.ToLower(clean(check.Kind, 32))
	switch check.Kind {
	case "choice", "multi", "blank", "number", "short", "work":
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
	if (check.Kind == "choice" || check.Kind == "multi") && len(check.Options) < 2 {
		return errors.New("choice and multi checks require at least two options")
	}
	if (check.Kind == "choice" || check.Kind == "multi" || check.Kind == "blank" || check.Kind == "number") && answerCount(check.Answer) == 0 {
		return errors.New("check answer is required")
	}
	if check.Kind == "choice" || check.Kind == "multi" {
		check.Answer = ResolveOptionAnswer(check.Answer, check.Options, nil, check.Kind == "multi")
		if check.Kind == "choice" {
			if answerCount(check.Answer) != 1 {
				return errors.New("choice checks require exactly one answer")
			}
			for _, optionIndex := range numericCandidates(check.Answer) {
				if optionIndex < 0 || optionIndex >= len(check.Options) {
					return fmt.Errorf("choice answer index %d is outside the option list", optionIndex)
				}
			}
		} else {
			if answerCount(check.Answer) < 2 {
				return errors.New("multi checks require at least two answers")
			}
			for _, optionIndex := range numericCandidates(check.Answer) {
				if optionIndex < 0 || optionIndex >= len(check.Options) {
					return fmt.Errorf("multi answer index %d is outside the option list", optionIndex)
				}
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
				if strings.HasPrefix(strings.ToLower(attrName), "on") {
					return fmt.Errorf("SVG attribute %q is not allowed", attrName)
				}
				attrLower := strings.ToLower(attrName)
				if _, allowed := allowedSVGAttributes[attrLower]; !allowed {
					return fmt.Errorf("SVG attribute %q is not allowed", attrName)
				}
				lowerValue := strings.ToLower(attribute.Value)
				if strings.Contains(lowerValue, "javascript:") || strings.Contains(lowerValue, "data:") || strings.Contains(lowerValue, "expression(") || strings.Contains(lowerValue, "@import") {
					return errors.New("SVG attribute contains an active resource")
				}
				if strings.Contains(lowerValue, "url(") && !strings.HasPrefix(strings.TrimSpace(lowerValue), "url(#") {
					return errors.New("SVG attribute contains an active resource")
				}
				if attrLower == "href" || strings.HasSuffix(attrLower, ":href") {
					if !strings.HasPrefix(strings.TrimSpace(attribute.Value), "#") {
						return errors.New("SVG attribute contains an active resource")
					}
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
