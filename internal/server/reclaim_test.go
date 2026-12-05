package server

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"gacha-bench/internal/db"
)

func TestLostFileReclaimsHistory(t *testing.T) {
	src := t.TempDir()
	oldPath := filepath.Join(src, "old.png")
	writePNG(t, oldPath, color.NRGBA{R: 12, G: 34, B: 56, A: 255}, "same")
	ts, app := startApp(t)
	proj := t.TempDir()
	pid := createProject(t, ts.URL, "认领", proj)
	postOK(t, ts.URL+"/api/sources", `{"path":`+jsonString(src)+`,"project_id":`+itoa(pid)+`}`)
	app.ScanNow(context.Background())
	id := imageID(t, ts.URL, pid, "old.png")
	postOK(t, ts.URL+"/api/projects/"+itoa(pid)+"/members", `{"ids":[`+id+`]}`)
	postOK(t, ts.URL+"/api/images/status", `{"ids":[`+id+`],"status":"selected","project_id":`+itoa(pid)+`}`)
	postOK(t, ts.URL+"/api/images/"+id+"/note", `{"note":"记住"}`)
	if err := os.Remove(oldPath); err != nil {
		t.Fatal(err)
	}
	app.ScanNow(context.Background())
	lost := getJSON(t, ts.URL+"/api/images/"+id)
	if lost["missing"] != true {
		t.Fatalf("not marked lost %#v", lost)
	}
	if _, _, _, err := app.DB.MemberStatus(pid, mustInt(id)); err != nil {
		t.Fatal(err)
	}
	neu := filepath.Join(src, "moved.png")
	writePNG(t, neu, color.NRGBA{R: 12, G: 34, B: 56, A: 255}, "same")
	app.ScanNow(context.Background())
	got, err := app.DB.GetImage(mustInt(id))
	if err != nil {
		t.Fatal(err)
	}
	if got.Missing {
		t.Fatal("reclaim left the row lost")
	}
	if got.Path != neu {
		t.Fatalf("path %s", got.Path)
	}
	if got.Note != "记住" {
		t.Fatalf("note %q", got.Note)
	}
	status, _, _, err := app.DB.MemberStatus(pid, got.ID)
	if err != nil || status != db.MemberSelected {
		t.Fatalf("membership %s %v", status, err)
	}
	rows, _, err := app.DB.ListImages(db.ListQuery{Status: db.StatusUnreviewed})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, im := range rows {
		if im.ID == got.ID || im.Filename == "moved.png" || im.Filename == "old.png" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("reclaim created an extra row, matches %d", n)
	}
}

func mustInt(s string) int64 {
	n := int64(0)
	for _, c := range s {
		n = n*10 + int64(c-'0')
	}
	return n
}
