package server

import (
	"context"
	"image/color"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportCopiesWithoutTouchingOriginals(t *testing.T) {
	src := t.TempDir()
	proj := t.TempDir()
	keep := filepath.Join(src, "keep.png")
	other := filepath.Join(src, "other.png")
	writePNG(t, keep, color.NRGBA{R: 180, G: 40, B: 30, A: 255}, "keep me")
	writePNG(t, other, color.NRGBA{R: 20, G: 40, B: 180, A: 255}, "")
	conflict := filepath.Join(proj, "keep.png")
	writePNG(t, conflict, color.NRGBA{R: 1, G: 2, B: 3, A: 255}, "already here")
	beforeSrc := snapshot(t, src)
	planted := mustRead(t, conflict)

	ts, app := startApp(t)
	pid := createProject(t, ts.URL, "夜景", proj)
	postOK(t, ts.URL+"/api/sources", `{"path":`+jsonString(src)+`,"project_id":`+itoa(pid)+`}`)
	app.ScanNow(context.Background())

	keepID := imageID(t, ts.URL, pid, "keep.png")
	otherID := imageID(t, ts.URL, pid, "other.png")
	postOK(t, ts.URL+"/api/projects/"+itoa(pid)+"/members", `{"ids":[`+keepID+`,`+otherID+`]}`)
	inbox := getJSON(t, ts.URL+"/api/images?status=unreviewed")
	if len(inbox["items"].([]any)) != 2 {
		t.Fatal("adding to a project removed images from 总待看")
	}
	postOK(t, ts.URL+"/api/images/status", `{"ids":[`+keepID+`],"status":"selected","project_id":`+itoa(pid)+`}`)
	if got := snapshot(t, src); !sameSnap(beforeSrc, got) {
		t.Fatal("classify changed the source folder")
	}
	if _, err := os.Stat(filepath.Join(proj, "other.png")); !os.IsNotExist(err) {
		t.Fatal("classify copied a file into the project directory")
	}

	res := postJSON(t, ts.URL+"/api/projects/"+itoa(pid)+"/export", `{}`)
	if int(res["copied"].(float64)) != 0 || int(res["renamed"].(float64)) != 1 || int(res["failed"].(float64)) != 0 {
		t.Fatalf("export %#v", res)
	}
	if got := snapshot(t, src); !sameSnap(beforeSrc, got) {
		t.Fatalf("export changed originals\nbefore %#v\nafter %#v", beforeSrc, got)
	}
	if string(mustRead(t, conflict)) != string(planted) {
		t.Fatal("export overwrote an existing different file")
	}
	renamed := filepath.Join(proj, "keep (2).png")
	if string(mustRead(t, renamed)) != string(mustRead(t, keep)) {
		t.Fatal("renamed copy does not match the original")
	}
	if _, err := os.Stat(filepath.Join(proj, "other.png")); !os.IsNotExist(err) {
		t.Fatal("exported a file that was not 入选")
	}

	mid := snapshot(t, proj)
	again := postJSON(t, ts.URL+"/api/projects/"+itoa(pid)+"/export", `{}`)
	if int(again["copied"].(float64)) != 0 || int(again["renamed"].(float64)) != 0 || int(again["skipped_exported"].(float64)) < 1 {
		t.Fatalf("second export %#v", again)
	}
	if got := snapshot(t, proj); !sameSnap(mid, got) {
		t.Fatal("second export rewrote files that were already there")
	}
	if got := snapshot(t, src); !sameSnap(beforeSrc, got) {
		t.Fatal("second export changed originals")
	}
	if _, err := os.Stat(filepath.Join(proj, "keep (3).png")); !os.IsNotExist(err) {
		t.Fatal("identical content was saved under yet another name")
	}
	postOK(t, ts.URL+"/api/images/status", `{"ids":[`+otherID+`],"status":"selected","project_id":`+itoa(pid)+`}`)
	third := postJSON(t, ts.URL+"/api/projects/"+itoa(pid)+"/export", `{}`)
	if int(third["copied"].(float64)) != 1 || int(third["renamed"].(float64)) != 0 {
		t.Fatalf("incremental export %#v", third)
	}
	if string(mustRead(t, filepath.Join(proj, "other.png"))) != string(mustRead(t, other)) {
		t.Fatal("newly selected file was not copied")
	}

	del, err := httpDelete(ts.URL + "/api/projects/" + itoa(pid))
	if err != nil {
		t.Fatal(err)
	}
	if del != 200 {
		t.Fatalf("delete project %d", del)
	}
	if _, err := os.Stat(renamed); err != nil {
		t.Fatal("removing the project deleted an exported copy")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("removing the project deleted an original")
	}
}

func TestProjectsIsolateQueues(t *testing.T) {
	srcA := t.TempDir()
	srcB := t.TempDir()
	projA := t.TempDir()
	projB := t.TempDir()
	writePNG(t, filepath.Join(srcA, "a.png"), color.NRGBA{R: 9, A: 255}, "")
	writePNG(t, filepath.Join(srcB, "b.png"), color.NRGBA{G: 9, A: 255}, "")

	ts, app := startApp(t)
	idA := createProject(t, ts.URL, "甲", projA)
	idB := createProject(t, ts.URL, "乙", projB)
	postOK(t, ts.URL+"/api/sources", `{"path":`+jsonString(srcA)+`,"project_id":`+itoa(idA)+`}`)
	postOK(t, ts.URL+"/api/sources", `{"path":`+jsonString(srcB)+`,"project_id":`+itoa(idB)+`}`)
	app.ScanNow(context.Background())
	idFileA := imageID(t, ts.URL, idA, "a.png")
	idFileB := imageID(t, ts.URL, idB, "b.png")
	postOK(t, ts.URL+"/api/projects/"+itoa(idA)+"/members", `{"ids":[`+idFileA+`,`+idFileB+`]}`)
	postOK(t, ts.URL+"/api/projects/"+itoa(idB)+"/members", `{"ids":[`+idFileA+`]}`)
	postOK(t, ts.URL+"/api/images/status", `{"ids":[`+idFileA+`],"status":"selected","project_id":`+itoa(idA)+`}`)
	postOK(t, ts.URL+"/api/images/status", `{"ids":[`+idFileA+`],"status":"passed","project_id":`+itoa(idB)+`}`)

	listA := getJSON(t, ts.URL+"/api/images?project_id="+itoa(idA)+"&member_status=selected")
	itemsA := listA["items"].([]any)
	if len(itemsA) != 1 || itemsA[0].(map[string]any)["filename"] != "a.png" {
		t.Fatalf("project A %#v", listA)
	}
	still := getJSON(t, ts.URL+"/api/images?status=unreviewed")
	if int(still["total"].(float64)) != 2 {
		t.Fatalf("总待看 %#v", still)
	}
	listB := getJSON(t, ts.URL+"/api/images?project_id="+itoa(idB)+"&member_status=passed")
	itemsB := listB["items"].([]any)
	if len(itemsB) != 1 || itemsB[0].(map[string]any)["filename"] != "a.png" {
		t.Fatalf("project B %#v", listB)
	}
	sum := getJSON(t, ts.URL+"/api/summary")
	active := sum["active_project"].(map[string]any)
	if int64(active["id"].(float64)) != idB {
		t.Fatalf("active %#v", active)
	}
	if int(sum["project_counts"].(map[string]any)["passed"].(float64)) != 1 {
		t.Fatalf("summary %#v", sum["project_counts"])
	}

	opened := postJSON(t, ts.URL+"/api/projects/open", `{"dir":`+jsonString(projA)+`}`)
	if int64(opened["id"].(float64)) != idA || opened["name"] != "甲" {
		t.Fatalf("reopen %#v", opened)
	}
	fresh := t.TempDir()
	added := postJSON(t, ts.URL+"/api/projects/open", `{"dir":`+jsonString(fresh)+`}`)
	if int64(added["id"].(float64)) == idA || added["name"] != filepath.Base(fresh) {
		t.Fatalf("add folder %#v", added)
	}
	again := postJSONStatus(t, ts.URL+"/api/projects", `{"name":"重复","dir":`+jsonString(projA)+`}`)
	if again != 409 {
		t.Fatalf("duplicate create status %d", again)
	}
}

func TestProjectDirIsNotASource(t *testing.T) {
	src := t.TempDir()
	proj := t.TempDir()
	nested := filepath.Join(src, "out")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	ts, _ := startApp(t)
	postOK(t, ts.URL+"/api/sources", `{"path":`+jsonString(src)+`,"project_id":`+itoa(createProject(t, ts.URL, "盒", proj))+`}`)
	status := postJSONStatus(t, ts.URL+"/api/projects", `{"name":"坏","dir":`+jsonString(nested)+`}`)
	if status != 400 {
		t.Fatalf("project inside source status %d", status)
	}
	status = postJSONStatus(t, ts.URL+"/api/sources", `{"path":`+jsonString(proj)+`}`)
	if status != 400 {
		t.Fatalf("source is project dir status %d", status)
	}
}

func imageID(t *testing.T, base string, projectID int64, name string) string {
	t.Helper()
	_ = projectID
	list := getJSON(t, base+"/api/images?status=unreviewed&limit=50")
	for _, raw := range list["items"].([]any) {
		it := raw.(map[string]any)
		if it["filename"] == name {
			return itoa(int64(it["id"].(float64)))
		}
	}
	t.Fatalf("missing %s in %#v", name, list)
	return ""
}

func itoa(n int64) string {
	return strconvFormat(n)
}

func strconvFormat(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func postJSONStatus(t *testing.T, url, body string) int {
	t.Helper()
	res, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

func httpDelete(url string) (int, error) {
	req, err := http.NewRequest(http.MethodDelete, url, nil)
	if err != nil {
		return 0, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, nil
}
