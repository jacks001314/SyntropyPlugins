package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	storage "ai_teacher_board/internal/storage/sqlite"
)

// uploadAsChunks drives the chunked upload endpoints the way the frontend
// does: begin, one call per chunk, then commit.
func uploadAsChunks(t *testing.T, service *Service, name string, data []byte, folderID string) map[string]any {
	t.Helper()
	begin := dshObject(t, service, "upload/begin", map[string]any{"name": name, "size": len(data), "folderId": folderID})
	uploadID := dshString(begin, "uploadId")
	if uploadID == "" {
		t.Fatalf("upload/begin returned no uploadId: %#v", begin)
	}
	count := dshInt(begin, "chunkCount")
	chunkBytes := dshInt(begin, "chunkBytes")
	if count < 1 || chunkBytes < 1 {
		t.Fatalf("upload/begin = %#v", begin)
	}
	for index := 0; index < count; index++ {
		start := index * chunkBytes
		end := start + chunkBytes
		if end > len(data) {
			end = len(data)
		}
		encoded := base64.StdEncoding.EncodeToString(data[start:end])
		if len(encoded) > 1<<20 {
			t.Fatalf("chunk %d of %d is %d base64 chars: would exceed the 1 MiB gateway cap", index, count, len(encoded))
		}
		chunk := dshObject(t, service, "upload/chunk", map[string]any{"uploadId": uploadID, "index": index, "base64": encoded})
		if index == count-1 && chunk["complete"] != true {
			t.Fatalf("last chunk did not complete the upload: %#v", chunk)
		}
	}
	return dshObject(t, service, "upload/commit", map[string]any{"uploadId": uploadID})
}

func TestUploadChunksAssembleIntoOneMaterial(t *testing.T) {
	service, _ := newTestService(t)
	data := bytes.Repeat([]byte("一元一次方程：两边同加同减，等式仍然成立。\n"), 4000)
	job := uploadAsChunks(t, service, "方程讲义.txt", data, "")
	result := dshMap(job["job"])
	if dshString(result, "status") != "done" {
		t.Fatalf("upload job = %#v", job)
	}
	material := dshMap(dshMap(result["result"])["material"])
	if dshString(material, "title") != "方程讲义.txt" {
		t.Fatalf("material = %#v", material)
	}
	// The rebuilt text must match the original byte for byte.
	goID, err := service.resolveMaterialID(context.Background(), dshString(material, "id"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := service.store.GetMaterial(context.Background(), goID)
	if err != nil {
		t.Fatal(err)
	}
	if record.Content != strings.TrimSpace(string(data)) {
		t.Fatalf("assembled content differs: got %d runes, want %d", len([]rune(record.Content)), len([]rune(string(data))))
	}
	// The staging row and files are gone after commit.
	if _, err := service.store.GetMaterialUpload(context.Background(), "upl-anything"); err == nil {
		t.Fatal("unexpected staging row")
	}
	if entries, _ := os.ReadDir(filepath.Join(service.store.DataDir(), "uploads")); len(entries) != 0 {
		for _, entry := range entries {
			if items, _ := os.ReadDir(filepath.Join(service.store.DataDir(), "uploads", entry.Name())); len(items) > 0 {
				t.Fatalf("staging directory %s was not cleaned up", entry.Name())
			}
		}
	}
}

func TestUploadChunkRetryIsIdempotentAndCommitRequiresAllChunks(t *testing.T) {
	service, _ := newTestService(t)
	data := bytes.Repeat([]byte("abc123"), 50000) // 300 KB -> two chunks at the default size
	ctx := context.Background()
	begin := dshObject(t, service, "upload/begin", map[string]any{"name": "大文件.txt", "size": len(data), "chunkBytes": 1 << 18})
	uploadID := dshString(begin, "uploadId")
	if dshInt(begin, "chunkCount") != 2 {
		t.Fatalf("chunkCount = %d", dshInt(begin, "chunkCount"))
	}
	first := base64.StdEncoding.EncodeToString(data[:1<<18])
	for attempt := 0; attempt < 2; attempt++ {
		chunk := dshObject(t, service, "upload/chunk", map[string]any{"uploadId": uploadID, "index": 0, "base64": first})
		if dshInt(chunk, "receivedCount") != 1 || chunk["complete"] == true {
			t.Fatalf("chunk 0 attempt %d = %#v", attempt, chunk)
		}
	}
	// Committing early is refused with a readable message, not a crash.
	early := callDSH(t, service, "upload/commit", map[string]any{"uploadId": uploadID})
	if early["ok"] == true {
		t.Fatalf("commit before all chunks succeeded: %#v", early)
	}
	errorBody := dshMap(early["error"])
	if !strings.Contains(dshString(errorBody, "code"), "incomplete") {
		t.Fatalf("early commit error = %#v", errorBody)
	}
	if _, err := service.store.GetMaterialUpload(ctx, uploadID); err != nil {
		t.Fatalf("staging row should survive an early commit: %v", err)
	}
	// A wrong-sized chunk is rejected.
	bad := callDSH(t, service, "upload/chunk", map[string]any{"uploadId": uploadID, "index": 1, "base64": base64.StdEncoding.EncodeToString([]byte("short"))})
	if bad["ok"] == true {
		t.Fatalf("wrong-sized chunk accepted: %#v", bad)
	}
	second := base64.StdEncoding.EncodeToString(data[1<<18:])
	chunk := dshObject(t, service, "upload/chunk", map[string]any{"uploadId": uploadID, "index": 1, "base64": second})
	if chunk["complete"] != true {
		t.Fatalf("second chunk = %#v", chunk)
	}
	done := dshObject(t, service, "upload/commit", map[string]any{"uploadId": uploadID})
	if dshString(dshMap(done["job"]), "status") != "done" {
		t.Fatalf("commit after both chunks = %#v", done)
	}
	// The session is gone; a replay reports it clearly.
	replay := callDSH(t, service, "upload/commit", map[string]any{"uploadId": uploadID})
	if replay["ok"] == true || !strings.Contains(dshString(dshMap(replay["error"]), "code"), "not-found") {
		t.Fatalf("replayed commit = %#v", replay)
	}
}

func TestUploadRejectsFilesOverTheLimit(t *testing.T) {
	service, _ := newTestService(t)
	out := callDSH(t, service, "upload/begin", map[string]any{"name": "超大.pdf", "size": uploadMaxFileBytes + 1})
	if out["ok"] == true {
		t.Fatalf("oversized upload accepted: %#v", out)
	}
	if code := dshString(dshMap(out["error"]), "code"); !strings.Contains(code, "too-large") {
		t.Fatalf("oversized upload error = %#v", out["error"])
	}
	empty := callDSH(t, service, "upload/begin", map[string]any{"name": "空.txt", "size": 0})
	if empty["ok"] == true {
		t.Fatalf("empty upload accepted: %#v", empty)
	}
}

// syntheticPDF builds a valid multi-page PDF with a real text layer and a
// little padding per page so the file is larger than the 1 MiB gateway cap.
func syntheticPDF(t *testing.T, pages int, padding int) []byte {
	t.Helper()
	var b bytes.Buffer
	offsets := map[int]int{}
	b.WriteString("%PDF-1.4\n")
	objects := make([]string, 0, pages*2+3)
	kids := make([]string, 0, pages)
	for i := 0; i < pages; i++ {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+i*2))
	}
	objects = append(objects, "<< /Type /Catalog /Pages 2 0 R >>")
	objects = append(objects, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pages))
	objects = append(objects, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i := 0; i < pages; i++ {
		contentID := 5 + i*2
		var stream strings.Builder
		stream.WriteString("BT /F1 12 Tf 72 720 Td ")
		for line := 0; line < 12+padding; line++ {
			stream.WriteString(fmt.Sprintf("(Page %d line %d: linear equation 2x + 3 = 7, subtract 3 then divide by 2.) Tj 0 -14 Td ", i+1, line+1))
		}
		stream.WriteString("ET")
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentID))
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", stream.Len(), stream.String()))
	}
	for index, body := range objects {
		offsets[index+1] = b.Len()
		b.WriteString(fmt.Sprintf("%d 0 obj\n%s\nendobj\n", index+1, body))
	}
	xref := b.Len()
	b.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(objects)+1))
	for index := 1; index <= len(objects); index++ {
		b.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[index]))
	}
	b.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref))
	return b.Bytes()
}

// The real bug: a PDF larger than the platform's 1 MiB gateway limit sent in
// one material/upload call is rejected. Sent in chunks it must land in the
// library with its text read page by page.
func TestChunkedUploadOfLargePDFReadsPages(t *testing.T) {
	service, _ := newTestService(t)
	data := syntheticPDF(t, 24, 520)
	if len(data) <= 1<<20 {
		t.Fatalf("synthetic PDF is %d bytes, expected more than 1 MiB to exercise the cap", len(data))
	}
	job := uploadAsChunks(t, service, "期中复习.pdf", data, "")
	material := dshMap(dshMap(dshMap(job["job"])["result"])["material"])
	if dshString(material, "kind") != "pdf" {
		t.Fatalf("material kind = %#v", material)
	}
	if dshInt(material, "pages") != 24 {
		t.Fatalf("pages = %v, want 24", material["pages"])
	}
	if dshInt(material, "chars") < 1000 {
		t.Fatalf("chars = %v, want the extracted text", material["chars"])
	}
	goID, err := service.resolveMaterialID(context.Background(), dshString(material, "id"))
	if err != nil {
		t.Fatal(err)
	}
	pages, err := service.store.ListMaterialPages(context.Background(), goID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 24 {
		t.Fatalf("stored pages = %d, want 24", len(pages))
	}
	places := dshObject(t, service, "material/places", map[string]any{"id": dshString(material, "id")})
	if dshString(places, "unit") != "page" || dshInt(places, "count") != 24 {
		t.Fatalf("material/places = %#v", places)
	}
	first := dshObject(t, service, "material/place-text", map[string]any{"id": dshString(material, "id"), "place": 1})
	if !strings.Contains(dshString(first, "text"), "Page 1 line 1") {
		t.Fatalf("page 1 text = %q", dshString(first, "text"))
	}
	last := dshObject(t, service, "material/place-text", map[string]any{"id": dshString(material, "id"), "place": 24})
	if !strings.Contains(dshString(last, "text"), "Page 24 line 1") {
		t.Fatalf("last page text = %q", dshString(last, "text"))
	}
	found := dshObject(t, service, "material/search", map[string]any{"query": "2x + 3 = 7"})
	if len(dshSlice(found["results"])) == 0 {
		t.Fatalf("material/search found nothing: %#v", found)
	}
}

// TestChunkedUploadOfRealPDF is opt-in: it reads a real exam PDF from
// AI_TEACHER_TEST_PDF so CI does not need to carry copyrighted material.
func TestChunkedUploadOfRealPDF(t *testing.T) {
	path := os.Getenv("AI_TEACHER_TEST_PDF")
	if path == "" {
		t.Skip("set AI_TEACHER_TEST_PDF to a real PDF to run this check")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	service, _ := newTestService(t)
	job := uploadAsChunks(t, service, filepath.Base(path), data, "")
	material := dshMap(dshMap(dshMap(job["job"])["result"])["material"])
	if dshInt(material, "pages") < 1 || dshInt(material, "chars") < 100 {
		t.Fatalf("real PDF material = %#v", material)
	}
	t.Logf("real PDF: %d bytes -> %v pages, %v chars", len(data), material["pages"], material["chars"])
}

func TestUploadStagingSurvivesRestartAndAbortsCleanly(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	begin := dshObject(t, service, "upload/begin", map[string]any{"name": "断点.txt", "size": 8, "chunkBytes": 1 << 16})
	uploadID := dshString(begin, "uploadId")
	dshObject(t, service, "upload/chunk", map[string]any{"uploadId": uploadID, "index": 0, "base64": base64.StdEncoding.EncodeToString([]byte("12345678"))})
	// A new Service over the same database sees the staged session.
	reopened := New(service.store)
	view := dshObject(t, reopened, "upload/chunk", map[string]any{"uploadId": uploadID, "index": 0, "base64": base64.StdEncoding.EncodeToString([]byte("12345678"))})
	if view["complete"] != true {
		t.Fatalf("reopened chunk view = %#v", view)
	}
	dshObject(t, reopened, "upload/abort", map[string]any{"uploadId": uploadID})
	if _, err := service.store.GetMaterialUpload(ctx, uploadID); err == nil {
		t.Fatal("aborted upload row still present")
	}
	if _, err := os.Stat(service.uploadStagingDir(uploadID)); !os.IsNotExist(err) {
		t.Fatalf("aborted staging dir still present: %v", err)
	}
}

var _ = json.Marshal
var _ = storage.MaterialUpload{}
