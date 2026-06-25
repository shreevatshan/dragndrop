package main

import (
	"archive/zip"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// uploadsDir is the root directory uploaded files are stored under.
const uploadsDir = "static/uploads"

// metadataFile holds per-file expiry timestamps. It lives inside uploadsDir
// (the only persisted Docker volume) and is a dotfile so it is hidden from the
// manifest and rejected by the download/delete handlers.
const metadataFile = uploadsDir + "/.metadata.json"

// metadataMu guards reads and writes of metadataFile.
var metadataMu sync.Mutex

// defaultTTL is the server-side fallback applied when an upload omits a TTL.
// Overridden by the -default-ttl flag / DEFAULT_TTL env var.
var defaultTTL = "30d"

// Config holds the application configuration
type Config struct {
	BasePath     string // path prefix the app is served under; "" when at the root
	PublicDomain string // host (or full origin) used to build shareable "Copy link" URLs
}

// FileInfo represents information about an uploaded file
type FileInfo struct {
	Name       string     `json:"name"`
	Size       int64      `json:"size"`
	URL        string     `json:"url"`
	Path       string     `json:"path,omitempty"`      // Path within folder structure
	UploadedAt time.Time  `json:"uploadedAt"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"` // nil means the file never expires
}

func main() {
	// Resolve configuration from CLI flags, each falling back to an
	// environment variable, then a built-in default. CLI flags win over env.
	//
	// PUBLIC_DOMAIN is mandatory: it is the host that shareable "Copy link"
	// URLs point at, so they resolve from other machines (accessing the app via
	// localhost can't produce links that work elsewhere). Provide either a bare
	// host (e.g. 192.168.1.50 or files.example.com) — the browser's scheme and
	// port are then reused — or a full origin (e.g. https://files.example.com)
	// which is used verbatim.
	port := flag.String("port", envOr("PORT", "8080"), "Port the server binds to")
	basePath := flag.String("basepath", envOr("BASE_PATH", ""), "Path prefix the app is served under, e.g. /fileshare")
	publicDomain := flag.String("public-domain", envOr("PUBLIC_DOMAIN", ""), "Required. Host or full origin used to build shareable Copy link URLs, e.g. 192.168.1.50 or https://files.example.com")
	cleanupInterval := flag.String("cleanup-interval", envOr("CLEANUP_INTERVAL", "1m"), "How often the background sweeper deletes expired files, e.g. 1h, 30m")
	defTTL := flag.String("default-ttl", envOr("DEFAULT_TTL", "30d"), "Default time-to-live applied when an upload omits one, e.g. 30d, 12h, or 'never'")
	flag.Parse()

	if strings.TrimSpace(*publicDomain) == "" {
		log.Fatal("public domain is required: set -public-domain or the PUBLIC_DOMAIN environment variable (e.g. 192.168.1.50 or https://files.example.com)")
	}

	// Validate the default TTL up front so a typo fails fast at startup.
	if _, _, err := parseTTL(*defTTL); err != nil {
		log.Fatalf("invalid -default-ttl %q: %v", *defTTL, err)
	}
	defaultTTL = strings.TrimSpace(*defTTL)

	// Parse the sweeper interval (standard durations only — days not needed here).
	interval, err := time.ParseDuration(strings.TrimSpace(*cleanupInterval))
	if err != nil || interval <= 0 {
		log.Fatalf("invalid -cleanup-interval %q: must be a positive duration like 1h or 30m", *cleanupInterval)
	}

	// Normalise the base path: ensure a leading slash and no trailing slash.
	bp := strings.TrimSuffix(*basePath, "/")
	if bp != "" && !strings.HasPrefix(bp, "/") {
		bp = "/" + bp
	}

	config := Config{BasePath: bp, PublicDomain: strings.TrimSpace(*publicDomain)}

	// Create uploads directory if it doesn't exist
	os.MkdirAll(uploadsDir, os.ModePerm)

	// Start the background sweeper that deletes expired files.
	go startSweeper(interval)

	// Create a new ServeMux for our routes
	mux := http.NewServeMux()

	// Serve static files
	mux.Handle(bp+"/static/", http.StripPrefix(bp+"/static/", http.FileServer(http.Dir("static"))))

	// Home page
	mux.HandleFunc(bp+"/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != bp+"/" && r.URL.Path != bp {
			http.NotFound(w, r)
			return
		}
		homeHandler(w, r, config)
	})

	// Upload handler
	mux.HandleFunc(bp+"/upload", func(w http.ResponseWriter, r *http.Request) {
		uploadHandler(w, r)
	})

	// List files handler
	mux.HandleFunc(bp+"/files", func(w http.ResponseWriter, r *http.Request) {
		listFilesHandler(w, r)
	})

	// Download handler
	mux.HandleFunc(bp+"/download/", func(w http.ResponseWriter, r *http.Request) {
		downloadHandler(w, r)
	})

	// Download ZIP handler
	mux.HandleFunc(bp+"/download-zip/", func(w http.ResponseWriter, r *http.Request) {
		downloadZipHandler(w, r)
	})

	// Delete file handler
	mux.HandleFunc(bp+"/delete/", func(w http.ResponseWriter, r *http.Request) {
		deleteHandler(w, r)
	})

	// Start the server
	fmt.Printf("Listening on :%s (base path %q)\n", *port, bp)
	log.Fatal(http.ListenAndServe(":"+*port, mux))
}

// envOr returns the value of the environment variable named by key, or def
// when the variable is unset or empty.
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// dayRe matches a leading "<number>d" segment in a TTL string, e.g. "30d" in
// "30d", or "1d" in "1d12h".
var dayRe = regexp.MustCompile(`^(\d+)d`)

// parseTTL parses a time-to-live string. In addition to the units understood by
// time.ParseDuration (h, m, s, …) it accepts a leading "<n>d" days segment, so
// "30d" and "1d12h" are valid. An empty string or "never" (case-insensitive)
// reports never=true, meaning the file should not expire. Zero or negative
// durations are rejected.
func parseTTL(s string) (d time.Duration, never bool, err error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" || s == "never" {
		return 0, true, nil
	}

	// Convert a leading days segment to hours and append the remainder.
	if m := dayRe.FindStringSubmatch(s); m != nil {
		days, convErr := strconv.Atoi(m[1])
		if convErr != nil {
			return 0, false, fmt.Errorf("invalid days value %q", m[1])
		}
		rest := s[len(m[0]):]
		s = fmt.Sprintf("%dh%s", days*24, rest)
	}

	d, err = time.ParseDuration(s)
	if err != nil {
		return 0, false, fmt.Errorf("invalid duration: %v", err)
	}
	if d <= 0 {
		return 0, false, fmt.Errorf("duration must be positive")
	}
	return d, false, nil
}

// loadMetadata reads the expiry index, mapping each file's relative path to its
// RFC3339 expiry timestamp. A missing file yields an empty map. Callers must
// hold metadataMu.
func loadMetadata() (map[string]string, error) {
	data, err := os.ReadFile(metadataFile)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	m := map[string]string{}
	if len(data) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// saveMetadata writes the expiry index atomically (temp file + rename).
// Callers must hold metadataMu.
func saveMetadata(m map[string]string) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := metadataFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, metadataFile)
}

// setExpiry records that the file at relPath should expire at expiresAt.
func setExpiry(relPath string, expiresAt time.Time) error {
	metadataMu.Lock()
	defer metadataMu.Unlock()

	m, err := loadMetadata()
	if err != nil {
		return err
	}
	m[relPath] = expiresAt.Format(time.RFC3339)
	return saveMetadata(m)
}

// deleteExpiry removes any expiry entry for relPath (used for "never expire"
// uploads, which clear a stale entry from a prior upload of the same name).
func deleteExpiry(relPath string) error {
	metadataMu.Lock()
	defer metadataMu.Unlock()

	m, err := loadMetadata()
	if err != nil {
		return err
	}
	if _, ok := m[relPath]; !ok {
		return nil
	}
	delete(m, relPath)
	return saveMetadata(m)
}

// startSweeper runs sweepExpired on a ticker until the process exits.
func startSweeper(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	// Run once at startup so files that expired while the server was down are
	// cleaned up promptly rather than waiting a full interval.
	sweepExpired()
	for range ticker.C {
		sweepExpired()
	}
}

// sweepExpired deletes files whose expiry has passed and prunes metadata
// entries whose underlying file no longer exists.
func sweepExpired() {
	metadataMu.Lock()
	defer metadataMu.Unlock()

	m, err := loadMetadata()
	if err != nil {
		log.Printf("sweeper: failed to load metadata: %v", err)
		return
	}

	now := time.Now()
	changed := false
	for relPath, ts := range m {
		fullPath := filepath.Join(uploadsDir, relPath)

		// Prune entries whose file is already gone.
		if _, statErr := os.Stat(fullPath); os.IsNotExist(statErr) {
			delete(m, relPath)
			changed = true
			continue
		}

		expiresAt, parseErr := time.Parse(time.RFC3339, ts)
		if parseErr != nil {
			log.Printf("sweeper: invalid timestamp %q for %s, dropping entry", ts, relPath)
			delete(m, relPath)
			changed = true
			continue
		}

		if !now.Before(expiresAt) {
			if rmErr := os.Remove(fullPath); rmErr != nil && !os.IsNotExist(rmErr) {
				log.Printf("sweeper: failed to delete expired file %s: %v", fullPath, rmErr)
				continue
			}
			log.Printf("sweeper: deleted expired file %s (expired %s)", relPath, expiresAt.Format(time.RFC3339))
			delete(m, relPath)
			changed = true
		}
	}

	if changed {
		if err := saveMetadata(m); err != nil {
			log.Printf("sweeper: failed to save metadata: %v", err)
		}
	}
}

func homeHandler(w http.ResponseWriter, r *http.Request, config Config) {
	tmpl, err := template.ParseFiles("templates/index.html")
	if err != nil {
		sendErrorResponse(w, "Failed to load template: "+err.Error(), http.StatusInternalServerError)
		return
	}

	err = tmpl.Execute(w, map[string]string{
		"BasePath":     config.BasePath,
		"PublicDomain": config.PublicDomain,
	})

	if err != nil {
		sendErrorResponse(w, "Failed to render template: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

// ErrorResponse represents an error response
type ErrorResponse struct {
	Error string `json:"error"`
}

// sendErrorResponse sends a JSON error response
func sendErrorResponse(w http.ResponseWriter, message string, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(ErrorResponse{Error: message})
}

func uploadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		sendErrorResponse(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Parse the multipart form with 32MB max memory
	err := r.ParseMultipartForm(32 << 20)
	if err != nil {
		sendErrorResponse(w, "Failed to parse form: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Get the file from the request
	file, handler, err := r.FormFile("file")
	if err != nil {
		sendErrorResponse(w, "Failed to get file: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Check if this is a folder upload by looking for the path parameter
	path := r.FormValue("path")
	var filePath string

	if path != "" {
		// This is a folder upload
		log.Printf("Folder upload detected with path: %s", path)

		// Extract the directory structure from the path
		dirPath := filepath.Dir(path)

		// For drag and drop folders, the path might be the filename itself
		// In this case, we need to extract any directory structure from the filename
		if dirPath == "." && strings.Contains(handler.Filename, "/") {
			// Use the filename as the path
			dirPath = filepath.Dir(handler.Filename)
			path = handler.Filename
			log.Printf("Using filename as path: %s, dirPath: %s", path, dirPath)
		}

		// Create the directory structure if it doesn't exist
		uploadDir := filepath.Join("static/uploads", dirPath)
		err = os.MkdirAll(uploadDir, os.ModePerm)
		if err != nil {
			sendErrorResponse(w, "Failed to create directory: "+err.Error(), http.StatusInternalServerError)
			return
		}

		// Set the file path to include the directory structure
		filePath = filepath.Join("static/uploads", path)
	} else {
		// This is a regular file upload
		// Ensure filename is safe
		filename := filepath.Base(handler.Filename)
		filePath = filepath.Join("static/uploads", filename)
	}

	// Check if file already exists
	if fileInfo, err := os.Stat(filePath); err == nil {
		log.Printf("File already exists: %s, deleting it before upload", filePath)

		// Check if it's a directory
		if fileInfo.IsDir() {
			// Delete the directory and all its contents
			err = os.RemoveAll(filePath)
		} else {
			// Delete the file
			err = os.Remove(filePath)
		}

		if err != nil {
			log.Printf("Failed to delete existing file/folder: %s, error: %v", filePath, err)
			sendErrorResponse(w, "Failed to delete existing file/folder: "+err.Error(), http.StatusInternalServerError)
			return
		}

		log.Printf("Successfully deleted existing file/folder: %s", filePath)
	}

	// Create directory structure if needed
	dirPath := filepath.Dir(filePath)
	if err := os.MkdirAll(dirPath, os.ModePerm); err != nil {
		log.Printf("Failed to create directory structure: %s, error: %v", dirPath, err)
		sendErrorResponse(w, "Failed to create directory structure: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Create the file
	dst, err := os.Create(filePath)
	if err != nil {
		log.Printf("Failed to create file: %s, error: %v", filePath, err)
		sendErrorResponse(w, "Failed to create file: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer dst.Close()

	// Copy the uploaded file to the destination file
	bytesWritten, err := io.Copy(dst, file)
	if err != nil {
		log.Printf("Failed to save file: %s, error: %v", filePath, err)
		sendErrorResponse(w, "Failed to save file: "+err.Error(), http.StatusInternalServerError)
		return
	}

	log.Printf("Successfully uploaded file: %s, size: %d bytes", filePath, bytesWritten)

	// Record the expiry. The TTL is supplied by the uploader; an empty value
	// falls back to the server default.
	ttl := r.FormValue("ttl")
	if strings.TrimSpace(ttl) == "" {
		ttl = defaultTTL
	}
	d, never, ttlErr := parseTTL(ttl)
	if ttlErr != nil {
		sendErrorResponse(w, "Invalid TTL: "+ttlErr.Error(), http.StatusBadRequest)
		return
	}

	// The metadata key is the file's path relative to the uploads directory —
	// the same form listFilesHandler and the sweeper use.
	relPath := filepath.Base(filePath)
	if path != "" {
		relPath = path
	}
	if never {
		// Clear any stale entry from a prior upload of the same name.
		if err := deleteExpiry(relPath); err != nil {
			log.Printf("Failed to clear expiry for %s: %v", relPath, err)
		}
	} else {
		if err := setExpiry(relPath, time.Now().Add(d)); err != nil {
			log.Printf("Failed to record expiry for %s: %v", relPath, err)
		}
	}

	// Return success response
	w.Header().Set("Content-Type", "application/json")

	// Use the path if it exists, otherwise use the filename
	filename := filepath.Base(filePath)
	downloadPath := "/download/" + filename
	if path != "" {
		downloadPath = "/download/" + path
	}

	json.NewEncoder(w).Encode(map[string]any{
		"message":  "File uploaded successfully",
		"filename": filename,
		"url":      downloadPath,
		"path":     path,
	})
}

func listFilesHandler(w http.ResponseWriter, r *http.Request) {
	var fileInfos []FileInfo

	// Check if uploads directory exists
	if _, err := os.Stat(uploadsDir); os.IsNotExist(err) {
		// If directory doesn't exist, return empty list
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(fileInfos)
		return
	}

	// Load expiry metadata once so each file can report when it expires.
	metadataMu.Lock()
	meta, metaErr := loadMetadata()
	metadataMu.Unlock()
	if metaErr != nil {
		log.Printf("listFiles: failed to load metadata: %v", metaErr)
		meta = map[string]string{}
	}

	// Walk through the uploads directory recursively
	err := filepath.WalkDir(uploadsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		// Skip directories
		if d.IsDir() {
			return nil
		}

		// Skip dotfiles (e.g. the .metadata.json expiry index).
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}

		// Get file info
		fileInfo, err := d.Info()
		if err != nil {
			return nil
		}

		// Get relative path from uploads directory
		relPath, err := filepath.Rel(uploadsDir, path)
		if err != nil {
			return nil
		}

		info := FileInfo{
			Name:       d.Name(),
			Size:       fileInfo.Size(),
			URL:        "/download/" + relPath,
			Path:       relPath,
			UploadedAt: fileInfo.ModTime(),
		}
		if ts, ok := meta[relPath]; ok {
			if expiresAt, perr := time.Parse(time.RFC3339, ts); perr == nil {
				info.ExpiresAt = &expiresAt
			}
		}
		fileInfos = append(fileInfos, info)

		return nil
	})

	if err != nil {
		sendErrorResponse(w, "Failed to list files: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(fileInfos)
}

// downloadZipHandler creates a zip file from a directory and serves it
func downloadZipHandler(w http.ResponseWriter, r *http.Request) {
	// Extract the folder name from the URL
	u, err := url.Parse(r.URL.String())
	if err != nil {
		sendErrorResponse(w, "Invalid URL", http.StatusBadRequest)
		return
	}

	// Get the folder name from the path
	path := u.Path
	parts := strings.Split(path, "/download-zip/")
	if len(parts) < 2 {
		sendErrorResponse(w, "Folder not specified", http.StatusBadRequest)
		return
	}

	folderName := parts[1]
	if folderName == "" {
		sendErrorResponse(w, "Folder not specified", http.StatusBadRequest)
		return
	}

	// Check if folder exists
	folderPath := filepath.Join("static/uploads", folderName)
	if _, err := os.Stat(folderPath); os.IsNotExist(err) {
		sendErrorResponse(w, "Folder not found", http.StatusNotFound)
		return
	}

	// Set the content type and headers for zip file
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s.zip\"", folderName))

	// Create a new zip writer
	zipWriter := zip.NewWriter(w)
	defer zipWriter.Close()

	// Walk through the folder and add files to the zip
	err = filepath.WalkDir(folderPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		// Skip directories in the zip file
		if d.IsDir() {
			return nil
		}

		// Get relative path from the folder
		relPath, err := filepath.Rel(folderPath, path)
		if err != nil {
			return err
		}

		// Create a new file in the zip
		zipFile, err := zipWriter.Create(relPath)
		if err != nil {
			return err
		}

		// Open the source file
		srcFile, err := os.Open(path)
		if err != nil {
			return err
		}
		defer srcFile.Close()

		// Copy the file content to the zip
		_, err = io.Copy(zipFile, srcFile)
		return err
	})

	if err != nil {
		sendErrorResponse(w, "Failed to create zip file: "+err.Error(), http.StatusInternalServerError)
		return
	}
}

func deleteHandler(w http.ResponseWriter, r *http.Request) {
	// Only allow DELETE method
	if r.Method != http.MethodDelete {
		sendErrorResponse(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract the base path from the URL
	u, err := url.Parse(r.URL.String())
	if err != nil {
		sendErrorResponse(w, "Invalid URL", http.StatusBadRequest)
		return
	}

	// Get the file path from the URL
	path := u.Path
	parts := strings.Split(path, "/delete/")
	if len(parts) < 2 {
		sendErrorResponse(w, "File not specified", http.StatusBadRequest)
		return
	}

	filePath := parts[1]
	if filePath == "" {
		sendErrorResponse(w, "File not specified", http.StatusBadRequest)
		return
	}
	if strings.HasPrefix(filepath.Base(filePath), ".") {
		sendErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}

	// Construct the full path to the file
	fullPath := filepath.Join("static/uploads", filePath)

	// Check if file exists
	fileInfo, err := os.Stat(fullPath)
	if os.IsNotExist(err) {
		sendErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}

	// Check if it's a directory
	if fileInfo.IsDir() {
		// Delete the directory and all its contents
		err = os.RemoveAll(fullPath)
	} else {
		// Delete the file
		err = os.Remove(fullPath)
	}

	if err != nil {
		sendErrorResponse(w, "Failed to delete: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Return success response
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"message": "Successfully deleted",
		"path":    filePath,
	})
}

func downloadHandler(w http.ResponseWriter, r *http.Request) {
	// Extract the base path from the URL
	u, err := url.Parse(r.URL.String())
	if err != nil {
		sendErrorResponse(w, "Invalid URL", http.StatusBadRequest)
		return
	}

	// Get the file path from the URL
	path := u.Path
	parts := strings.Split(path, "/download/")
	if len(parts) < 2 {
		sendErrorResponse(w, "File not specified", http.StatusBadRequest)
		return
	}

	filePath := parts[1]
	if filePath == "" {
		sendErrorResponse(w, "File not specified", http.StatusBadRequest)
		return
	}
	if strings.HasPrefix(filepath.Base(filePath), ".") {
		sendErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}

	// Construct the full path to the file
	fullPath := filepath.Join("static/uploads", filePath)

	// Check if file exists
	_, statErr := os.Stat(fullPath)
	if os.IsNotExist(statErr) {
		sendErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}

	// Set the content disposition header to suggest a filename for download
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filepath.Base(filePath)))

	// Serve the file
	http.ServeFile(w, r, fullPath)
}
