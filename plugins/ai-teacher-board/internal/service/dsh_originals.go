package service

import (
	"context"
	"fmt"
	"strings"

	storage "ai_teacher_board/internal/storage/sqlite"
)

// The page reader of the library: what a learner can turn to in a material
// (its pages, slides or sections), the text of one place, and which materials
// a lesson's page numbers refer to. PDFs keep their page texts in
// material_pages, so a page opens even though the plugin has no pdf.js.

type materialPlacesView struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Kind     string   `json:"kind"`
	Unit     string   `json:"unit"`
	Count    int      `json:"count"`
	Labels   []string `json:"labels,omitempty"`
	Starts   []int    `json:"starts,omitempty"`
	Titles   []string `json:"titles,omitempty"`
	Original any      `json:"original"`
}

func (s *Service) materialPlacesFor(ctx context.Context, record storage.MaterialRecord) (materialPlacesView, []storage.MaterialPage, error) {
	view := materialPlacesView{ID: record.ID, Title: record.Title, Kind: record.Kind}
	pages, _ := s.store.ListMaterialPages(ctx, record.ID)
	switch {
	case record.Kind == "image":
		view.Unit, view.Count = "picture", 1
	case record.Kind == "pdf" || len(pages) > 0 || record.Pages > 0:
		view.Unit = "page"
		view.Count = len(pages)
		if record.Pages > view.Count {
			view.Count = record.Pages
		}
		if view.Count < 1 {
			view.Count = 1
		}
		if original := s.originalMeta(ctx, record.ID); original != nil {
			view.Original = original
		}
	case record.Kind == "pptx":
		view.Unit = "slide"
		chunks := dshMaterialChunks(record.Content)
		view.Starts = make([]int, 0, len(chunks))
		for index := range chunks {
			view.Starts = append(view.Starts, index+1)
		}
		view.Count = len(view.Starts)
		if view.Count < 1 {
			view.Count = 1
		}
	default:
		view.Unit = "section"
		chunks := dshMaterialChunks(record.Content)
		view.Starts = make([]int, 0, len(chunks))
		view.Titles = make([]string, 0, len(chunks))
		for index, chunk := range chunks {
			view.Starts = append(view.Starts, index+1)
			view.Titles = append(view.Titles, dshSectionTitle(chunk))
		}
		view.Count = len(view.Starts)
		if view.Count < 1 {
			view.Count = 1
		}
	}
	return view, pages, nil
}

func dshSectionTitle(chunk string) string {
	line := strings.TrimSpace(strings.SplitN(chunk, "\n", 2)[0])
	line = strings.TrimLeft(line, "# ")
	if runes := []rune(line); len(runes) > 40 {
		return string(runes[:40]) + "…"
	}
	return line
}

func (s *Service) dshMaterialPlaces(ctx context.Context, payload map[string]any) (any, error) {
	id, err := dshRequireID(payload, "id", "资料")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveMaterialID(ctx, id)
	if err != nil {
		return nil, err
	}
	record, err := s.store.GetMaterial(ctx, goID)
	if err != nil {
		return nil, err
	}
	view, pages, err := s.materialPlacesFor(ctx, record)
	if err != nil {
		return nil, err
	}
	_ = pages
	result := map[string]any{
		"id": dshID("material", record.ID), "title": record.Title, "kind": record.Kind,
		"unit": view.Unit, "count": view.Count, "labels": view.Labels, "starts": view.Starts,
		"titles": view.Titles, "original": view.Original, "pdfjs": pdfjsVersion,
	}
	if view.Original == nil {
		result["pdfjs"] = nil
	}
	return result, nil
}

// pdfjsVersion is the pdf.js bundled in the app view (frontend/public/pdfjs).
const pdfjsVersion = "4.10.38"

func (s *Service) dshMaterialPlaceText(ctx context.Context, payload map[string]any) (any, error) {
	id, err := dshRequireID(payload, "id", "资料")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveMaterialID(ctx, id)
	if err != nil {
		return nil, err
	}
	record, err := s.store.GetMaterial(ctx, goID)
	if err != nil {
		return nil, err
	}
	place := int(dshInt64(payload, "place"))
	if place < 1 {
		place = 1
	}
	view, pages, err := s.materialPlacesFor(ctx, record)
	if err != nil {
		return nil, err
	}
	text := ""
	switch view.Unit {
	case "page":
		for _, page := range pages {
			if page.Page == place {
				text = page.Text
				break
			}
		}
	case "picture":
		text = record.Content
	default:
		// Sections and slides both map one place to one chunk here, so the
		// place is the chunk's 1-based index.
		chunks := dshMaterialChunks(record.Content)
		if place >= 1 && place <= len(chunks) {
			text = chunks[place-1]
		}
	}
	if runes := []rune(text); len(runes) > 60000 {
		text = string(runes[:60000]) + "…"
	}
	return map[string]any{"text": text}, nil
}

// materialScopeIDs resolves the material ids of a page-lookup scope:
// a course, a thread, or an explicit list of materials.
func (s *Service) materialScopeIDs(ctx context.Context, scope map[string]any) ([]string, []map[string]any) {
	if scope == nil {
		return nil, nil
	}
	kind := strings.TrimSpace(dshString(scope, "kind"))
	switch kind {
	case "materials":
		ids := make([]string, 0)
		for _, raw := range dshStrings(scope["ids"]) {
			if goID, err := s.resolveMaterialID(ctx, raw); err == nil {
				ids = append(ids, goID)
			}
		}
		return ids, nil
	case "course":
		id, err := s.resolveCourseID(ctx, dshString(scope, "courseId"))
		if err != nil {
			return nil, nil
		}
		raw, err := s.store.GetCourse(ctx, id)
		if err != nil {
			return nil, nil
		}
		ids := make([]string, 0, len(raw.Materials))
		for _, material := range raw.Materials {
			ids = append(ids, material.ID)
		}
		return ids, nil
	}
	return nil, nil
}

func (s *Service) dshMaterialBooks(ctx context.Context, payload map[string]any) (any, error) {
	scoped := dshMap(payload["scope"])
	ids, _ := s.materialScopeIDs(ctx, scoped)
	books := make([]any, 0, len(ids))
	for _, id := range ids {
		record, err := s.store.GetMaterial(ctx, id)
		if err != nil {
			continue
		}
		paged := record.Kind == "pdf" || record.Pages > 0
		books = append(books, map[string]any{
			"id": dshID("material", record.ID), "title": record.Title, "paged": paged,
		})
	}
	return map[string]any{"books": books, "start": nil}, nil
}

func (s *Service) dshMaterialLocate(ctx context.Context, payload map[string]any) (any, error) {
	name := strings.TrimSpace(dshString(payload, "name"))
	if name == "" {
		return nil, nil
	}
	scoped := dshMap(payload["scope"])
	ids, _ := s.materialScopeIDs(ctx, scoped)
	for _, id := range ids {
		record, err := s.store.GetMaterial(ctx, id)
		if err != nil {
			continue
		}
		view, _, err := s.materialPlacesFor(ctx, record)
		if err != nil || view.Unit != "page" {
			continue
		}
		for _, label := range view.Labels {
			if strings.EqualFold(strings.TrimSpace(label), name) {
				// Labels are printed page numbers; find their place.
				for index, candidate := range view.Labels {
					if strings.EqualFold(strings.TrimSpace(candidate), name) {
						return map[string]any{"materialId": dshID("material", record.ID), "place": index + 1}, nil
					}
				}
			}
		}
		number := 0
		if _, err := fmt.Sscanf(name, "%d", &number); err == nil && number >= 1 && number <= view.Count {
			return map[string]any{"materialId": dshID("material", record.ID), "place": number}, nil
		}
	}
	return nil, nil
}
