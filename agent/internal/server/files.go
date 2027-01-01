package server

import (
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// File transfer limits. They keep the request small and the transfer simple.
const (
	MaxFileChunk  = 512 * 1024
	MaxFileSize   = 100 * 1024 * 1024
	DownloadChunk = 256 * 1024

	HeaderFileName = "X-PP-File-Name"   // base64 of the UTF-8 file name
	HeaderFileID   = "X-PP-File-Id"     // 8..32 hex chars, one per upload
	HeaderFileOff  = "X-PP-File-Offset" // bytes already sent
	HeaderFileFin  = "X-PP-File-Final"  // "1" on the last chunk
	HeaderFileSize = "X-PP-File-Total"  // full size of a download
)

type fileInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type fileListReply struct {
	OK    bool       `json:"ok"`
	Files []fileInfo `json:"files"`
}

type fileReply struct {
	OK       bool   `json:"ok"`
	Name     string `json:"name,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Received int64  `json:"received,omitempty"`
}

func decodeFileName(header string) (string, bool) {
	if header == "" || len(header) > 512 {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(header)
	if err != nil || !utf8.Valid(raw) {
		return "", false
	}
	return cleanFileName(string(raw))
}

func isHexID(s string) bool {
	if len(s) < 8 || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

// cleanFileName keeps only the base name and replaces characters Windows does
// not allow in file names.
func cleanFileName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	// Cut anything that looks like a path.
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '|', '?', '*':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if out == "" || out == "." || out == ".." {
		return "", false
	}
	if utf8.RuneCountInString(out) > 120 {
		runes := []rune(out)
		out = strings.TrimRight(string(runes[:120]), ". ")
	}
	if out == "" {
		return "", false
	}
	upper := strings.ToUpper(out)
	base := upper
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return "", false
	}
	return out, true
}

// uniquePath returns dir/name, or dir/name (1).ext and so on when the name is
// already taken.
func uniquePath(dir, name string) string {
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		candidate := filepath.Join(dir, base+" ("+strconv.Itoa(i)+")"+ext)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return path
}

// handleFileUpload receives one chunk of a file from the phone. Chunks must
// arrive in order; the last one has X-PP-File-Final: 1 and moves the file into
// the upload folder.
func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, MaxFileChunk+1)
	if !ok {
		return
	}
	if err := s.authorize(r, body); err != nil {
		s.denyAuth(w, err)
		return
	}
	if s.cfg.UploadDir == "" {
		fail(w, http.StatusInternalServerError, "file_failed", "The laptop has no folder for phone files")
		return
	}
	id := r.Header.Get(HeaderFileID)
	if !isHexID(id) {
		fail(w, http.StatusBadRequest, "bad_request", "The file ID is not valid")
		return
	}
	name, ok := decodeFileName(r.Header.Get(HeaderFileName))
	if !ok {
		fail(w, http.StatusBadRequest, "bad_name", "The file name is not allowed")
		return
	}
	offset, err := strconv.ParseInt(r.Header.Get(HeaderFileOff), 10, 64)
	if err != nil || offset < 0 || offset > MaxFileSize {
		fail(w, http.StatusBadRequest, "bad_offset", "The file offset is not valid")
		return
	}
	if offset+int64(len(body)) > MaxFileSize {
		fail(w, http.StatusRequestEntityTooLarge, "too_large", "The file is too large")
		return
	}
	if err := os.MkdirAll(s.cfg.UploadDir, 0o700); err != nil {
		fail(w, http.StatusInternalServerError, "file_failed", "The laptop could not save the file")
		return
	}
	part := filepath.Join(s.cfg.UploadDir, ".pp-"+strings.ToLower(id)+".part")

	var current int64
	info, statErr := os.Stat(part)
	if offset == 0 {
		f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			fail(w, http.StatusInternalServerError, "file_failed", "The laptop could not save the file")
			return
		}
		_ = f.Close()
	} else {
		if statErr != nil {
			fail(w, http.StatusConflict, "bad_offset", "The file upload expired. Send it again.")
			return
		}
		current = info.Size()
		if offset != current {
			fail(w, http.StatusConflict, "bad_offset", "The file upload is out of order. Send it again.")
			return
		}
	}

	f, err := os.OpenFile(part, os.O_WRONLY, 0o600)
	if err != nil {
		fail(w, http.StatusInternalServerError, "file_failed", "The laptop could not save the file")
		return
	}
	if _, err := f.WriteAt(body, offset); err != nil {
		_ = f.Close()
		_ = os.Remove(part)
		fail(w, http.StatusInternalServerError, "file_failed", "The laptop could not save the file")
		return
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(part)
		fail(w, http.StatusInternalServerError, "file_failed", "The laptop could not save the file")
		return
	}
	total := offset + int64(len(body))
	device := s.store.DeviceName(r.Header.Get(HeaderDevice))

	if r.Header.Get(HeaderFileFin) != "1" {
		writeJSON(w, http.StatusOK, fileReply{OK: true, Received: total})
		return
	}
	final := uniquePath(s.cfg.UploadDir, name)
	if err := os.Rename(part, final); err != nil {
		_ = os.Remove(part)
		fail(w, http.StatusInternalServerError, "file_failed", "The laptop could not save the file")
		return
	}
	s.logAction("file from phone: "+filepath.Base(final), device)
	writeJSON(w, http.StatusOK, fileReply{OK: true, Name: filepath.Base(final), Size: total})
}

// handleFileList shows the files in the shared folder for the phone.
func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	if err := s.authorize(r, nil); err != nil {
		s.denyAuth(w, err)
		return
	}
	out := fileListReply{OK: true, Files: []fileInfo{}}
	if s.cfg.DownloadDir != "" {
		entries, err := os.ReadDir(s.cfg.DownloadDir)
		if err == nil {
			for _, e := range entries {
				if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				info, err := e.Info()
				if err != nil || !info.Mode().IsRegular() {
					continue
				}
				out.Files = append(out.Files, fileInfo{Name: e.Name(), Size: info.Size()})
			}
			sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Name < out.Files[j].Name })
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleFileDownload sends one chunk of a shared file to the phone.
func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	if err := s.authorize(r, nil); err != nil {
		s.denyAuth(w, err)
		return
	}
	if s.cfg.DownloadDir == "" {
		fail(w, http.StatusNotFound, "not_found", "The laptop has no shared folder")
		return
	}
	name, ok := decodeFileName(r.Header.Get(HeaderFileName))
	if !ok {
		fail(w, http.StatusBadRequest, "bad_name", "The file name is not allowed")
		return
	}
	offset, err := strconv.ParseInt(r.Header.Get(HeaderFileOff), 10, 64)
	if err != nil || offset < 0 {
		fail(w, http.StatusBadRequest, "bad_offset", "The file offset is not valid")
		return
	}
	path := filepath.Join(s.cfg.DownloadDir, name)
	f, err := os.Open(path)
	if err != nil {
		fail(w, http.StatusNotFound, "not_found", "That file is no longer in the shared folder")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		fail(w, http.StatusNotFound, "not_found", "That file is no longer in the shared folder")
		return
	}
	size := info.Size()
	if offset > size {
		offset = size
	}
	length := int64(DownloadChunk)
	if size-offset < length {
		length = size - offset
	}
	buf := make([]byte, length)
	n, err := f.ReadAt(buf, offset)
	if err != nil && err != io.EOF {
		fail(w, http.StatusInternalServerError, "file_failed", "The laptop could not read the file")
		return
	}
	buf = buf[:n]
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(buf)))
	w.Header().Set(HeaderFileSize, strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf)
	if offset == 0 {
		s.logAction("file to phone: "+name, s.store.DeviceName(r.Header.Get(HeaderDevice)))
	}
}
