package service

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	storage "ai_teacher_board/internal/storage/sqlite"
)

// The platform app bridge caps one teacher.dsh request at about 1 MiB, so a
// file is sent in several smaller base64 chunks instead of one call. The
// limits below mirror the original aha-tutor upload limits where they exist.
const (
	uploadMaxFileBytes  = 200 << 20 // one material at most 200 MB, like DSH
	uploadMinChunkBytes = 16 << 10
	uploadMaxChunkBytes = 640 << 10 // base64 ~874 KB, still under the 1 MiB bridge cap
	uploadDefaultChunk  = 512 << 10
	uploadMaxChunks     = 2048
	uploadStaleAfter    = 24 * time.Hour
)

func dshInt64(payload map[string]any, key string) int64 {
	if payload == nil {
		return 0
	}
	switch value := payload[key].(type) {
	case float64:
		return int64(value)
	case int:
		return int64(value)
	case int64:
		return value
	case int32:
		return int64(value)
	}
	return 0
}

func (s *Service) uploadStagingDir(id string) string {
	return filepath.Join(s.store.DataDir(), "uploads", id)
}

// pruneUploads removes staging directories and rows of abandoned uploads.
func (s *Service) pruneUploads(ctx context.Context) {
	cutoff := s.now().Add(-uploadStaleAfter)
	ids, err := s.store.PruneMaterialUploads(ctx, cutoff)
	if err != nil {
		return
	}
	for _, id := range ids {
		_ = os.RemoveAll(s.uploadStagingDir(id))
	}
}

// dshUploadBegin starts a chunked upload session. It records the expected
// size and returns how many chunks the client has to send.
func (s *Service) dshUploadBegin(ctx context.Context, payload map[string]any) (any, error) {
	name := strings.TrimSpace(dshString(payload, "name"))
	if name == "" {
		name = "上传资料"
	}
	size := dshInt64(payload, "size")
	if size <= 0 {
		return nil, dshErr("invalid", "文件是空的，传不上来")
	}
	if size > uploadMaxFileBytes {
		return nil, dshErr("too-large", "文件超过 200 MB，太大了，可以拆成几份再上传。")
	}
	chunkBytes := int(dshInt64(payload, "chunkBytes"))
	if chunkBytes == 0 {
		chunkBytes = uploadDefaultChunk
	}
	if chunkBytes < uploadMinChunkBytes {
		chunkBytes = uploadMinChunkBytes
	}
	if chunkBytes > uploadMaxChunkBytes {
		chunkBytes = uploadMaxChunkBytes
	}
	chunkCount := int((size + int64(chunkBytes) - 1) / int64(chunkBytes))
	if chunkCount > uploadMaxChunks {
		return nil, dshErr("too-large", "文件分块太多，太大了，可以拆成几份再上传。")
	}
	s.pruneUploads(ctx)
	id, err := s.newID("upl")
	if err != nil {
		return nil, err
	}
	dir := s.uploadStagingDir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// mode "original" stages a file for an existing material (giving it its
	// PDF back); everything else creates a new material on commit.
	mode := strings.TrimSpace(dshString(payload, "mode"))
	materialID := ""
	if mode == "assessment" {
		ref, idErr := dshRequireID(payload, "materialId", "考试")
		if idErr != nil {
			return nil, idErr
		}
		materialID, idErr = s.resolveAssessmentID(ctx, ref)
		if idErr != nil {
			return nil, dshErr("not-found", "考试不存在或已被删除")
		}
	}
	if mode == "original" {
		ref, idErr := dshRequireID(payload, "materialId", "资料")
		if idErr != nil {
			return nil, idErr
		}
		materialID, idErr = s.resolveMaterialID(ctx, ref)
		if idErr != nil {
			return nil, idErr
		}
		if _, getErr := s.store.GetMaterial(ctx, materialID); getErr != nil {
			return nil, dshErr("not-found", "资料不存在或已被删除")
		}
	}
	record := storage.MaterialUpload{
		ID: id, Name: name, FolderID: strings.TrimSpace(dshString(payload, "folderId")),
		Mode: mode, MaterialID: materialID,
		SizeBytes: size, ChunkCount: chunkCount, ChunkBytes: chunkBytes,
	}
	if err := s.store.CreateMaterialUpload(ctx, record, s.now()); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return map[string]any{
		"uploadId": id, "chunkCount": chunkCount, "chunkBytes": chunkBytes,
		"received": make([]bool, chunkCount), "complete": false,
	}, nil
}

func (s *Service) resolveUploadID(ctx context.Context, value string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" {
		return "", dshErr("invalid", "缺少 uploadId")
	}
	if _, err := s.store.GetMaterialUpload(ctx, id); err != nil {
		return "", dshErr("not-found", "上传会话不存在或已过期，请重新上传")
	}
	return id, nil
}

func uploadReceivedView(record storage.MaterialUpload) ([]bool, bool) {
	complete := len(record.Received) > 0
	for _, got := range record.Received {
		if !got {
			complete = false
			break
		}
	}
	return record.Received, complete
}

// dshUploadChunk stages one base64 chunk. Re-sending a chunk is harmless: the
// file is replaced and the received mask stays the same.
func (s *Service) dshUploadChunk(ctx context.Context, payload map[string]any) (any, error) {
	uploadID, err := s.resolveUploadID(ctx, dshString(payload, "uploadId"))
	if err != nil {
		return nil, err
	}
	record, err := s.store.GetMaterialUpload(ctx, uploadID)
	if err != nil {
		return nil, dshErr("not-found", "上传会话不存在或已过期，请重新上传")
	}
	index := int(dshInt64(payload, "index"))
	if index < 0 || index >= record.ChunkCount {
		return nil, dshErr("invalid", "分块序号超出范围")
	}
	data, err := dshDecodeBase64(dshString(payload, "base64"))
	if err != nil {
		return nil, dshErr("invalid", "文件分块不是有效的 base64")
	}
	expected := record.ChunkBytes
	if index == record.ChunkCount-1 {
		expected = int(record.SizeBytes) - index*record.ChunkBytes
	}
	if len(data) != expected {
		return nil, dshErr("invalid", "文件分块大小不一致，请重新上传")
	}
	dir := s.uploadStagingDir(uploadID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	target := filepath.Join(dir, chunkFileName(index))
	s.uploadMu.Lock()
	err = writeFileAtomic(target, data)
	s.uploadMu.Unlock()
	if err != nil {
		return nil, err
	}
	updated, err := s.store.MarkMaterialUploadChunk(ctx, uploadID, index, s.now())
	if err != nil {
		return nil, err
	}
	received, complete := uploadReceivedView(updated)
	return map[string]any{
		"uploadId": uploadID, "received": received, "complete": complete,
		"receivedCount": countTrue(received), "chunkCount": updated.ChunkCount,
	}, nil
}

func chunkFileName(index int) string {
	return "chunk-" + strconv.Itoa(index) + ".bin"
}

func countTrue(values []bool) int {
	total := 0
	for _, value := range values {
		if value {
			total++
		}
	}
	return total
}

func writeFileAtomic(target string, data []byte) error {
	temp := target + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, target)
}

// dshUploadCommit joins the staged chunks and turns them into a material,
// exactly like a one-shot upload does.
func (s *Service) dshUploadCommit(ctx context.Context, payload map[string]any) (any, error) {
	uploadID, err := s.resolveUploadID(ctx, dshString(payload, "uploadId"))
	if err != nil {
		return nil, err
	}
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	record, err := s.store.GetMaterialUpload(ctx, uploadID)
	if err != nil {
		return nil, dshErr("not-found", "上传会话不存在或已过期，请重新上传")
	}
	received, complete := uploadReceivedView(record)
	if !complete {
		return nil, dshErr("incomplete", "文件还没传完，请重试上传（已收到 "+strconv.Itoa(countTrue(received))+" / "+strconv.Itoa(record.ChunkCount)+" 块）")
	}
	dir := s.uploadStagingDir(uploadID)
	var assembled strings.Builder
	assembled.Grow(int(record.SizeBytes))
	for index := 0; index < record.ChunkCount; index++ {
		file, openErr := os.Open(filepath.Join(dir, chunkFileName(index)))
		if openErr != nil {
			return nil, dshErr("incomplete", "上传的分块丢失了，请重新上传")
		}
		_, copyErr := io.Copy(&assembled, file)
		_ = file.Close()
		if copyErr != nil {
			return nil, copyErr
		}
	}
	data := []byte(assembled.String())
	if int64(len(data)) != record.SizeBytes {
		return nil, dshErr("incomplete", "上传的文件大小不一致，请重新上传")
	}
	var result any
	switch record.Mode {
	case "original":
		result, err = s.attachMaterialOriginal(ctx, record.MaterialID, data)
	case "assessment":
		result, err = s.ingestAssessmentUpload(ctx, record.MaterialID, record.Name, data)
	default:
		result, err = s.ingestUploadedMaterial(ctx, record.Name, record.FolderID, data)
	}
	if err != nil {
		return nil, err
	}
	_ = os.RemoveAll(dir)
	_ = s.store.DeleteMaterialUpload(ctx, uploadID)
	return result, nil
}

// dshUploadAbort drops a staging session, e.g. when the learner cancels.
func (s *Service) dshUploadAbort(ctx context.Context, payload map[string]any) (any, error) {
	uploadID := strings.TrimSpace(dshString(payload, "uploadId"))
	if uploadID != "" {
		_ = os.RemoveAll(s.uploadStagingDir(uploadID))
		_ = s.store.DeleteMaterialUpload(ctx, uploadID)
	}
	return map[string]any{"removed": uploadID}, nil
}
