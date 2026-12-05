// Package db stores the review index. Rows point at files; nothing here
// writes to those files.
package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	StatusUnreviewed = "unreviewed"
	StatusArchived   = "archived"
	StatusRejected   = "rejected"
)

var ErrNotFound = errors.New("not found")

func ValidStatus(s string) bool {
	switch s {
	case StatusUnreviewed, StatusArchived, StatusRejected:
		return true
	default:
		return false
	}
}

type DB struct {
	sql *sql.DB
}

type Source struct {
	ID        int64  `json:"id"`
	Path      string `json:"path"`
	ProjectID int64  `json:"project_id"`
	CreatedAt int64  `json:"created_at"`
	Images    int    `json:"images"`
	Missing   int    `json:"missing"`
}

// Project is a review scope plus the folder exports are copied into.
// Dir is the path the user chose. DirKey is the resolved identity.
type Project struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Dir        string `json:"dir"`
	DirKey     string `json:"-"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
	DirMissing bool   `json:"dir_missing"`
	Unreviewed int    `json:"unreviewed"`
	Archived   int    `json:"archived"`
	Rejected   int    `json:"rejected"`
	Sources    int    `json:"sources"`
}

type Image struct {
	ID           int64    `json:"id"`
	SourceID     int64    `json:"source_id"`
	ProjectID    int64    `json:"project_id,omitempty"`
	SourcePath   string   `json:"source_path,omitempty"`
	Path         string   `json:"path,omitempty"`
	Filename     string   `json:"filename"`
	Ext          string   `json:"ext"`
	Size         int64    `json:"size"`
	Mtime        int64    `json:"mtime"`
	Width        int      `json:"width"`
	Height       int      `json:"height"`
	Status       string   `json:"status"`
	Missing      bool     `json:"missing"`
	AddedAt      int64    `json:"added_at"`
	UpdatedAt    int64    `json:"updated_at"`
	Prompt       string   `json:"prompt,omitempty"`
	HasPrompt    bool     `json:"has_prompt"`
	Rev          string   `json:"rev,omitempty"`
	Note         string   `json:"note,omitempty"`
	Fingerprint  string   `json:"fingerprint,omitempty"`
	ExtraCopies  int      `json:"extra_copies,omitempty"`
	MemberStatus string   `json:"member_status,omitempty"`
	ExportedAt   int64    `json:"exported_at,omitempty"`
	ExportName   string   `json:"export_name,omitempty"`
	Aliases      []string `json:"aliases,omitempty"`
	ThumbFor     int64    `json:"-"`
}

// ImageKey identifies an indexed file without loading its metadata.
type ImageKey struct {
	ID        int64
	SourceID  int64
	ProjectID int64
	Path      string
	Rev       string
	Missing   bool
}

type ImageHead struct {
	ID       int64
	SourceID int64
	Path     string
	Size     int64
	Mtime    int64
	Missing  bool
	Status   string
}

type PathRow struct {
	ID      int64
	Path    string
	Missing bool
}

type Share struct {
	ID           int64  `json:"id"`
	ImageID      int64  `json:"image_id,omitempty"`
	URL          string `json:"url"`
	Filename     string `json:"filename"`
	OriginalPath string `json:"original_path"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	HostName     string `json:"host_name"`
	CreatedAt    int64  `json:"created_at"`
	Rev          string `json:"rev,omitempty"`
}

type ListQuery struct {
	Status       string
	SourceID     int64
	ProjectID    int64
	MemberStatus string
	Aspect       string
	Q            string
	Sort         string
	Limit        int
	Offset       int
}

const (
	MemberPending  = "pending"
	MemberSelected = "selected"
	MemberPassed   = "passed"
)

func ValidMemberStatus(s string) bool {
	switch s {
	case MemberPending, MemberSelected, MemberPassed:
		return true
	default:
		return false
	}
}

func Open(path string) (*DB, error) {
	dsn := sqliteDSN(path)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	d := &DB{sql: sqlDB}
	if err := d.migrate(); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return d, nil
}

func sqliteDSN(path string) string {
	p := filepath.ToSlash(path)
	p = strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23", " ", "%20").Replace(p)
	return "file:" + p + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
}

func (d *DB) Close() error { return d.sql.Close() }

func (d *DB) migrate() error {
	if _, err := d.sql.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return err
	}
	var fk int
	if err := d.sql.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		return err
	}
	if fk != 1 {
		return fmt.Errorf("sqlite foreign_keys pragma is off")
	}
	var ver int
	if err := d.sql.QueryRow(`PRAGMA user_version`).Scan(&ver); err != nil {
		return err
	}
	if ver < 1 {
		if err := execScript(d.sql, schemaV1); err != nil {
			return err
		}
		if _, err := d.sql.Exec(`PRAGMA user_version = 1`); err != nil {
			return err
		}
	}
	if ver < 2 {
		if err := execScript(d.sql, schemaV2); err != nil {
			return err
		}
		if _, err := d.sql.Exec(`PRAGMA user_version = 2`); err != nil {
			return err
		}
	}
	if ver < 3 {
		if err := execScript(d.sql, schemaV3); err != nil {
			return err
		}
		if err := d.backfillRev(); err != nil {
			return err
		}
		if _, err := d.sql.Exec(`PRAGMA user_version = 3`); err != nil {
			return err
		}
	}
	if ver < 4 {
		if err := execScript(d.sql, schemaV4); err != nil {
			return err
		}
		if _, err := d.sql.Exec(`PRAGMA user_version = 4`); err != nil {
			return err
		}
	}
	return nil
}

func newRev() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func (d *DB) backfillRev() error {
	for _, table := range []string{"images", "share_links"} {
		rows, err := d.sql.Query(`SELECT id FROM ` + table + ` WHERE rev IS NULL OR rev = ''`)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := d.sql.Exec(`UPDATE `+table+` SET rev = ? WHERE id = ? AND (rev IS NULL OR rev = '')`, newRev(), id); err != nil {
				return err
			}
		}
	}
	return nil
}

func execScript(sqlDB *sql.DB, script string) error {
	for _, stmt := range strings.Split(script, ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := sqlDB.Exec(stmt); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	return nil
}

const schemaV1 = `
CREATE TABLE IF NOT EXISTS sources (
	id INTEGER PRIMARY KEY,
	path TEXT NOT NULL UNIQUE,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS images (
	id INTEGER PRIMARY KEY,
	source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
	path TEXT NOT NULL UNIQUE,
	filename TEXT NOT NULL,
	ext TEXT NOT NULL,
	size INTEGER NOT NULL,
	mtime_ms INTEGER NOT NULL,
	width INTEGER NOT NULL DEFAULT 0,
	height INTEGER NOT NULL DEFAULT 0,
	prompt TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'unreviewed',
	missing INTEGER NOT NULL DEFAULT 0,
	thumb_mtime_ms INTEGER NOT NULL DEFAULT 0,
	added_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_images_status_mtime ON images(status, mtime_ms DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_images_source ON images(source_id);

CREATE TABLE IF NOT EXISTS share_links (
	id INTEGER PRIMARY KEY,
	image_id INTEGER REFERENCES images(id) ON DELETE SET NULL,
	url TEXT NOT NULL,
	filename TEXT NOT NULL,
	original_path TEXT NOT NULL,
	width INTEGER NOT NULL DEFAULT 0,
	height INTEGER NOT NULL DEFAULT 0,
	host_name TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_shares_created ON share_links(created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`

const schemaV2 = `
CREATE TABLE IF NOT EXISTS projects (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	dir TEXT NOT NULL,
	dir_key TEXT NOT NULL UNIQUE,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

ALTER TABLE sources ADD COLUMN project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE;

ALTER TABLE images ADD COLUMN project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS idx_sources_project ON sources(project_id);

CREATE INDEX IF NOT EXISTS idx_images_project_status ON images(project_id, status, mtime_ms DESC, id DESC);
`

const schemaV3 = `
ALTER TABLE images ADD COLUMN rev TEXT NOT NULL DEFAULT '';
ALTER TABLE share_links ADD COLUMN rev TEXT NOT NULL DEFAULT '';
`

const schemaV4 = `
ALTER TABLE images ADD COLUMN note TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN fingerprint TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS memberships (
	image_id INTEGER NOT NULL REFERENCES images(id) ON DELETE CASCADE,
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	status TEXT NOT NULL DEFAULT 'pending',
	exported_at INTEGER NOT NULL DEFAULT 0,
	export_name TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	PRIMARY KEY (image_id, project_id)
);

CREATE INDEX IF NOT EXISTS idx_membership_project ON memberships(project_id, status);

CREATE TABLE IF NOT EXISTS image_aliases (
	id INTEGER PRIMARY KEY,
	image_id INTEGER NOT NULL REFERENCES images(id) ON DELETE CASCADE,
	path TEXT NOT NULL UNIQUE,
	lost INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_images_fingerprint ON images(fingerprint);
`

func (d *DB) AddSource(path string, projectID int64) (Source, error) {
	now := time.Now().UnixMilli()
	var pid any
	if projectID > 0 {
		pid = projectID
	}
	res, err := d.sql.Exec(`INSERT INTO sources(path, created_at, project_id) VALUES(?, ?, ?)`, path, now, pid)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Source{}, errUnique
		}
		return Source{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Source{}, err
	}
	return Source{ID: id, Path: path, ProjectID: projectID, CreatedAt: now}, nil
}

var errUnique = errors.New("unique")

func IsUnique(err error) bool { return errors.Is(err, errUnique) }

func (d *DB) ListSources() ([]Source, error) {
	return d.listSources("", nil)
}

func (d *DB) ListProjectSources(projectID int64) ([]Source, error) {
	return d.listSources(`WHERE s.project_id = ?`, []any{projectID})
}

func (d *DB) ListUnassignedSources() ([]Source, error) {
	return d.listSources(`WHERE s.project_id IS NULL`, nil)
}

func (d *DB) listSources(where string, args []any) ([]Source, error) {
	rows, err := d.sql.Query(`
		SELECT s.id, s.path, s.created_at, COALESCE(s.project_id, 0),
			COUNT(i.id),
			COALESCE(SUM(CASE WHEN i.missing = 1 THEN 1 ELSE 0 END), 0)
		FROM sources s
		LEFT JOIN images i ON i.source_id = s.id
		`+where+`
		GROUP BY s.id
		ORDER BY s.created_at ASC, s.id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Source{}
	for rows.Next() {
		var s Source
		var images, missing int64
		if err := rows.Scan(&s.ID, &s.Path, &s.CreatedAt, &s.ProjectID, &images, &missing); err != nil {
			return nil, err
		}
		s.Images = int(images)
		s.Missing = int(missing)
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) GetSource(id int64) (Source, error) {
	var s Source
	err := d.sql.QueryRow(`SELECT id, path, created_at, COALESCE(project_id, 0) FROM sources WHERE id = ?`, id).Scan(&s.ID, &s.Path, &s.CreatedAt, &s.ProjectID)
	if errors.Is(err, sql.ErrNoRows) {
		return Source{}, ErrNotFound
	}
	return s, err
}

func (d *DB) DeleteSource(id int64) ([]int64, error) {
	tx, err := d.sql.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sources WHERE id = ?`, id).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	rows, err := tx.Query(`SELECT id FROM images WHERE source_id = ?`, id)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM sources WHERE id = ?`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

func (d *DB) FindByPath(path string) (ImageHead, bool, error) {
	var h ImageHead
	var missing int
	err := d.sql.QueryRow(`
		SELECT id, source_id, path, size, mtime_ms, missing, status
		FROM images WHERE path = ?`, path).Scan(&h.ID, &h.SourceID, &h.Path, &h.Size, &h.Mtime, &missing, &h.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return ImageHead{}, false, nil
	}
	if err != nil {
		return ImageHead{}, false, err
	}
	h.Missing = missing == 1
	return h, true, nil
}

type NewImage struct {
	SourceID  int64
	ProjectID int64
	Path      string
	Filename  string
	Ext       string
	Size      int64
	Mtime     int64
	Width     int
	Height    int
	Prompt    string
}

func (d *DB) InsertImage(in NewImage) (int64, error) {
	now := time.Now().UnixMilli()
	var pid any
	if in.ProjectID > 0 {
		pid = in.ProjectID
	}
	rev := newRev()
	res, err := d.sql.Exec(`
		INSERT INTO images(source_id, project_id, path, filename, ext, size, mtime_ms, width, height, prompt, status, missing, thumb_mtime_ms, added_at, updated_at, rev)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, ?)`,
		in.SourceID, pid, in.Path, in.Filename, in.Ext, in.Size, in.Mtime, in.Width, in.Height, in.Prompt, StatusUnreviewed, now, now, rev)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (d *DB) UpdateImageFile(id int64, size, mtime int64, w, h int, prompt string) error {
	_, err := d.sql.Exec(`
		UPDATE images
		SET size = ?, mtime_ms = ?, width = ?, height = ?, prompt = ?, missing = 0, thumb_mtime_ms = 0, updated_at = ?
		WHERE id = ?`, size, mtime, w, h, prompt, time.Now().UnixMilli(), id)
	return err
}

func (d *DB) MarkPresent(id int64) error {
	_, err := d.sql.Exec(`UPDATE images SET missing = 0, updated_at = ? WHERE id = ? AND missing = 1`, time.Now().UnixMilli(), id)
	return err
}

func (d *DB) ListPaths() ([]PathRow, error) {
	rows, err := d.sql.Query(`SELECT id, path, missing FROM images`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PathRow
	for rows.Next() {
		var r PathRow
		var missing int
		if err := rows.Scan(&r.ID, &r.Path, &missing); err != nil {
			return nil, err
		}
		r.Missing = missing == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *DB) SetMissing(ids []int64, missing bool) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	flag := 0
	if missing {
		flag = 1
	}
	tx, err := d.sql.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	n := 0
	for _, id := range ids {
		res, err := tx.Exec(`UPDATE images SET missing = ?, updated_at = ? WHERE id = ? AND missing <> ?`, flag, now, id, flag)
		if err != nil {
			return 0, err
		}
		aff, _ := res.RowsAffected()
		n += int(aff)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func (d *DB) ListImages(q ListQuery) ([]Image, int, error) {
	where := []string{"1=1"}
	args := []any{}
	join := ""
	memberCols := `'', 0, ''`
	if q.ProjectID != 0 {
		join = `JOIN memberships m ON m.image_id = i.id AND m.project_id = ?`
		args = append(args, q.ProjectID)
		where = append(where, "i.status <> 'rejected'")
		if q.MemberStatus != "" {
			where = append(where, "m.status = ?")
			args = append(args, q.MemberStatus)
		}
		memberCols = `m.status, m.exported_at, m.export_name`
	} else if q.Status != "" {
		where = append(where, "i.status = ?")
		args = append(args, q.Status)
	}
	if q.SourceID != 0 {
		where = append(where, "i.source_id = ?")
		args = append(args, q.SourceID)
	}
	switch q.Aspect {
	case "landscape":
		where = append(where, "i.width > i.height AND i.height > 0")
	case "portrait":
		where = append(where, "i.height > i.width AND i.width > 0")
	case "square":
		where = append(where, "i.width > 0 AND i.width = i.height")
	}
	if s := strings.TrimSpace(q.Q); s != "" {
		like := likeWrap(s)
		where = append(where, "(i.filename LIKE ? ESCAPE '\\' OR i.prompt LIKE ? ESCAPE '\\')")
		args = append(args, like, like)
	}
	whereSQL := strings.Join(where, " AND ")
	var total int
	if err := d.sql.QueryRow(`SELECT COUNT(*) FROM images i `+join+` WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := q.Limit
	if limit <= 0 || limit > 1000 {
		limit = 400
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	listArgs := append(append([]any{}, args...), limit, q.Offset)
	rows, err := d.sql.Query(`
		SELECT i.id, i.source_id, COALESCE(i.project_id, 0), i.filename, i.ext, i.size, i.mtime_ms, i.width, i.height,
			i.status, i.missing, i.added_at, i.updated_at, i.rev, i.note, i.fingerprint,
			(SELECT COUNT(*) FROM image_aliases a WHERE a.image_id = i.id),
			`+memberCols+`,
			CASE WHEN i.prompt <> '' THEN 1 ELSE 0 END
		FROM images i
		`+join+`
		WHERE `+whereSQL+`
		ORDER BY `+orderSQL(q.Sort)+`
		LIMIT ? OFFSET ?`, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Image{}
	for rows.Next() {
		im, err := scanListImage(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, im)
	}
	return out, total, rows.Err()
}

func orderSQL(sort string) string {
	switch sort {
	case "mtime_asc":
		return "i.mtime_ms ASC, i.id ASC"
	case "added_desc":
		return "i.added_at DESC, i.id DESC"
	case "name_asc":
		return "i.filename COLLATE NOCASE ASC, i.id ASC"
	default:
		return "i.mtime_ms DESC, i.id DESC"
	}
}

type scanner interface{ Scan(...any) error }

func scanListImage(s scanner) (Image, error) {
	var im Image
	var missing, has int
	err := s.Scan(&im.ID, &im.SourceID, &im.ProjectID, &im.Filename, &im.Ext, &im.Size, &im.Mtime, &im.Width, &im.Height,
		&im.Status, &missing, &im.AddedAt, &im.UpdatedAt, &im.Rev, &im.Note, &im.Fingerprint, &im.ExtraCopies,
		&im.MemberStatus, &im.ExportedAt, &im.ExportName, &has)
	im.Missing = missing == 1
	im.HasPrompt = has == 1
	return im, err
}

func (d *DB) GetImage(id int64) (Image, error) {
	row := d.sql.QueryRow(`
		SELECT i.id, i.source_id, COALESCE(i.project_id, 0), s.path, i.path, i.filename, i.ext, i.size, i.mtime_ms, i.width, i.height,
			i.status, i.missing, i.added_at, i.updated_at, i.prompt, i.thumb_mtime_ms, i.rev, i.note, i.fingerprint
		FROM images i
		JOIN sources s ON s.id = i.source_id
		WHERE i.id = ?`, id)
	var im Image
	var missing int
	err := row.Scan(&im.ID, &im.SourceID, &im.ProjectID, &im.SourcePath, &im.Path, &im.Filename, &im.Ext, &im.Size, &im.Mtime,
		&im.Width, &im.Height, &im.Status, &missing, &im.AddedAt, &im.UpdatedAt, &im.Prompt, &im.ThumbFor, &im.Rev, &im.Note, &im.Fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return Image{}, ErrNotFound
	}
	if err != nil {
		return Image{}, err
	}
	im.Missing = missing == 1
	im.HasPrompt = im.Prompt != ""
	aliases, err := d.ListAliases(im.ID)
	if err != nil {
		return Image{}, err
	}
	im.Aliases = aliases
	im.ExtraCopies = len(aliases)
	return im, nil
}

func (d *DB) SetStatus(ids []int64, status string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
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
		res, err := tx.Exec(`UPDATE images SET status = ?, updated_at = ? WHERE id = ?`, status, now, id)
		if err != nil {
			return 0, err
		}
		aff, _ := res.RowsAffected()
		n += int(aff)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func (d *DB) SetThumb(id int64, w, h int, fileMtime int64) error {
	_, err := d.sql.Exec(`UPDATE images SET width = CASE WHEN width = 0 THEN ? ELSE width END,
		height = CASE WHEN height = 0 THEN ? ELSE height END,
		thumb_mtime_ms = ? WHERE id = ?`, w, h, fileMtime, id)
	return err
}

func (d *DB) Counts(projectID int64) (map[string]int, int, error) {
	counts := map[string]int{StatusUnreviewed: 0, StatusArchived: 0, StatusRejected: 0}
	q := `SELECT status, COUNT(*) FROM images`
	var args []any
	if projectID != 0 {
		q += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	q += ` GROUP BY status`
	rows, err := d.sql.Query(q, args...)
	if err != nil {
		return nil, 0, err
	}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			rows.Close()
			return nil, 0, err
		}
		counts[status] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var missing int
	missQ := `SELECT COUNT(*) FROM images WHERE missing = 1`
	var missArgs []any
	if projectID != 0 {
		missQ += ` AND project_id = ?`
		missArgs = append(missArgs, projectID)
	}
	if err := d.sql.QueryRow(missQ, missArgs...).Scan(&missing); err != nil {
		return nil, 0, err
	}
	return counts, missing, nil
}

func (d *DB) MissingIDs(projectID int64) ([]int64, error) {
	q := `SELECT id FROM images WHERE missing = 1`
	var args []any
	if projectID != 0 {
		q += ` AND project_id = ?`
		args = append(args, projectID)
	}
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

func (d *DB) DeleteIDs(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if _, err := tx.Exec(`DELETE FROM images WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *DB) AddShare(s Share) (Share, error) {
	var img any
	if s.ImageID > 0 {
		img = s.ImageID
	}
	if s.Rev == "" {
		s.Rev = newRev()
	}
	res, err := d.sql.Exec(`
		INSERT INTO share_links(image_id, url, filename, original_path, width, height, host_name, created_at, rev)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		img, s.URL, s.Filename, s.OriginalPath, s.Width, s.Height, s.HostName, s.CreatedAt, s.Rev)
	if err != nil {
		return Share{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Share{}, err
	}
	s.ID = id
	return s, nil
}

func (d *DB) ListShares(offset, limit int) ([]Share, int, error) {
	var total int
	if err := d.sql.QueryRow(`SELECT COUNT(*) FROM share_links`).Scan(&total); err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := d.sql.Query(`
		SELECT id, image_id, url, filename, original_path, width, height, host_name, created_at, rev
		FROM share_links ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Share{}
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sh)
	}
	return out, total, rows.Err()
}

func scanShare(s scanner) (Share, error) {
	var sh Share
	var img sql.NullInt64
	err := s.Scan(&sh.ID, &img, &sh.URL, &sh.Filename, &sh.OriginalPath, &sh.Width, &sh.Height, &sh.HostName, &sh.CreatedAt, &sh.Rev)
	if img.Valid {
		sh.ImageID = img.Int64
	}
	return sh, err
}

func (d *DB) DeleteShare(id int64) error {
	res, err := d.sql.Exec(`DELETE FROM share_links WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) CountShares() (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM share_links`).Scan(&n)
	return n, err
}

func (d *DB) GetSetting(key string) (string, bool, error) {
	var v string
	err := d.sql.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (d *DB) SetSetting(key, value string) error {
	_, err := d.sql.Exec(`INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// SetImagePath rewrites an index path. It exists so tests can simulate a corrupted row.
func (d *DB) SetImagePath(id int64, path string) error {
	res, err := d.sql.Exec(`UPDATE images SET path = ? WHERE id = ?`, path, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

var ErrAssigned = errors.New("source already assigned")

func (d *DB) ListProjects() ([]Project, error) {
	rows, err := d.sql.Query(`
		SELECT p.id, p.name, p.dir, p.dir_key, p.created_at, p.updated_at,
			(SELECT COUNT(*) FROM images i WHERE i.project_id = p.id AND i.status = 'unreviewed'),
			(SELECT COUNT(*) FROM images i WHERE i.project_id = p.id AND i.status = 'archived'),
			(SELECT COUNT(*) FROM images i WHERE i.project_id = p.id AND i.status = 'rejected'),
			(SELECT COUNT(*) FROM sources s WHERE s.project_id = p.id)
		FROM projects p
		ORDER BY p.created_at ASC, p.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) GetProject(id int64) (Project, error) {
	row := d.sql.QueryRow(`
		SELECT p.id, p.name, p.dir, p.dir_key, p.created_at, p.updated_at,
			(SELECT COUNT(*) FROM images i WHERE i.project_id = p.id AND i.status = 'unreviewed'),
			(SELECT COUNT(*) FROM images i WHERE i.project_id = p.id AND i.status = 'archived'),
			(SELECT COUNT(*) FROM images i WHERE i.project_id = p.id AND i.status = 'rejected'),
			(SELECT COUNT(*) FROM sources s WHERE s.project_id = p.id)
		FROM projects p WHERE p.id = ?`, id)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	return p, err
}

func scanProject(s scanner) (Project, error) {
	var p Project
	err := s.Scan(&p.ID, &p.Name, &p.Dir, &p.DirKey, &p.CreatedAt, &p.UpdatedAt,
		&p.Unreviewed, &p.Archived, &p.Rejected, &p.Sources)
	return p, err
}

func (d *DB) FindProjectByDirKey(key string) (Project, bool, error) {
	var id int64
	err := d.sql.QueryRow(`SELECT id FROM projects WHERE dir_key = ?`, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, false, nil
	}
	if err != nil {
		return Project{}, false, err
	}
	p, err := d.GetProject(id)
	if err != nil {
		return Project{}, false, err
	}
	return p, true, nil
}

func (d *DB) InsertProject(name, dir, dirKey string) (Project, error) {
	now := time.Now().UnixMilli()
	res, err := d.sql.Exec(`INSERT INTO projects(name, dir, dir_key, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`,
		name, dir, dirKey, now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Project{}, errUnique
		}
		return Project{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Project{}, err
	}
	return d.GetProject(id)
}

func (d *DB) RenameProject(id int64, name string) (Project, error) {
	res, err := d.sql.Exec(`UPDATE projects SET name = ?, updated_at = ? WHERE id = ?`, name, time.Now().UnixMilli(), id)
	if err != nil {
		return Project{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Project{}, err
	}
	if n == 0 {
		return Project{}, ErrNotFound
	}
	return d.GetProject(id)
}

func (d *DB) DeleteProject(id int64) ([]int64, error) {
	tx, err := d.sql.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM projects WHERE id = ?`, id).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	rows, err := tx.Query(`
		SELECT id FROM images
		WHERE project_id = ? OR source_id IN (SELECT id FROM sources WHERE project_id = ?)`, id, id)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var imageID int64
		if err := rows.Scan(&imageID); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, imageID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM images WHERE project_id = ? OR source_id IN (SELECT id FROM sources WHERE project_id = ?)`, id, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM sources WHERE project_id = ?`, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM projects WHERE id = ?`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

func (d *DB) AttachSource(sourceID, projectID int64) error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cur sql.NullInt64
	err = tx.QueryRow(`SELECT project_id FROM sources WHERE id = ?`, sourceID).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if cur.Valid && cur.Int64 != 0 && cur.Int64 != projectID {
		return ErrAssigned
	}
	if _, err := tx.Exec(`UPDATE sources SET project_id = ? WHERE id = ?`, projectID, sourceID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE images SET project_id = ?, updated_at = ? WHERE source_id = ?`, projectID, time.Now().UnixMilli(), sourceID); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) ListImageIDs(projectID int64, status string, limit int) ([]int64, error) {
	if limit <= 0 {
		limit = 5000
	}
	rows, err := d.sql.Query(`
		SELECT id FROM images
		WHERE project_id = ? AND status = ?
		ORDER BY mtime_ms DESC, id DESC
		LIMIT ?`, projectID, status, limit)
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

func (d *DB) GetShare(id int64) (Share, error) {
	row := d.sql.QueryRow(`
		SELECT id, image_id, url, filename, original_path, width, height, host_name, created_at, rev
		FROM share_links WHERE id = ?`, id)
	sh, err := scanShare(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Share{}, ErrNotFound
	}
	return sh, err
}

func (d *DB) ImageKeys(sourceID, projectID int64) ([]ImageKey, error) {
	q := `SELECT id, source_id, COALESCE(project_id, 0), path, rev, missing FROM images WHERE 1=1`
	var args []any
	if sourceID != 0 {
		q += ` AND source_id = ?`
		args = append(args, sourceID)
	}
	if projectID != 0 {
		q += ` AND project_id = ?`
		args = append(args, projectID)
	}
	rows, err := d.sql.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImageKey
	for rows.Next() {
		var k ImageKey
		var missing int
		if err := rows.Scan(&k.ID, &k.SourceID, &k.ProjectID, &k.Path, &k.Rev, &missing); err != nil {
			return nil, err
		}
		k.Missing = missing == 1
		out = append(out, k)
	}
	return out, rows.Err()
}

func (d *DB) ReassignImage(id, sourceID, projectID int64) error {
	var pid any
	if projectID > 0 {
		pid = projectID
	}
	res, err := d.sql.Exec(`UPDATE images SET source_id = ?, project_id = ?, updated_at = ? WHERE id = ?`, sourceID, pid, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// InsertImageAt writes a row at a chosen id. Tests use it to simulate SQLite rowid reuse.
func (d *DB) InsertImageAt(id int64, in NewImage) error {
	now := time.Now().UnixMilli()
	var pid any
	if in.ProjectID > 0 {
		pid = in.ProjectID
	}
	_, err := d.sql.Exec(`
		INSERT INTO images(id, source_id, project_id, path, filename, ext, size, mtime_ms, width, height, prompt, status, missing, thumb_mtime_ms, added_at, updated_at, rev)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, ?)`,
		id, in.SourceID, pid, in.Path, in.Filename, in.Ext, in.Size, in.Mtime, in.Width, in.Height, in.Prompt, StatusUnreviewed, now, now, newRev())
	return err
}

// InsertShareAt writes a share row at a chosen id. Tests use it to simulate rowid reuse.
func (d *DB) InsertShareAt(id int64, s Share) error {
	var img any
	if s.ImageID > 0 {
		img = s.ImageID
	}
	if s.Rev == "" {
		s.Rev = newRev()
	}
	if s.CreatedAt == 0 {
		s.CreatedAt = time.Now().UnixMilli()
	}
	_, err := d.sql.Exec(`
		INSERT INTO share_links(id, image_id, url, filename, original_path, width, height, host_name, created_at, rev)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, img, s.URL, s.Filename, s.OriginalPath, s.Width, s.Height, s.HostName, s.CreatedAt, s.Rev)
	return err
}

func likeWrap(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return "%" + s + "%"
}
