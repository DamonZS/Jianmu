package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DamonZS/Jianmu/internal/artifact"
)

func artifactsSandbox(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	old := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.Dir = old })
}

// `jianmu artifacts` does what Work › Artifacts does: lists them newest
// first with who made each, opens one (a version too), and deletes one
// with every version.
func TestArtifactsCommand(t *testing.T) {
	artifactsSandbox(t)
	var opened []string
	old := openArtifact
	openArtifact = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { openArtifact = old })

	now := time.Now()
	run := func(args ...string) (string, error) {
		var b bytes.Buffer
		err := artifactsTo(&b, args, now)
		return b.String(), err
	}
	if out, err := run(); err != nil || !strings.Contains(out, "Nothing published yet") {
		t.Fatalf("empty list: %q %v", out, err)
	}
	var report, other *artifact.Artifact
	synctest.Test(t, func(t *testing.T) {
		var err error
		report, err = artifact.PublishPage(artifact.Publish{Page: []byte("<title>Q3 report</title>"), Agent: "codex"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := artifact.PublishPage(artifact.Publish{ID: report.ID, Page: []byte("<title>Q3 report</title>2"), Agent: "codex"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
		other, err = artifact.PublishPage(artifact.Publish{Page: []byte("<title>Old one</title>"), Agent: "some-agent"})
		if err != nil {
			t.Fatal(err)
		}
		now = time.Now()
	})

	out, err := run()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Q3 report  Codex · just now · 2 versions") || !strings.Contains(out, "/a/"+report.ID+"/") ||
		!strings.Contains(out, "Old one  some-agent") {
		t.Fatalf("list:\n%s", out)
	}
	var rows []struct {
		ID       string `json:"id"`
		Versions []struct {
			N   int    `json:"n"`
			URL string `json:"url"`
		} `json:"versions"`
	}
	out, _ = run("--json")
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("--json: %v\n%s", err, out)
	}
	if rows[0].ID != other.ID || rows[1].ID != report.ID || len(rows[1].Versions) != 2 || rows[1].Versions[0].N != 2 || !strings.HasSuffix(rows[1].Versions[1].URL, "/a/"+report.ID+"@1/") {
		t.Fatalf("--json rows: %+v", rows)
	}

	if _, err := run("open", report.ID+"@1"); err != nil || len(opened) != 1 || !strings.HasSuffix(opened[0], "/a/"+report.ID+"@1/") {
		t.Fatalf("open @1: %v %v", err, opened)
	}
	if _, err := run("open", report.ID+"@3"); err == nil || len(opened) != 1 {
		t.Fatalf("a version it hasn't opened: %v %v", err, opened)
	}
	for _, bad := range [][]string{{"open"}, {"open", "nope"}, {"delete", report.ID + "@1"}, {"--help-me"}} {
		if _, err := run(bad...); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
	if _, err := artifact.Get(report.ID); err != nil {
		t.Fatalf("a refused delete deleted it: %v", err)
	}
	if out, err := run("delete", "http://127.0.0.1:3425/a/"+report.ID+"/"); err != nil || !strings.Contains(out, "2 versions") {
		t.Fatalf("delete by address: %q %v", out, err)
	}
	if _, err := artifact.Get(report.ID); err == nil {
		t.Fatal("still there after delete")
	}
	if _, err := run("delete", report.ID); err == nil {
		t.Fatal("deleted what was gone")
	}
}

// `jianmu artifacts share` prints the link the list then shows, and
// unshare takes it down; neither takes a version.
func TestArtifactsShareCommand(t *testing.T) {
	artifactsSandbox(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/shares/abcdefghijklmnop/owner" && r.Method == http.MethodPost {
			w.Write([]byte(`{"url":"https://usejianmu.ai/a/abcdefghijklmnop#owner=once"}`))
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":"abcdefghijklmnop","url":"https://usejianmu.ai/a/abcdefghijklmnop","token":"tok","version":1}`))
			return
		}
		w.Write([]byte(`{"deleted":true}`))
	}))
	t.Cleanup(site.Close)
	t.Setenv("JIANMU_SHARE_SITE", site.URL)
	run := func(args ...string) (string, error) {
		var b bytes.Buffer
		err := artifactsTo(&b, args, time.Now())
		return b.String(), err
	}
	a, _ := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Plan</title>")})
	const link = "https://usejianmu.ai/a/abcdefghijklmnop"
	wasOpen := openArtifact
	var opened string
	openArtifact = func(u string) error { opened = u; return nil }
	t.Cleanup(func() { openArtifact = wasOpen })
	if _, err := run("unshare", a.ID); err == nil {
		t.Fatal("unshared one never shared")
	}
	if _, err := run("share", a.ID+"@1"); err == nil {
		t.Fatal("shared a version")
	}
	if out, err := run("share", a.ID); err != nil || !strings.Contains(out, link) {
		t.Fatalf("share: %q %v", out, err)
	}
	if out, _ := run(); !strings.Contains(out, "shared: "+link) {
		t.Fatalf("list:\n%s", out)
	}
	if out, _ := run("--json"); !strings.Contains(out, `"shared": "`+link+`"`) {
		t.Fatalf("--json:\n%s", out)
	}
	if out, err := run("open-shared", a.ID); err != nil || opened != link+"#owner=once" || !strings.Contains(out, "as its owner") || strings.Contains(out, "#owner=") {
		t.Fatalf("open-shared: %q %v, opened %q", out, err, opened)
	}
	if out, err := run("unshare", a.ID); err != nil || !strings.Contains(out, "isn't shared any more") {
		t.Fatalf("unshare: %q %v", out, err)
	}
	if out, _ := run(); strings.Contains(out, "shared:") {
		t.Fatalf("still listed as shared:\n%s", out)
	}
}
