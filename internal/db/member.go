package db

import (
	"database/sql"
	"errors"
	"time"
)

func (d *DB) AddMembers(projectID int64, ids []int64) (int, error) {
	tx, err := d.sql.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	n := 0
	for _, id := range ids {
		res, err := tx.Exec(`
			INSERT INTO memberships(image_id, project_id, status, exported_at, export_name, created_at)
			VALUES(?, ?, ?, 0, '', ?)
			ON CONFLICT(image_id, project_id) DO NOTHING`,
			id, projectID, MemberPending, now)
		if err != nil {
			return 0, err
		}
		aff, _ := res.RowsAffected()
		n += int(aff)
		if _, err := tx.Exec(`UPDATE images SET status = ?, updated_at = ? WHERE id = ? AND status = ?`,
			StatusUnreviewed, now, id, StatusArchived); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func (d *DB) SetMemberStatus(projectID int64, ids []int64, status string) (int, error) {
	tx, err := d.sql.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	n := 0
	seen := map[int64]struct{}{}
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		res, err := tx.Exec(`UPDATE memberships SET status = ? WHERE project_id = ? AND image_id = ?`, status, projectID, id)
		if err != nil {
			return 0, err
		}
		aff, _ := res.RowsAffected()
		if aff == 0 {
			res, err = tx.Exec(`
				INSERT INTO memberships(image_id, project_id, status, exported_at, export_name, created_at)
				VALUES(?, ?, ?, 0, '', ?)`, id, projectID, status, now)
			if err != nil {
				return 0, err
			}
			aff, _ = res.RowsAffected()
		}
		n += int(aff)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func (d *DB) MemberStatus(projectID, imageID int64) (string, int64, string, error) {
	var status, name string
	var exported int64
	err := d.sql.QueryRow(`SELECT status, exported_at, export_name FROM memberships WHERE project_id = ? AND image_id = ?`, projectID, imageID).Scan(&status, &exported, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, "", ErrNotFound
	}
	return status, exported, name, err
}

func (d *DB) MarkExported(projectID, imageID int64, name string) error {
	res, err := d.sql.Exec(`UPDATE memberships SET exported_at = ?, export_name = ? WHERE project_id = ? AND image_id = ? AND status = ?`,
		time.Now().UnixMilli(), name, projectID, imageID, MemberSelected)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) UnexportedSelected(projectID int64, only []int64) ([]int64, error) {
	q := `
		SELECT m.image_id FROM memberships m
		JOIN images i ON i.id = m.image_id
		WHERE m.project_id = ? AND m.status = ? AND m.exported_at = 0 AND i.status <> 'rejected' AND i.missing = 0`
	args := []any{projectID, MemberSelected}
	if len(only) > 0 {
		q += ` AND m.image_id IN (`
		for i, id := range only {
			if i > 0 {
				q += ","
			}
			q += "?"
			args = append(args, id)
		}
		q += `)`
	}
	q += ` ORDER BY i.mtime_ms DESC, i.id DESC`
	rows, err := d.sql.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (d *DB) CountExported(projectID int64) (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM memberships WHERE project_id = ? AND status = ? AND exported_at > 0`, projectID, MemberSelected).Scan(&n)
	return n, err
}

func (d *DB) MemberCounts(projectID int64) (map[string]int, error) {
	out := map[string]int{MemberPending: 0, MemberSelected: 0, MemberPassed: 0}
	if projectID == 0 {
		return out, nil
	}
	rows, err := d.sql.Query(`
		SELECT m.status, COUNT(*) FROM memberships m
		JOIN images i ON i.id = m.image_id
		WHERE m.project_id = ? AND i.status <> 'rejected'
		GROUP BY m.status`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

func (d *DB) SetNote(id int64, note string) error {
	res, err := d.sql.Exec(`UPDATE images SET note = ?, updated_at = ? WHERE id = ?`, note, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) FindLiveByFingerprint(fp string) (ImageHead, bool, error) {
	if fp == "" {
		return ImageHead{}, false, nil
	}
	var h ImageHead
	var missing int
	err := d.sql.QueryRow(`
		SELECT id, source_id, path, size, mtime_ms, missing, status
		FROM images WHERE fingerprint = ? AND missing = 0
		ORDER BY id ASC LIMIT 1`, fp).Scan(&h.ID, &h.SourceID, &h.Path, &h.Size, &h.Mtime, &missing, &h.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return ImageHead{}, false, nil
	}
	if err != nil {
		return ImageHead{}, false, err
	}
	h.Missing = missing == 1
	return h, true, nil
}

func (d *DB) FindLostByFingerprint(fp string) (ImageHead, bool, error) {
	if fp == "" {
		return ImageHead{}, false, nil
	}
	var live int
	if err := d.sql.QueryRow(`SELECT COUNT(*) FROM images WHERE fingerprint = ? AND missing = 0`, fp).Scan(&live); err != nil {
		return ImageHead{}, false, err
	}
	if live > 0 {
		return ImageHead{}, false, nil
	}
	var h ImageHead
	var missing int
	err := d.sql.QueryRow(`
		SELECT id, source_id, path, size, mtime_ms, missing, status
		FROM images WHERE fingerprint = ? AND missing = 1
		ORDER BY id ASC LIMIT 1`, fp).Scan(&h.ID, &h.SourceID, &h.Path, &h.Size, &h.Mtime, &missing, &h.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return ImageHead{}, false, nil
	}
	if err != nil {
		return ImageHead{}, false, err
	}
	h.Missing = true
	return h, true, nil
}

func (d *DB) ReclaimImage(id, sourceID int64, in NewImage, fp, rev string) error {
	res, err := d.sql.Exec(`
		UPDATE images
		SET source_id = ?, path = ?, filename = ?, ext = ?, size = ?, mtime_ms = ?, width = ?, height = ?, prompt = ?,
			fingerprint = ?, missing = 0, thumb_mtime_ms = 0, rev = ?, updated_at = ?
		WHERE id = ?`,
		sourceID, in.Path, in.Filename, in.Ext, in.Size, in.Mtime, in.Width, in.Height, in.Prompt, fp, rev, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) SetFingerprint(id int64, fp string) error {
	_, err := d.sql.Exec(`UPDATE images SET fingerprint = ? WHERE id = ? AND fingerprint = ''`, fp, id)
	return err
}

func (d *DB) AddAlias(imageID int64, path string) error {
	_, err := d.sql.Exec(`INSERT INTO image_aliases(image_id, path, lost) VALUES(?, ?, 0)
		ON CONFLICT(path) DO UPDATE SET lost = 0`, imageID, path)
	return err
}

func (d *DB) FindAlias(path string) (int64, bool, bool, error) {
	var imageID int64
	var lost int
	err := d.sql.QueryRow(`SELECT image_id, lost FROM image_aliases WHERE path = ?`, path).Scan(&imageID, &lost)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, false, nil
	}
	if err != nil {
		return 0, false, false, err
	}
	return imageID, lost == 1, true, nil
}

func (d *DB) ListAliases(imageID int64) ([]string, error) {
	rows, err := d.sql.Query(`SELECT path FROM image_aliases WHERE image_id = ? ORDER BY id ASC`, imageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) ListAliasPaths() ([]PathRow, error) {
	rows, err := d.sql.Query(`SELECT id, path, lost FROM image_aliases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PathRow
	for rows.Next() {
		var r PathRow
		var lost int
		if err := rows.Scan(&r.ID, &r.Path, &lost); err != nil {
			return nil, err
		}
		r.Missing = lost == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *DB) MarkAliasPath(path string, lost bool) error {
	flag := 0
	if lost {
		flag = 1
	}
	_, err := d.sql.Exec(`UPDATE image_aliases SET lost = ? WHERE path = ?`, flag, path)
	return err
}

func (d *DB) SetAliasLost(ids []int64, lost bool) error {
	if len(ids) == 0 {
		return nil
	}
	flag := 0
	if lost {
		flag = 1
	}
	for _, id := range ids {
		if _, err := d.sql.Exec(`UPDATE image_aliases SET lost = ? WHERE id = ? AND lost <> ?`, flag, id, flag); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) RejectedPaths() ([]string, error) {
	rows, err := d.sql.Query(`
		SELECT path FROM images WHERE status = 'rejected'
		UNION
		SELECT a.path FROM image_aliases a
		JOIN images i ON i.id = a.image_id
		WHERE i.status = 'rejected'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	seen := map[string]struct{}{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out, rows.Err()
}
