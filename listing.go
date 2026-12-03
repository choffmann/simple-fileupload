package main

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/choffmann/simple-fileupload/internal/storage"
)

func humanSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}

	value := float64(bytes)
	suffixes := []string{"KB", "MB", "GB", "TB"}
	i := -1
	for value >= unit && i < len(suffixes)-1 {
		value /= unit
		i++
	}

	if value < 10 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0") + " " + suffixes[i]
	}
	return fmt.Sprintf("%.0f %s", value, suffixes[i])
}

var kindsByExt = map[string]string{
	".wav": "audio", ".mp3": "audio", ".m4a": "audio", ".aac": "audio", ".ogg": "audio", ".oga": "audio", ".opus": "audio", ".flac": "audio",
	".png": "image", ".jpg": "image", ".jpeg": "image", ".gif": "image", ".webp": "image", ".avif": "image", ".svg": "image",
	".mp4": "video", ".mov": "video", ".webm": "video", ".mkv": "video",
	".pdf": "pdf",
}

func entryKind(e storage.Entry) string {
	if e.IsDir {
		return "dir"
	}
	if kind, ok := kindsByExt[strings.ToLower(path.Ext(e.Name))]; ok {
		return kind
	}
	return "file"
}

func sortEntries(entries []storage.Entry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
}
