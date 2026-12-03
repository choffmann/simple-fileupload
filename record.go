package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"github.com/choffmann/simple-fileupload/internal/publicurl"
)

// ten minutes of 22.05 kHz mono 16 bit pcm are about 26 MiB
const maxRecordBytes = 32 << 20

const wavExt = ".wav"

func (app *App) recordHandler(w http.ResponseWriter, r *http.Request) {
	username := usernameFromContext(r.Context())

	r.Body = http.MaxBytesReader(w, r.Body, maxRecordBytes)
	if err := r.ParseMultipartForm(uploadMemBudget); err != nil {
		http.Error(w, "Recording too large or malformed", http.StatusBadRequest)
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()

	name := recordingName(r.FormValue("name"))
	if name == "" {
		http.Error(w, "Name required", http.StatusBadRequest)
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "No recording sent", http.StatusBadRequest)
		return
	}
	defer func() { _ = file.Close() }()

	header := make([]byte, 12)
	if _, err := io.ReadFull(file, header); err != nil || !isWAV(header) {
		http.Error(w, "Recording is not a WAV file", http.StatusBadRequest)
		return
	}

	dir := r.FormValue("dir")
	stored, err := app.store.SaveNewFile(username, dir, io.MultiReader(bytes.NewReader(header), file), name)
	if err != nil {
		app.logger.Error("failed to save recording", "name", name, "error", err)
		http.Error(w, "Failed to save recording", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/qr"+publicurl.Path(username, dirSubpath(dir)+stored), http.StatusSeeOther)
}

// recordingName reduces the name to a bare base before adding the extension:
// storage strips "..", so "Lesson 4." + ".wav" would otherwise end up as "Lesson 4wav".
func recordingName(raw string) string {
	name := strings.TrimSpace(raw)
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	if strings.HasSuffix(strings.ToLower(name), wavExt) {
		name = name[:len(name)-len(wavExt)]
	}
	name = strings.Trim(name, ". ")
	if name == "" {
		return ""
	}
	return name + wavExt
}

func isWAV(header []byte) bool {
	return len(header) >= 12 && string(header[0:4]) == "RIFF" && string(header[8:12]) == "WAVE"
}
