package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type publicBookAssetData struct {
	kind, filename, contentType string
	data                        []byte
}

func readPublicBookAsset(header *multipart.FileHeader, kind string, maxSize int64) (*publicBookAssetData, error) {
	extension := strings.ToLower(filepath.Ext(filepath.Base(header.Filename)))
	if !validUploadType(kind, extension) || header.Size < 1 || header.Size > maxSize {
		return nil, fmt.Errorf("File type or size is not supported (maximum %d MiB)", maxSize>>20)
	}
	file, err := header.Open()
	if err != nil {
		return nil, errors.New("Could not read uploaded file")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil || len(data) == 0 || int64(len(data)) > maxSize {
		return nil, errors.New("Uploaded file is empty or too large")
	}
	headLen := len(data)
	if headLen > 512 {
		headLen = 512
	}
	detected := http.DetectContentType(data[:headLen])
	if !validDetectedType(extension, detected) && !(extension == ".mobi" && validMobi(data)) {
		return nil, errors.New("File content does not match its extension")
	}
	contentType := mime.TypeByExtension(extension)
	if contentType == "" && extension == ".epub" {
		contentType = "application/epub+zip"
	}
	if contentType == "" && extension == ".mobi" {
		contentType = "application/x-mobipocket-ebook"
	}
	return &publicBookAssetData{
		kind:     map[string]string{"books": "book", "covers": "cover"}[kind],
		filename: filepath.Base(header.Filename), contentType: contentType, data: data,
	}, nil
}

func validCoverColor(value string) bool {
	switch value {
	case "cover-blue", "cover-purple", "cover-red", "cover-green", "cover-teal", "cover-amber", "cover-slate", "cover-rose":
		return true
	default:
		return false
	}
}

func (a *API) publicBookAsset(w http.ResponseWriter, r *http.Request) {
	id, kind := r.PathValue("id"), r.PathValue("kind")
	if !validUUID(id) || (kind != "book" && kind != "cover") {
		writeError(w, http.StatusBadRequest, "invalid_asset", "Published book asset is invalid")
		return
	}
	var filename, contentType string
	var data []byte
	err := a.db.QueryRow(r.Context(),
		`SELECT filename,content_type,data FROM shelf_public_assets WHERE book_id=$1 AND kind=$2`, id, kind).
		Scan(&filename, &contentType, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "Published book asset not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load published book asset")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if kind == "book" {
		disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(filename)})
		if disposition != "" {
			w.Header().Set("Content-Disposition", disposition)
		}
	}
	_, _ = w.Write(data)
}

func (a *API) publicBooks(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT data FROM shelf_public_books ORDER BY updated_at DESC LIMIT 500`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load public books")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var raw []byte
		var item map[string]any
		if err := rows.Scan(&raw); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load public books")
			return
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not decode public book")
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load public books")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) addPublicBook(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid_id", "Public book id must be a UUID")
		return
	}
	var raw []byte
	if err := a.db.QueryRow(r.Context(), `SELECT data FROM shelf_public_books WHERE id=$1`, id).Scan(&raw); errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "Public book not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load public book")
		return
	}
	var publicBook map[string]any
	if err := json.Unmarshal(raw, &publicBook); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not decode public book")
		return
	}
	now := time.Now().UTC()
	book := map[string]any{
		"id": newUUID(), "title": publicBook["title"], "author": publicBook["author"],
		"category": publicBook["category"], "description": publicBook["description"],
		"coverImage": publicBook["coverImage"], "coverColor": publicBook["coverColor"],
		"totalPages": publicBook["totalPages"], "currentPage": 0, "status": "unread", "uploadedAt": now,
	}
	if err := validateRequiredFields("books", book); err != nil {
		writeError(w, http.StatusInternalServerError, "invalid_public_book", fmt.Sprintf("Published book is invalid: %v", err))
		return
	}
	if err := validateDocument(book); err != nil {
		writeError(w, http.StatusInternalServerError, "invalid_public_book", "Published book is invalid")
		return
	}
	rawBook, err := json.Marshal(book)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not encode public book")
		return
	}
	if _, err := a.db.Exec(r.Context(),
		`INSERT INTO records(owner_id,collection,id,data,updated_at) VALUES($1,'books',$2,$3,$4)`,
		userIDFrom(r), book["id"], rawBook, now); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not add public book to library")
		return
	}
	writeJSON(w, http.StatusCreated, book)
}
