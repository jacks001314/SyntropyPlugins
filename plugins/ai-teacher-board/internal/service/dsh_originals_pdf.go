package service

import (
	"context"
	"encoding/base64"
	"io"
	"os"

	storage "ai_teacher_board/internal/storage/sqlite"
)

// The original PDF of a material. The page reader in the app view embeds
// pdf.js and renders these bytes, so formulas, figures, tables and diagrams
// come back exactly as the file prints them. The bytes never travel through
// the JSON bridge in one piece: the page is read in ranges (material/original-part),
// each well under the platform's 1 MiB request cap.

const (
	// A teacher.dsh request is capped at 1 MiB by the platform gateway, but the
	// *response* travels as one supervisor JSONL frame, capped at 4 MiB
	// (supervisor.maxFrameBytes). Base64 expands bytes by 4/3, so a part must
	// stay under 3 MiB of raw bytes (4 MiB of base64) for the response to fit.
	originalPartDefault = 2 << 20
	originalPartMax     = 3 << 20
)

func dshEncodeBase64(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}

func (s *Service) originalMeta(ctx context.Context, materialID string) map[string]any {
	info, err := s.store.MaterialOriginalFor(ctx, materialID)
	if err != nil {
		return nil
	}
	return map[string]any{"bytes": info.Bytes, "sha256": info.SHA256, "mime": "application/pdf"}
}

// dshOriginalPart returns the bytes [from, to) of a kept PDF as base64. A
// missing original yields {data:"", mime:""} so the reader can show its clear
// "no original" path instead of failing the page.
func (s *Service) dshOriginalPart(ctx context.Context, payload map[string]any) (any, error) {
	id, err := dshRequireID(payload, "id", "资料")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveMaterialID(ctx, id)
	if err != nil {
		return map[string]any{"data": "", "mime": "", "from": 0, "to": 0}, nil
	}
	info, err := s.store.MaterialOriginalFor(ctx, goID)
	if err != nil {
		return map[string]any{"data": "", "mime": "", "from": 0, "to": 0}, nil
	}
	from := dshInt64(payload, "from")
	part, err := s.readOriginalRange(goID, int64(info.Bytes), from, dshInt64(payload, "to"))
	if err != nil {
		return map[string]any{"data": "", "mime": "", "from": 0, "to": 0}, nil
	}
	return map[string]any{
		"data": dshEncodeBase64(part), "mime": "application/pdf",
		"from": from, "to": from + int64(len(part)),
		"total": info.Bytes, "sha256": info.SHA256,
	}, nil
}

// readOriginalRange reads at most originalPartMax bytes starting at from. A
// request without a range reads the first default-sized part.
func (s *Service) readOriginalRange(materialID string, total, from, to int64) ([]byte, error) {
	if from < 0 {
		from = 0
	}
	if to <= from {
		to = from + originalPartDefault
	}
	if to > total {
		to = total
	}
	if from >= total {
		return []byte{}, nil
	}
	if to-from > originalPartMax {
		to = from + originalPartMax
	}
	file, err := os.Open(s.store.MaterialOriginalPath(materialID))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if _, err := file.Seek(from, io.SeekStart); err != nil {
		return nil, err
	}
	buffer := make([]byte, to-from)
	if _, err := io.ReadFull(file, buffer); err != nil {
		return nil, err
	}
	return buffer, nil
}

// dshMaterialOriginalStatus reports whether an original PDF is kept for a
// material, without moving its bytes.
func (s *Service) dshMaterialOriginalStatus(ctx context.Context, payload map[string]any) (any, error) {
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
	result := map[string]any{"id": dshID("material", record.ID), "pages": record.Pages, "kind": record.Kind, "original": nil}
	if original := s.originalMeta(ctx, record.ID); original != nil {
		result["original"] = original
	}
	return result, nil
}

var _ = storage.MaterialRecord{}
