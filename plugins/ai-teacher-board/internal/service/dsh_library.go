package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"

	storage "ai_teacher_board/internal/storage/sqlite"
)

func (s *Service) dshLibraryEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "material/upload":
		return s.dshMaterialUpload(ctx, payload)
	case "upload/begin":
		return s.dshUploadBegin(ctx, payload)
	case "upload/chunk":
		return s.dshUploadChunk(ctx, payload)
	case "upload/commit":
		return s.dshUploadCommit(ctx, payload)
	case "upload/abort":
		return s.dshUploadAbort(ctx, payload)
	case "material/url":
		return s.dshMaterialURL(ctx, payload)
	case "material/list":
		return s.dshMaterialList(ctx)
	case "material/search":
		return s.dshMaterialSearch(ctx, payload)
	case "material/get":
		return s.dshMaterialGet(ctx, payload)
	case "material/rename", "material/move", "material/remove", "material/remove-many",
		"material/usage", "material/attach-original", "material/drop-original",
		"material/digest":
		return s.dshMaterialAction(ctx, endpoint, payload)
	case "material/books":
		return s.dshMaterialBooks(ctx, payload)
	case "material/locate":
		return s.dshMaterialLocate(ctx, payload)
	case "material/places":
		return s.dshMaterialPlaces(ctx, payload)
	case "material/place-text":
		return s.dshMaterialPlaceText(ctx, payload)
	case "folder/list", "folder/create", "folder/rename", "folder/remove":
		return s.dshFolderEndpoint(ctx, endpoint, payload)
	case "studio/sheet", "studio/notes", "studio/cards", "studio/quiz":
		return s.dshStudioEndpoint(ctx, endpoint, payload)
	case "items/list", "items/get", "items/remove", "items/sheet-layout", "items/card-review", "items/card-take-back":
		return s.dshItemsEndpoint(ctx, endpoint, payload)
	case "assist/ask":
		return s.dshAssistAsk(ctx, payload)
	case "short/make":
		return s.dshShortMake(ctx, payload)
	case "picture/upload", "picture/discard", "picture/get", "picture/keep":
		return s.dshPictureEndpoint(ctx, endpoint, payload)
	}
	return nil, dshUnsupported(endpoint)
}

func dshBase64Size(value string) int {
	trimmed := strings.TrimSpace(value)
	if index := strings.Index(trimmed, ","); strings.HasPrefix(trimmed, "data:") && index > 0 {
		trimmed = trimmed[index+1:]
	}
	trimmed = strings.TrimRight(trimmed, "=")
	size := len(trimmed) * 3 / 4
	for _, r := range []rune(trimmed) {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			size -= 2
		}
	}
	if size < 0 {
		return 0
	}
	return size
}

func dshDecodeBase64(value string) ([]byte, error) {
	trimmed := strings.TrimSpace(value)
	if index := strings.Index(trimmed, ","); strings.HasPrefix(trimmed, "data:") && index > 0 {
		trimmed = trimmed[index+1:]
	}
	return base64.StdEncoding.DecodeString(trimmed)
}

func dshTextExtension(name string) bool {
	lower := strings.ToLower(name)
	for _, ext := range []string{".txt", ".md", ".markdown", ".csv", ".json", ".tex", ".py", ".js", ".ts", ".html", ".htm", ".xml", ".yaml", ".yml", ".sql", ".c", ".cpp", ".java", ".go", ".rs"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// dshUploadedText returns the readable text of an uploaded file when it is a
// text format, and a short placeholder for binary uploads the host cannot
// parse without a document converter.
func dshUploadedText(name string, data []byte) (string, bool) {
	if len(data) == 0 {
		return "", false
	}
	if dshTextExtension(name) || utf8.Valid(data) {
		text := strings.TrimSpace(string(data))
		if text != "" && !strings.ContainsRune(text, '\x00') {
			return text, true
		}
	}
	return "", false
}

func dshTruncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

func (s *Service) dshMaterialUpload(ctx context.Context, payload map[string]any) (any, error) {
	name := strings.TrimSpace(dshString(payload, "name"))
	if name == "" {
		name = "上传资料"
	}
	data, err := dshDecodeBase64(dshString(payload, "base64"))
	if err != nil {
		return nil, dshErr("invalid", "文件内容不是有效的 base64")
	}
	if len(data) > uploadMaxFileBytes {
		return nil, dshErr("too-large", "文件超过 200 MB，太大了，可以拆成几份再上传。")
	}
	return s.ingestUploadedMaterial(ctx, name, strings.TrimSpace(dshString(payload, "folderId")), data)
}

// ingestUploadedMaterial turns uploaded bytes into a library material: plain
// text is kept as-is, a PDF has its text layer read page by page, and other
// binaries keep a placeholder until a reader for them exists. The response
// shape is the completed job DSH's frontend expects from material/upload.
func (s *Service) ingestUploadedMaterial(ctx context.Context, name, folderID string, data []byte) (any, error) {
	record := storage.MaterialRecord{Title: name, Kind: "source", Source: name}
	var pages []storage.MaterialPage
	lower := strings.ToLower(name)
	isPDF := strings.HasSuffix(lower, ".pdf") || bytes.HasPrefix(data, []byte("%PDF-"))
	text, ok := "", false
	if !isPDF {
		text, ok = dshUploadedText(name, data)
	}
	if ok {
		record.Content = text
		record.Summary = dshTruncateRunes(strings.Join(strings.Fields(text), " "), 360)
	} else if isPDF {
		record.Kind = "pdf"
		extraction, err := extractPDFText(data)
		switch {
		case err != nil:
			return nil, dshErr("invalid", "这个 PDF 读不出来："+err.Error()+"。文件可能已损坏或被加密。")
		case !extraction.Readable:
			return nil, dshErr("scan-needs-vision", "这个 PDF 没有能直接读取的文字（可能是扫描件）。当前版本还不能自动识别扫描页，请换一份带文字层的 PDF，或在扫描软件里先做文字识别（OCR）。")
		default:
			record.Pages = extraction.PageCount
			record.Content = extraction.Text
			record.Summary = dshTruncateRunes(strings.Join(strings.Fields(extraction.Text), " "), 360)
			pages = make([]storage.MaterialPage, 0, len(extraction.Pages))
			for index, pageText := range extraction.Pages {
				pages = append(pages, storage.MaterialPage{Page: index + 1, Text: pageText})
			}
		}
	} else {
		switch {
		case strings.HasSuffix(lower, ".docx"), strings.HasSuffix(lower, ".doc"):
			record.Kind = "docx"
		case strings.HasSuffix(lower, ".pptx"), strings.HasSuffix(lower, ".ppt"):
			record.Kind = "pptx"
		default:
			record.Kind = "image"
		}
		record.Content = "[非文本文件：" + name + "]"
		record.Summary = "已上传文件：" + name + "（当前仅保存文件信息，未解析正文）"
	}
	created, err := s.store.CreateMaterial(ctx, record, s.now())
	if err != nil {
		return nil, err
	}
	if len(pages) > 0 {
		if err := s.store.ReplaceMaterialPages(ctx, created.ID, pages, record.Content, s.now()); err != nil {
			return nil, err
		}
		// Keep the original PDF bytes so the page reader can render the real
		// layout (formulas, figures, tables), not only the extracted text.
		if _, saveErr := s.store.SaveMaterialOriginal(ctx, created.ID, data, s.now()); saveErr != nil {
			return nil, saveErr
		}
		if reloaded, getErr := s.store.GetMaterial(ctx, created.ID); getErr == nil {
			created = reloaded
		}
	}
	state, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if folderID != "" {
			if state.MaterialFolders == nil {
				state.MaterialFolders = map[string]string{}
			}
			state.MaterialFolders[created.ID] = folderID
		}
		s.recordMaterialOrigin(ctx, state, created.ID)
	})
	if err != nil {
		return nil, err
	}
	return s.dshCompletedJob(ctx, "material/upload", map[string]any{"material": dshMapMaterial(created, state)}), nil
}

// recordMaterialOrigin refreshes the compat view of a material's kept
// original and of how many pages had text of their own, so the library list
// and material mapping report them without touching disk per item.
func (s *Service) recordMaterialOrigin(ctx context.Context, state *dshCompatState, materialID string) {
	info, err := s.store.MaterialOriginalFor(ctx, materialID)
	if err != nil {
		return
	}
	if state.MaterialOriginals == nil {
		state.MaterialOriginals = map[string]int{}
	}
	state.MaterialOriginals[materialID] = info.Bytes
	if pages, pageErr := s.store.ListMaterialPages(ctx, materialID); pageErr == nil && len(pages) > 0 {
		read := 0
		unreadPages := make([]int, 0)
		for _, page := range pages {
			if strings.TrimSpace(page.Text) != "" {
				read++
			} else {
				unreadPages = append(unreadPages, page.Page)
			}
		}
		if state.MaterialOCR == nil {
			state.MaterialOCR = map[string]map[string]any{}
		}
		state.MaterialOCR[materialID] = map[string]any{"read": read, "unread": len(unreadPages), "unreadPages": unreadPages}
	}
}

func (s *Service) dshMaterialURL(ctx context.Context, payload map[string]any) (any, error) {
	rawURL := strings.TrimSpace(dshString(payload, "url"))
	if rawURL == "" {
		return nil, dshErr("invalid", "请填写网址")
	}
	title := rawURL
	if parsed, err := url.Parse(rawURL); err == nil && parsed.Host != "" {
		title = parsed.Host + parsed.Path
	}
	folderID := strings.TrimSpace(dshString(payload, "folderId"))
	record := storage.MaterialRecord{
		Title: title, Kind: "source", Content: rawURL, Summary: "网页链接：" + rawURL,
		Source: rawURL, Pages: 1,
	}
	if _, err := url.Parse(rawURL); err != nil {
		return nil, dshErr("invalid", "网址格式不正确")
	}
	created, err := s.store.CreateMaterial(ctx, record, s.now())
	if err != nil {
		return nil, err
	}
	state, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if folderID != "" {
			if state.MaterialFolders == nil {
				state.MaterialFolders = map[string]string{}
			}
			state.MaterialFolders[created.ID] = folderID
		}
	})
	if err != nil {
		return nil, err
	}
	return s.dshCompletedJob(ctx, "material/upload", map[string]any{"material": dshMapMaterial(created, state)}), nil
}

func (s *Service) dshMaterialList(ctx context.Context) (any, error) {
	records, err := s.store.ListMaterials(ctx)
	if err != nil {
		return nil, err
	}
	state, _ := s.getDSHState(ctx)
	if state == nil {
		state = &dshCompatState{}
	}
	for _, record := range records {
		if _, ok := state.MaterialOriginals[record.ID]; !ok {
			s.recordMaterialOrigin(ctx, state, record.ID)
		}
	}
	out := make([]any, 0, len(records))
	for _, record := range records {
		item := dshMapMaterial(record, state)
		item["outline"] = dshMaterialOutline(record.Content)
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) dshMaterialSearch(ctx context.Context, payload map[string]any) (any, error) {
	query := strings.TrimSpace(dshString(payload, "query"))
	if query == "" {
		return map[string]any{"results": []any{}}, nil
	}
	response, err := s.callTeacher(ctx, "teacher.material_search", map[string]any{"query": query})
	if err != nil {
		return nil, err
	}
	state, _ := s.getDSHState(ctx)
	folder := strings.TrimSpace(dshString(payload, "folder"))
	results := make([]any, 0)
	for _, value := range dshSlice(response["results"]) {
		row := dshMap(value)
		materialID := dshString(row, "materialId")
		if folder != "" && folder != "none" {
			if state == nil || state.MaterialFolders[materialID] != folder {
				continue
			}
		} else if folder == "none" && state != nil && state.MaterialFolders[materialID] != "" {
			continue
		}
		hit := map[string]any{
			"materialId": dshID("material", materialID), "title": dshString(row, "title"),
			"snippet": dshString(row, "snippet"),
		}
		if record, getErr := s.store.GetMaterial(ctx, materialID); getErr == nil {
			hit["kind"] = record.Kind
			if record.Kind == "pdf" || record.Pages > 0 {
				if pages, pageErr := s.store.ListMaterialPages(ctx, materialID); pageErr == nil && len(pages) > 0 {
					needle := strings.ToLower(query)
					for _, page := range pages {
						if strings.Contains(strings.ToLower(page.Text), needle) {
							hit["page"] = page.Page
							hit["label"] = nil
							hit["chunk"] = page.Page
							break
						}
					}
				}
			}
		}
		results = append(results, hit)
	}
	return map[string]any{"results": results}, nil
}

func (s *Service) dshMaterialDigestFor(ctx context.Context, materialID string) (map[string]any, bool) {
	items, err := s.store.ListStudyItems(ctx, "digest")
	if err != nil {
		return nil, false
	}
	for _, item := range items {
		if item.SourceQuery == materialID {
			return dshMapDigest(item), true
		}
	}
	return nil, false
}

func (s *Service) dshMaterialGet(ctx context.Context, payload map[string]any) (any, error) {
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
	state, _ := s.getDSHState(ctx)
	if state == nil {
		state = &dshCompatState{}
	}
	s.recordMaterialOrigin(ctx, state, record.ID)
	material := dshMapMaterial(record, state)
	material["outline"] = dshMaterialOutline(record.Content)
	if digest, ok := s.dshMaterialDigestFor(ctx, record.ID); ok {
		material["digest"] = digest
	}
	preview := make([]any, 0)
	chunkCount := 0
	if pages, listErr := s.store.ListMaterialPages(ctx, record.ID); listErr == nil && len(pages) > 0 {
		chunkCount = len(pages)
		for _, page := range pages {
			if len(preview) >= 3 {
				break
			}
			preview = append(preview, map[string]any{"page": page.Page, "label": nil, "slide": nil, "text": dshTruncateRunes(page.Text, 600)})
		}
	} else if strings.TrimSpace(record.Content) != "" {
		chunkCount = 1
		preview = append(preview, map[string]any{"page": nil, "label": nil, "slide": nil, "text": dshTruncateRunes(record.Content, 4000)})
	}
	return map[string]any{"material": material, "preview": preview, "chunkCount": chunkCount}, nil
}

func (s *Service) dshMaterialAction(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "material/rename":
		id, err := dshRequireID(payload, "id", "资料")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveMaterialID(ctx, id)
		if err != nil {
			return nil, err
		}
		title := strings.TrimSpace(dshString(payload, "title"))
		if title == "" {
			return nil, dshErr("invalid", "请填写资料标题")
		}
		state, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.MaterialTitles == nil {
				state.MaterialTitles = map[string]string{}
			}
			state.MaterialTitles[goID] = title
		})
		if err != nil {
			return nil, err
		}
		record, err := s.store.GetMaterial(ctx, goID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"material": dshMapMaterial(record, state)}, nil
	case "material/move":
		id, err := dshRequireID(payload, "id", "资料")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveMaterialID(ctx, id)
		if err != nil {
			return nil, err
		}
		folderID := strings.TrimSpace(dshString(payload, "folderId"))
		state, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.MaterialFolders == nil {
				state.MaterialFolders = map[string]string{}
			}
			if folderID == "" {
				delete(state.MaterialFolders, goID)
			} else {
				state.MaterialFolders[goID] = folderID
			}
		})
		if err != nil {
			return nil, err
		}
		record, err := s.store.GetMaterial(ctx, goID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"material": dshMapMaterial(record, state)}, nil
	case "material/remove":
		id, err := dshRequireID(payload, "id", "资料")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveMaterialID(ctx, id)
		if err != nil {
			return nil, err
		}
		if err := s.store.DeleteMaterial(ctx, goID); err != nil {
			return nil, err
		}
		_, _ = s.updateDSHState(ctx, func(state *dshCompatState) {
			delete(state.MaterialFolders, goID)
			delete(state.MaterialTitles, goID)
			delete(state.MaterialOriginals, goID)
			delete(state.MaterialOCR, goID)
		})
		return map[string]any{"removed": dshID("material", goID)}, nil
	case "material/remove-many":
		removed := make([]any, 0)
		for _, value := range dshStrings(payload["ids"]) {
			goID, err := s.resolveMaterialID(ctx, value)
			if err != nil {
				continue
			}
			if err := s.store.DeleteMaterial(ctx, goID); err == nil {
				removed = append(removed, dshID("material", goID))
				_, _ = s.updateDSHState(ctx, func(state *dshCompatState) {
					delete(state.MaterialFolders, goID)
					delete(state.MaterialTitles, goID)
					delete(state.MaterialOriginals, goID)
					delete(state.MaterialOCR, goID)
				})
			}
		}
		return map[string]any{"removed": removed}, nil
	case "material/usage":
		courses, err := s.store.ListCourses(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]any, 0)
		for _, raw := range courses {
			ids := make([]string, 0, len(raw.Materials))
			for _, material := range raw.Materials {
				ids = append(ids, dshID("material", material.ID))
			}
			if len(ids) == 0 {
				continue
			}
			out = append(out, map[string]any{"id": dshID("course", raw.ID), "title": raw.Title, "materialIds": ids})
		}
		return map[string]any{"courses": out}, nil
	case "material/attach-original", "material/drop-original":
		// An uploaded PDF keeps its original bytes (material_originals) so the
		// page reader renders the real layout. Picking the same PDF again
		// re-reads its text from the uploaded bytes, keeps the material id and
		// restores the original; dropping removes the kept PDF bytes only.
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
		state, _ := s.getDSHState(ctx)
		if endpoint == "material/attach-original" {
			data, decodeErr := dshDecodeBase64(dshString(payload, "base64"))
			if decodeErr != nil {
				return nil, dshErr("invalid", "文件内容不是有效的 base64")
			}
			return s.attachMaterialOriginal(ctx, record.ID, data)
		}
		if dropErr := s.store.DeleteMaterialOriginal(ctx, record.ID); dropErr != nil {
			return nil, dropErr
		}
		state, _ = s.updateDSHState(ctx, func(state *dshCompatState) {
			delete(state.MaterialOriginals, record.ID)
			delete(state.MaterialOCR, record.ID)
		})
		return map[string]any{"material": dshMapMaterial(record, state)}, nil
	case "material/digest":
		id, err := dshRequireID(payload, "id", "资料")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveMaterialID(ctx, id)
		if err != nil {
			return nil, err
		}
		request := map[string]any{"materialId": goID}
		if focus := strings.TrimSpace(dshString(payload, "focus")); focus != "" {
			request["focus"] = focus
		}
		response, err := s.callTeacher(ctx, "teacher.material_digest", request)
		if err != nil {
			return nil, err
		}
		return s.dshJobResponse(ctx, response, func(rawResult any) any {
			object := dshMap(rawResult)
			record, _ := s.store.GetMaterial(ctx, goID)
			state, _ := s.getDSHState(ctx)
			material := dshMapMaterial(record, state)
			if item := dshMap(object["item"]); item != nil {
				var stored storage.StudyItem
				if encoded, marshalErr := json.Marshal(item); marshalErr == nil && json.Unmarshal(encoded, &stored) == nil {
					material["digest"] = dshMapDigest(stored)
				}
			}
			return map[string]any{"material": material}
		})
	}
	return nil, dshUnsupported(endpoint)
}

// attachMaterialOriginal checks that the picked PDF is the same book as the
// material (same page count), reads its text again, and keeps the original
// bytes so the page reader renders the real pages. The large-file path
// (chunked upload with mode "original") and the small one-shot call share it.
func (s *Service) attachMaterialOriginal(ctx context.Context, goID string, data []byte) (any, error) {
	record, err := s.store.GetMaterial(ctx, goID)
	if err != nil {
		return nil, dshErr("not-found", "资料不存在或已被删除")
	}
	extraction, extractErr := extractPDFText(data)
	if extractErr != nil {
		return nil, dshErr("original-unread", "这份 PDF 读不出来，请换一个文件重试")
	}
	if !extraction.Readable {
		return nil, dshErr("original-unread", "这份 PDF 没有可以读取的文字")
	}
	if record.Pages > 0 && extraction.PageCount != record.Pages {
		return nil, dshErr("original-pages", "页数对不上，应该不是同一份文件。")
	}
	pages := make([]storage.MaterialPage, 0, len(extraction.Pages))
	for index, pageText := range extraction.Pages {
		pages = append(pages, storage.MaterialPage{Page: index + 1, Text: pageText})
	}
	if updateErr := s.store.ReplaceMaterialPages(ctx, record.ID, pages, extraction.Text, s.now()); updateErr != nil {
		return nil, updateErr
	}
	if _, saveErr := s.store.SaveMaterialOriginal(ctx, record.ID, data, s.now()); saveErr != nil {
		return nil, saveErr
	}
	if reloaded, getErr := s.store.GetMaterial(ctx, record.ID); getErr == nil {
		record = reloaded
	}
	state, _ := s.updateDSHState(ctx, func(state *dshCompatState) { s.recordMaterialOrigin(ctx, state, record.ID) })
	return s.dshCompletedJob(ctx, "material/attach-original", map[string]any{"material": dshMapMaterial(record, state)}), nil
}

func (s *Service) dshFolderEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	state, err := s.getDSHState(ctx)
	if err != nil {
		return nil, err
	}
	sortFolders := func(folders []dshFolder) []any {
		sorted := append([]dshFolder(nil), folders...)
		sort.SliceStable(sorted, func(i, j int) bool {
			return strings.ToLower(sorted[i].Name) < strings.ToLower(sorted[j].Name)
		})
		out := make([]any, 0, len(sorted))
		for _, folder := range sorted {
			out = append(out, map[string]any{"id": folder.ID, "name": folder.Name})
		}
		return out
	}
	switch endpoint {
	case "folder/list":
		return map[string]any{"folders": sortFolders(state.Folders)}, nil
	case "folder/create":
		name := dshCleanFolderName(dshString(payload, "name"))
		if name == "" {
			return nil, dshErr("folder-name-empty", "请填写文件夹名称")
		}
		reuse := dshBool(payload, "reuse")
		for _, folder := range state.Folders {
			if strings.EqualFold(folder.Name, name) {
				if reuse {
					return map[string]any{"folder": map[string]any{"id": folder.ID, "name": folder.Name}, "existed": true}, nil
				}
				return nil, dshErr("folder-exists", "已有同名文件夹")
			}
		}
		id := dshNewCompatID(s, "fld")
		updated, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			state.Folders = append(state.Folders, dshFolder{ID: id, Name: name})
		})
		if err != nil {
			return nil, err
		}
		_ = updated
		return map[string]any{"folder": map[string]any{"id": id, "name": name}, "existed": false}, nil
	case "folder/rename":
		id := strings.TrimSpace(dshString(payload, "id"))
		name := dshCleanFolderName(dshString(payload, "name"))
		if name == "" {
			return nil, dshErr("folder-name-empty", "请填写文件夹名称")
		}
		found := false
		for _, folder := range state.Folders {
			if folder.ID == id {
				found = true
				break
			}
		}
		if !found {
			return nil, dshErr("not-found", "找不到文件夹")
		}
		for _, folder := range state.Folders {
			if folder.ID != id && strings.EqualFold(folder.Name, name) {
				return nil, dshErr("folder-exists", "已有同名文件夹")
			}
		}
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			for i := range state.Folders {
				if state.Folders[i].ID == id {
					state.Folders[i].Name = name
				}
			}
		}); err != nil {
			return nil, err
		}
		return map[string]any{"folder": map[string]any{"id": id, "name": name}}, nil
	case "folder/remove":
		id := strings.TrimSpace(dshString(payload, "id"))
		moved := 0
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			next := make([]dshFolder, 0, len(state.Folders))
			for _, folder := range state.Folders {
				if folder.ID != id {
					next = append(next, folder)
				}
			}
			state.Folders = next
			for key, value := range state.MaterialFolders {
				if value == id {
					delete(state.MaterialFolders, key)
					moved++
				}
			}
		}); err != nil {
			return nil, err
		}
		return map[string]any{"removed": id, "moved": moved}, nil
	}
	return nil, dshUnsupported(endpoint)
}

func (s *Service) dshStudioEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	kind := strings.TrimPrefix(endpoint, "studio/")
	materialIDs := make([]string, 0)
	for _, value := range dshStrings(payload["materialIds"]) {
		goID, err := s.resolveMaterialID(ctx, value)
		if err == nil {
			materialIDs = append(materialIDs, goID)
		}
	}
	if len(materialIDs) == 0 {
		return nil, dshErr("invalid", "请选择至少一份资料")
	}
	request := map[string]any{"kind": kind, "materialIds": materialIDs}
	if focus := strings.TrimSpace(dshString(payload, "focus")); focus != "" {
		request["focus"] = focus
	}
	if count := dshInt(payload, "count"); count > 0 {
		request["count"] = count
	}
	response, err := s.callTeacher(ctx, "teacher.studio_generate", request)
	if err != nil {
		return nil, err
	}
	return s.dshJobResponse(ctx, response, func(rawResult any) any {
		object := dshMap(rawResult)
		var stored storage.StudyItem
		if itemRaw := dshMap(object["item"]); itemRaw != nil {
			if encoded, marshalErr := json.Marshal(itemRaw); marshalErr == nil && json.Unmarshal(encoded, &stored) == nil {
				state, _ := s.getDSHState(ctx)
				return map[string]any{"item": dshMapStudyItem(stored, state)}
			}
		}
		return map[string]any{"item": map[string]any{"id": "chs_000000", "kind": kind, "title": "学习材料"}}
	})
}

func dshItemSummary(item storage.StudyItem, state *dshCompatState) map[string]any {
	mapped := dshMapStudyItem(item, state)
	title := dshString(mapped, "title")
	return map[string]any{
		"id": dshString(mapped, "id"), "kind": dshString(mapped, "kind"), "title": title,
		"language":  firstNonEmpty(dshString(mapped, "language"), "zh-CN"),
		"createdAt": item.CreatedAt, "updatedAt": item.UpdatedAt,
	}
}

func (s *Service) dshItemsEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	state, _ := s.getDSHState(ctx)
	switch endpoint {
	case "items/list":
		kind := strings.TrimSpace(dshString(payload, "kind"))
		out := make([]any, 0)
		switch kind {
		case "sheets":
			for _, itemKind := range []string{"sheet", "notes"} {
				items, err := s.store.ListStudyItems(ctx, itemKind)
				if err != nil {
					return nil, err
				}
				for _, item := range items {
					out = append(out, dshItemSummary(item, state))
				}
			}
		case "decks":
			for _, itemKind := range []string{"cards", "quiz"} {
				items, err := s.store.ListStudyItems(ctx, itemKind)
				if err != nil {
					return nil, err
				}
				for _, item := range items {
					out = append(out, dshItemSummary(item, state))
				}
			}
		case "assist":
			threads := map[string][]storage.StudyItem{}
			order := make([]string, 0)
			items, err := s.store.ListStudyItems(ctx, "assist")
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				if _, ok := threads[item.SourceQuery]; !ok {
					order = append(order, item.SourceQuery)
				}
				threads[item.SourceQuery] = append(threads[item.SourceQuery], item)
			}
			for _, threadID := range order {
				rows := threads[threadID]
				latest := rows[0]
				out = append(out, map[string]any{
					"id": dshID("thread", threadID), "kind": "assist", "title": latest.Title,
					"language": "zh-CN", "createdAt": rows[len(rows)-1].CreatedAt, "updatedAt": latest.UpdatedAt,
					"count": len(rows),
				})
			}
		case "shorts":
			items, err := s.store.ListStudyItems(ctx, "short")
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				out = append(out, dshItemSummary(item, state))
			}
		default:
			return nil, dshErr("invalid", "未知的条目类型")
		}
		return out, nil
	case "items/get":
		kind := strings.TrimSpace(dshString(payload, "kind"))
		id := strings.TrimSpace(dshString(payload, "id"))
		if id == "" {
			return nil, dshErr("invalid", "缺少条目 id")
		}
		switch kind {
		case "sheets":
			item, err := s.resolveStudyItemID(ctx, []string{"sheet", "notes"}, id)
			if err != nil {
				for _, candidate := range []string{"sheet", "notes"} {
					items, _ := s.store.ListStudyItems(ctx, candidate)
					for _, row := range items {
						if dshID("sheet", row.ID) == id {
							item, err = row, nil
						}
					}
				}
			}
			if err != nil {
				return nil, err
			}
			return map[string]any{"item": dshMapStudyItem(item, state)}, nil
		case "decks":
			item, err := s.resolveStudyItemID(ctx, []string{"cards", "quiz"}, id)
			if err != nil {
				for _, candidate := range []string{"cards", "quiz"} {
					items, _ := s.store.ListStudyItems(ctx, candidate)
					for _, row := range items {
						if dshID("deck", row.ID) == id {
							item, err = row, nil
						}
					}
				}
			}
			if err != nil {
				return nil, err
			}
			return map[string]any{"item": dshMapStudyItem(item, state)}, nil
		case "shorts":
			item, err := s.resolveStudyItemID(ctx, []string{"short"}, id)
			if err != nil {
				items, _ := s.store.ListStudyItems(ctx, "short")
				for _, row := range items {
					if dshID("short", row.ID) == id {
						item, err = row, nil
					}
				}
			}
			if err != nil {
				return nil, err
			}
			return map[string]any{"item": dshMapStudyItem(item, state)}, nil
		case "assist":
			return s.dshAssistGet(ctx, id, state)
		}
		return nil, dshErr("invalid", "未知的条目类型")
	case "items/remove":
		kind := strings.TrimSpace(dshString(payload, "kind"))
		id := strings.TrimSpace(dshString(payload, "id"))
		if kind == "assist" {
			threadID := ""
			for key := range s.dshAssistThreadMatches(ctx, id) {
				threadID = key
				break
			}
			if threadID == "" {
				return nil, dshErr("not-found", "找不到该记录")
			}
			items, _ := s.store.ListStudyItems(ctx, "assist")
			for _, item := range items {
				if item.SourceQuery == threadID {
					_ = s.store.DeleteStudyItem(ctx, item.ID)
				}
			}
			return map[string]any{"removed": id}, nil
		}
		var kinds []string
		switch kind {
		case "sheets":
			kinds = []string{"sheet", "notes"}
		case "decks":
			kinds = []string{"cards", "quiz"}
		case "shorts":
			kinds = []string{"short"}
		default:
			return nil, dshErr("invalid", "未知的条目类型")
		}
		item, err := s.resolveStudyItemID(ctx, kinds, id)
		if err != nil {
			return nil, err
		}
		if err := s.store.DeleteStudyItem(ctx, item.ID); err != nil {
			return nil, err
		}
		return map[string]any{"removed": id}, nil
	case "items/sheet-layout":
		id := strings.TrimSpace(dshString(payload, "id"))
		layout := dshMap(payload["layout"])
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.SheetLayouts == nil {
				state.SheetLayouts = map[string]map[string]any{}
			}
			state.SheetLayouts["item:"+id] = layout
		}); err != nil {
			return nil, err
		}
		return map[string]any{"sheet": map[string]any{"layout": layout}}, nil
	case "items/card-review", "items/card-take-back":
		return map[string]any{"srs": map[string]any{}}, nil
	}
	return nil, dshUnsupported(endpoint)
}

func (s *Service) dshAssistThreadMatches(ctx context.Context, id string) map[string]bool {
	out := map[string]bool{}
	items, err := s.store.ListStudyItems(ctx, "assist")
	if err != nil {
		return out
	}
	for _, item := range items {
		if dshID("thread", item.SourceQuery) == id || item.SourceQuery == id {
			out[item.SourceQuery] = true
		}
	}
	return out
}

func (s *Service) dshAssistGet(ctx context.Context, id string, state *dshCompatState) (any, error) {
	items, err := s.store.ListStudyItems(ctx, "assist")
	if err != nil {
		return nil, err
	}
	matches := make([]storage.StudyItem, 0)
	threadID := ""
	for _, item := range items {
		if dshID("thread", item.SourceQuery) == id || item.SourceQuery == id {
			matches = append(matches, item)
			if threadID == "" {
				threadID = item.SourceQuery
			}
		}
	}
	if len(matches) == 0 {
		return nil, storage.ErrNotFound
	}
	// ListStudyItems returns newest first; turns are shown oldest first.
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].CreatedAt.Before(matches[j].CreatedAt) })
	turns := make([]any, 0, len(matches))
	title := matches[len(matches)-1].Title
	for _, item := range matches {
		raw := dshMap(item.Content)
		request := item.Subtitle
		if index := strings.Index(request, " · "); index >= 0 {
			request = request[index+len(" · "):]
		}
		turns = append(turns, map[string]any{
			"mode": "explain", "request": request,
			"board": map[string]any{"steps": dshMapRawBoard(raw["steps"])}, "at": item.CreatedAt,
		})
	}
	return map[string]any{"item": map[string]any{
		"id": dshID("thread", threadID), "title": title, "language": "zh-CN",
		"turns": turns, "createdAt": matches[0].CreatedAt, "updatedAt": matches[len(matches)-1].UpdatedAt,
	}}, nil
}

func (s *Service) dshAssistAsk(ctx context.Context, payload map[string]any) (any, error) {
	request := strings.TrimSpace(dshString(payload, "request"))
	mode := firstNonEmpty(strings.TrimSpace(dshString(payload, "mode")), "explain")
	if request == "" {
		if len(dshStrings(payload["pictureIds"])) > 0 {
			request = "请看图片并讲解"
		} else {
			return nil, dshErr("invalid", "请输入问题")
		}
	}
	materialIDs := make([]string, 0)
	for _, value := range dshStrings(payload["materialIds"]) {
		if goID, err := s.resolveMaterialID(ctx, value); err == nil {
			materialIDs = append(materialIDs, goID)
		}
	}
	threadID := strings.TrimSpace(dshString(payload, "threadId"))
	if threadID == "" {
		threadID = strings.TrimSpace(dshString(payload, "newThreadId"))
	}
	if threadID == "" {
		threadID = dshID("thread", "thd-"+s.idempotencyKey("assist", request))
	}
	goRequest := map[string]any{"mode": mode, "request": request, "threadId": threadID}
	if len(materialIDs) > 0 {
		goRequest["materialIds"] = materialIDs
	}
	response, err := s.callTeacher(ctx, "teacher.assist_generate", goRequest)
	if err != nil {
		return nil, err
	}
	return s.dshJobResponse(ctx, response, func(rawResult any) any {
		object := dshMap(rawResult)
		resolvedThread := firstNonEmpty(dshString(object, "threadId"), threadID)
		steps := dshMapRawBoard(object["steps"])
		turn := 0
		if items, listErr := s.store.ListStudyItems(ctx, "assist"); listErr == nil {
			count := 0
			for _, item := range items {
				if item.SourceQuery == resolvedThread {
					count++
				}
			}
			if count > 0 {
				turn = count - 1
			}
		}
		return map[string]any{
			"threadId": dshID("thread", resolvedThread), "turn": turn,
			"board": map[string]any{"steps": steps}, "pictures": []any{},
		}
	})
}

func (s *Service) dshShortMake(ctx context.Context, payload map[string]any) (any, error) {
	topic := strings.TrimSpace(dshString(payload, "topic"))
	link := strings.TrimSpace(dshString(payload, "url"))
	if topic == "" && link == "" {
		return nil, dshErr("invalid", "请输入主题或链接")
	}
	response, err := s.callTeacher(ctx, "teacher.short_generate", map[string]any{"topic": topic, "url": link})
	if err != nil {
		return nil, err
	}
	return s.dshJobResponse(ctx, response, func(rawResult any) any {
		object := dshMap(rawResult)
		var stored storage.StudyItem
		if itemRaw := dshMap(object["item"]); itemRaw != nil {
			if encoded, marshalErr := json.Marshal(itemRaw); marshalErr == nil && json.Unmarshal(encoded, &stored) == nil {
				state, _ := s.getDSHState(ctx)
				return map[string]any{"item": dshMapStudyItem(stored, state)}
			}
		}
		return map[string]any{"item": map[string]any{"id": "sht_000000", "kind": "short", "title": topic, "board": map[string]any{"steps": []any{}}}}
	})
}

func (s *Service) dshPictureEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "picture/upload":
		name := firstNonEmpty(strings.TrimSpace(dshString(payload, "name")), "image.png")
		size := dshBase64Size(dshString(payload, "base64"))
		state, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.Pictures == nil {
				state.Pictures = map[string]map[string]any{}
			}
			id := dshID("picture", "pic-"+s.idempotencyKey("picture", name+fmt.Sprint(size, s.now().UnixNano())))
			state.Pictures[id] = map[string]any{
				"id": id, "name": name, "mime": "image/png", "size": size, "sight": "none",
				"text": "", "failed": nil, "materialId": nil, "createdAt": s.now(),
			}
		})
		if err != nil {
			return nil, err
		}
		var picture map[string]any
		for _, item := range state.Pictures {
			if dshString(item, "name") == name {
				picture = item
			}
		}
		return s.dshCompletedJob(ctx, "picture/upload", map[string]any{"picture": picture}), nil
	case "picture/get":
		state, _ := s.getDSHState(ctx)
		out := make([]any, 0)
		for _, rawID := range dshStrings(payload["ids"]) {
			id, err := s.resolvePictureID(ctx, rawID)
			if err != nil {
				continue
			}
			if item, ok := state.Pictures[id]; ok {
				out = append(out, item)
			}
		}
		return map[string]any{"pictures": out}, nil
	case "picture/discard":
		id := strings.TrimSpace(dshString(payload, "id"))
		goID, _ := s.resolvePictureID(ctx, id)
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			delete(state.Pictures, goID)
		}); err != nil {
			return nil, err
		}
		return map[string]any{"removed": id}, nil
	case "picture/keep":
		id := strings.TrimSpace(dshString(payload, "id"))
		if id == "" {
			return nil, dshErr("invalid", "缺少图片 id")
		}
		goID, _ := s.resolvePictureID(ctx, id)
		state, _ := s.getDSHState(ctx)
		picture := state.Pictures[goID]
		if picture == nil {
			return nil, dshErr("not-found", "找不到图片")
		}
		if materialID := dshString(picture, "materialId"); materialID != "" {
			if record, err := s.store.GetMaterial(ctx, materialID); err == nil {
				return s.dshCompletedJob(ctx, "picture/keep", map[string]any{"material": dshMapMaterial(record, state), "picture": picture}), nil
			}
		}
		name := firstNonEmpty(dshString(picture, "name"), "图片")
		created, err := s.store.CreateMaterial(ctx, storage.MaterialRecord{
			Title: name, Kind: "image", Content: firstNonEmpty(dshString(picture, "text"), "[图片："+name+"]"),
			Summary: "来自即时答疑的图片：" + name,
		}, s.now())
		if err != nil {
			return nil, err
		}
		updated, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if row := state.Pictures[goID]; row != nil {
				row["materialId"] = created.ID
			}
		})
		if err != nil {
			return nil, err
		}
		return s.dshCompletedJob(ctx, "picture/keep", map[string]any{
			"material": dshMapMaterial(created, updated), "picture": updated.Pictures[goID],
		}), nil
	}
	return nil, dshUnsupported(endpoint)
}
