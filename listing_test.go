package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choffmann/simple-fileupload/internal/storage"
)

func TestHumanSize(t *testing.T) {
	tests := []struct {
		bytes int64
		want  string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1024, "1 KB"},
		{1536, "1.5 KB"},
		{172083, "168 KB"},
		{5 << 20, "5 MB"},
		{3 << 30, "3 GB"},
	}
	for _, tt := range tests {
		if got := humanSize(tt.bytes); got != tt.want {
			t.Errorf("humanSize(%d) = %q, want %q", tt.bytes, got, tt.want)
		}
	}
}

func TestEntryKind(t *testing.T) {
	tests := []struct {
		entry storage.Entry
		want  string
	}{
		{storage.Entry{Name: "docs", IsDir: true}, "dir"},
		{storage.Entry{Name: "Hallo.WAV"}, "audio"},
		{storage.Entry{Name: "talk.mp3"}, "audio"},
		{storage.Entry{Name: "shot.png"}, "image"},
		{storage.Entry{Name: "clip.mp4"}, "video"},
		{storage.Entry{Name: "sheet.pdf"}, "pdf"},
		{storage.Entry{Name: "notes.txt"}, "file"},
		{storage.Entry{Name: "noext"}, "file"},
	}
	for _, tt := range tests {
		if got := entryKind(tt.entry); got != tt.want {
			t.Errorf("entryKind(%q) = %q, want %q", tt.entry.Name, got, tt.want)
		}
	}
}

func TestSortEntriesPutsFoldersFirst(t *testing.T) {
	entries := []storage.Entry{
		{Name: "b.wav"},
		{Name: "Zeta", IsDir: true},
		{Name: "A.png"},
		{Name: "alpha", IsDir: true},
	}

	sortEntries(entries)

	var got []string
	for _, e := range entries {
		got = append(got, e.Name)
	}
	if want := "alpha,Zeta,A.png,b.wav"; strings.Join(got, ",") != want {
		t.Errorf("got order %v, want %s", got, want)
	}
}

func TestBrowseShowsReadableSizesAndFoldersFirst(t *testing.T) {
	app := newTestApp(t)
	if err := os.WriteFile(filepath.Join(app.store.BaseDir, "alice", "a-talk.wav"), make([]byte, 172083), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	rec := httptest.NewRecorder()
	app.newMux().ServeHTTP(rec, httptest.NewRequest("GET", "/alice/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "168 KB") {
		t.Error("the listing does not show a readable size")
	}
	if strings.Index(body, "alte fotos") > strings.Index(body, "a-talk.wav") {
		t.Error("the folder is not listed before the file")
	}
}

func TestBreadcrumbMarksTheCurrentFolder(t *testing.T) {
	app := newTestApp(t)

	rec := httptest.NewRecorder()
	app.newMux().ServeHTTP(rec, httptest.NewRequest("GET", "/alice/alte%20fotos/", nil))

	body := rec.Body.String()
	if !strings.Contains(body, `aria-current="page">alte fotos<`) {
		t.Error("the current folder is not marked as the current page")
	}
	if strings.Contains(body, `href="/alice/alte%20fotos/">alte fotos<`) {
		t.Error("the current folder is still a link")
	}
	if !strings.Contains(body, `<a href="/alice/">alice</a>`) {
		t.Error("the parent area is no longer a link")
	}
}
