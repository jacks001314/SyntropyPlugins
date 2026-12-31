package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// MaterialUpload is one resumable chunked upload. The platform app bridge
// caps a single request at about 1 MiB, so larger files arrive as several
// smaller base64 chunks; the staging row remembers which chunks are in.
type MaterialUpload struct {
	ID         string
	Name       string
	FolderID   string
	Mode       string // "" for a new material, "original" to give a kept material its file back
	MaterialID string // the Go material id when Mode is "original"
	SizeBytes  int64
	ChunkCount int
	ChunkBytes int
	Received   []bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (s *Store) CreateMaterialUpload(ctx context.Context, value MaterialUpload, now time.Time) error {
	mask := strings.Repeat("0", value.ChunkCount)
	_, err := s.db.ExecContext(ctx, `INSERT INTO material_uploads(id,name,folder_id,mode,material_id,size_bytes,chunk_count,chunk_bytes,received_mask,created_at_ns,updated_at_ns)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`, value.ID, value.Name, value.FolderID, value.Mode, value.MaterialID, value.SizeBytes, value.ChunkCount, value.ChunkBytes, mask, now.UnixNano(), now.UnixNano())
	return err
}

func (s *Store) GetMaterialUpload(ctx context.Context, id string) (MaterialUpload, error) {
	var value MaterialUpload
	var mask string
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT id,name,folder_id,mode,material_id,size_bytes,chunk_count,chunk_bytes,received_mask,created_at_ns,updated_at_ns FROM material_uploads WHERE id=?`, id).Scan(
		&value.ID, &value.Name, &value.FolderID, &value.Mode, &value.MaterialID, &value.SizeBytes, &value.ChunkCount, &value.ChunkBytes, &mask, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return MaterialUpload{}, ErrNotFound
	}
	if err != nil {
		return MaterialUpload{}, err
	}
	value.Received = make([]bool, value.ChunkCount)
	for index, flag := range mask {
		if index < len(value.Received) && flag == '1' {
			value.Received[index] = true
		}
	}
	value.CreatedAt, value.UpdatedAt = unixTime(created), unixTime(updated)
	return value, nil
}

// MarkMaterialUploadChunk records that the chunk at index has been staged.
// The operation is idempotent: a retried chunk keeps the same mask.
func (s *Store) MarkMaterialUploadChunk(ctx context.Context, id string, index int, now time.Time) (MaterialUpload, error) {
	current, err := s.GetMaterialUpload(ctx, id)
	if err != nil {
		return MaterialUpload{}, err
	}
	if index < 0 || index >= current.ChunkCount {
		return MaterialUpload{}, ErrNotFound
	}
	mask := make([]byte, current.ChunkCount)
	for i := range mask {
		if current.Received[i] {
			mask[i] = '1'
		} else {
			mask[i] = '0'
		}
	}
	if mask[index] == '1' {
		return current, nil
	}
	mask[index] = '1'
	if _, err := s.db.ExecContext(ctx, `UPDATE material_uploads SET received_mask=?,updated_at_ns=? WHERE id=?`, string(mask), now.UnixNano(), id); err != nil {
		return MaterialUpload{}, err
	}
	current.Received[index] = true
	current.UpdatedAt = now
	return current, nil
}

func (s *Store) DeleteMaterialUpload(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM material_uploads WHERE id=?`, id)
	return err
}

// PruneMaterialUploads drops staging rows that have not been touched since
// the given time, so abandoned uploads do not accumulate forever.
func (s *Store) PruneMaterialUploads(ctx context.Context, before time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM material_uploads WHERE updated_at_ns < ?`, before.UnixNano())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM material_uploads WHERE id=?`, id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}
