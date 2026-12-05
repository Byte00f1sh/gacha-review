package db

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestV1MigrationKeepsIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gacha.db")
	raw, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range strings.Split(schemaV1, ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := raw.Exec(stmt); err != nil {
			raw.Close()
			t.Fatal(err)
		}
	}
	if _, err := raw.Exec(`PRAGMA user_version = 1`); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO sources(path, created_at) VALUES(?, ?)`, `C:\rolls`, int64(10)); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
		INSERT INTO images(source_id, path, filename, ext, size, mtime_ms, status, missing, added_at, updated_at)
		VALUES(1, ?, 'a.png', '.png', 12, 10, 'unreviewed', 0, 10, 10)`, `C:\rolls\a.png`); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	raw.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sources, err := d.ListSources()
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].ProjectID != 0 || sources[0].Path != `C:\rolls` {
		t.Fatalf("sources %#v", sources)
	}
	items, total, err := d.ListImages(ListQuery{Status: StatusUnreviewed})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || items[0].Filename != "a.png" || items[0].ProjectID != 0 {
		t.Fatalf("images total=%d %#v", total, items)
	}
	projects, err := d.ListProjects()
	if err != nil || len(projects) != 0 {
		t.Fatalf("projects %v %v", projects, err)
	}
	p, err := d.InsertProject("旧卷", `D:\desk`, `d:\desk`)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.AttachSource(sources[0].ID, p.ID); err != nil {
		t.Fatal(err)
	}
	got, err := d.GetImage(items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != p.ID {
		t.Fatalf("attach left project %d", got.ProjectID)
	}
	scoped, total, err := d.ListImages(ListQuery{ProjectID: p.ID, MemberStatus: MemberPending})
	if err != nil || total != 0 {
		t.Fatalf("migration dumped images into the project: total=%d %#v err=%v", total, scoped, err)
	}
}
