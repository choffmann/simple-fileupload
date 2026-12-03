package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func wavBytes(n int) []byte {
	header := []byte("RIFF\x00\x00\x00\x00WAVE")
	return append(header, make([]byte, n)...)
}

type recordRequest struct {
	dir      string
	name     string
	content  []byte
	origin   string
	signedIn bool
}

func postRecording(t *testing.T, app *App, rr recordRequest) *httptest.ResponseRecorder {
	t.Helper()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	if err := writer.WriteField("dir", rr.dir); err != nil {
		t.Fatalf("WriteField: %v", err)
	}
	if err := writer.WriteField("name", rr.name); err != nil {
		t.Fatalf("WriteField: %v", err)
	}
	part, err := writer.CreateFormFile("file", "recording.wav")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(rr.content); err != nil {
		t.Fatalf("writing part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing writer: %v", err)
	}

	req := httptest.NewRequest("POST", "/record", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Origin", rr.origin)
	if rr.signedIn {
		signIn(t, app, req, "alice")
	}

	rec := httptest.NewRecorder()
	app.newMux().ServeHTTP(rec, req)
	return rec
}

func aliceRecording(dir, name string, content []byte) recordRequest {
	return recordRequest{dir: dir, name: name, content: content, origin: "https://files.example.com", signedIn: true}
}

func countFiles(t *testing.T, app *App) int {
	t.Helper()

	n := 0
	err := filepath.WalkDir(app.store.BaseDir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatalf("walking the upload dir: %v", err)
	}
	return n
}

func TestRecordSavesAndRedirectsToQR(t *testing.T) {
	app := newTestApp(t)
	content := wavBytes(16)

	rec := postRecording(t, app, aliceRecording("alte fotos", "Dialog 1", content))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("got status %d, want %d (body: %s)", rec.Code, http.StatusSeeOther, rec.Body)
	}
	if got, want := rec.Header().Get("Location"), "/qr/alice/alte%20fotos/Dialog%201.wav"; got != want {
		t.Errorf("redirected to %q, want %q", got, want)
	}

	data, err := os.ReadFile(filepath.Join(app.store.BaseDir, "alice", "alte fotos", "Dialog 1.wav"))
	if err != nil {
		t.Fatalf("reading the stored recording: %v", err)
	}
	if !bytes.Equal(data, content) {
		t.Errorf("stored content differs from the upload")
	}
}

func TestRecordDoesNotOverwrite(t *testing.T) {
	app := newTestApp(t)

	first := wavBytes(1)
	if rec := postRecording(t, app, aliceRecording("", "talk", first)); rec.Code != http.StatusSeeOther {
		t.Fatalf("first recording got status %d, want %d", rec.Code, http.StatusSeeOther)
	}
	rec := postRecording(t, app, aliceRecording("", "talk", wavBytes(2)))

	if got, want := rec.Header().Get("Location"), "/qr/alice/talk-2.wav"; got != want {
		t.Errorf("second recording redirected to %q, want %q", got, want)
	}

	data, err := os.ReadFile(filepath.Join(app.store.BaseDir, "alice", "talk.wav"))
	if err != nil {
		t.Fatalf("reading the first recording: %v", err)
	}
	if !bytes.Equal(data, first) {
		t.Errorf("the first recording was overwritten")
	}
}

func TestRecordNormalizesTheName(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"Dialog.WAV", "Dialog.wav"},
		{"talk.wav", "talk.wav"},
		{" spaced ", "spaced.wav"},
		{"../x", "x.wav"},
		{"a/b", "b.wav"},
		{"Lesson 4.", "Lesson 4.wav"},
		{"Lesson 4..wav", "Lesson 4.wav"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newTestApp(t)

			rec := postRecording(t, app, aliceRecording("", tt.name, wavBytes(1)))

			if rec.Code != http.StatusSeeOther {
				t.Fatalf("got status %d, want %d (body: %s)", rec.Code, http.StatusSeeOther, rec.Body)
			}
			if _, err := os.Stat(filepath.Join(app.store.BaseDir, "alice", tt.want)); err != nil {
				t.Errorf("expected %q inside alice's area: %v", tt.want, err)
			}
		})
	}
}

func TestRecordRejectsBadInput(t *testing.T) {
	tests := []struct {
		name    string
		request recordRequest
	}{
		{"empty name", aliceRecording("", "  ", wavBytes(1))},
		{"only an extension", aliceRecording("", ".wav", wavBytes(1))},
		{"only dots", aliceRecording("", "...", wavBytes(1))},
		{"only a slash", aliceRecording("", "/", wavBytes(1))},
		{"parent dir", aliceRecording("", "..", wavBytes(1))},
		{"not a wav file", aliceRecording("", "doc", []byte("%PDF-1.4 not audio at all"))},
		{"oversized body", aliceRecording("", "long", wavBytes(maxRecordBytes+1))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newTestApp(t)
			before := countFiles(t, app)

			rec := postRecording(t, app, tt.request)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if after := countFiles(t, app); after != before {
				t.Errorf("a rejected recording left %d new file(s) behind", after-before)
			}
		})
	}
}

func TestRecordRequiresSession(t *testing.T) {
	app := newTestApp(t)
	rr := aliceRecording("", "talk", wavBytes(1))
	rr.signedIn = false

	rec := postRecording(t, app, rr)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/auth/login" {
		t.Errorf("got %d to %q, want %d to /auth/login", rec.Code, rec.Header().Get("Location"), http.StatusSeeOther)
	}
}

func TestRecordRejectsCrossOrigin(t *testing.T) {
	app := newTestApp(t)
	rr := aliceRecording("", "talk", wavBytes(1))
	rr.origin = "https://evil.example"

	rec := postRecording(t, app, rr)

	if rec.Code != http.StatusForbidden {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusForbidden)
	}
}
