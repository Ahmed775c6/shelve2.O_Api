package controllers

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func (a *API) adminBooks(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := a.db.Query(r.Context(), `SELECT id::text,data,created_at,updated_at FROM shelf_public_books ORDER BY updated_at DESC`)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load public books")
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id string
			var raw []byte
			var created, updated time.Time
			if err := rows.Scan(&id, &raw, &created, &updated); err != nil {
				writeError(w, http.StatusInternalServerError, "internal_error", "Could not load public books")
				return
			}
			var data map[string]any
			if err := json.Unmarshal(raw, &data); err != nil {
				writeError(w, http.StatusInternalServerError, "internal_error", "Could not decode public book")
				return
			}
			data["id"], data["createdAt"], data["updatedAt"] = id, created, updated
			items = append(items, data)
		}
		writeJSON(w, http.StatusOK, items)
	case http.MethodPost:
		a.createAdminBook(w, r)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (a *API) createAdminBook(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title       string `json:"title"`
		Author      string `json:"author"`
		Category    string `json:"category"`
		Description string `json:"description"`
		CoverImage  string `json:"coverImage"`
		CoverColor  string `json:"coverColor"`
		TotalPages  int    `json:"totalPages"`
		FileName    string `json:"fileName"`
		FileMime    string `json:"fileMimeType"`
		CoverName   string `json:"coverFileName"`
		CoverMime   string `json:"coverMimeType"`
	}
	var bookAsset, coverAsset *publicBookAssetData
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, maxUpload+(5<<20)+(1<<20))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_book", "Book upload is too large or malformed")
			return
		}
		defer r.MultipartForm.RemoveAll()
		if len(r.MultipartForm.Value["book"]) != 1 || json.Unmarshal([]byte(r.MultipartForm.Value["book"][0]), &input) != nil {
			writeError(w, http.StatusBadRequest, "invalid_book", "Book details are missing or invalid")
			return
		}
		var err error
		if files := r.MultipartForm.File["bookFile"]; len(files) > 1 {
			writeError(w, http.StatusBadRequest, "invalid_book", "Only one book file may be uploaded")
			return
		} else if len(files) == 1 {
			bookAsset, err = readPublicBookAsset(files[0], "books", maxUpload)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid_book_file", err.Error())
				return
			}
		}
		if files := r.MultipartForm.File["coverFile"]; len(files) > 1 {
			writeError(w, http.StatusBadRequest, "invalid_book", "Only one cover image may be uploaded")
			return
		} else if len(files) == 1 {
			coverAsset, err = readPublicBookAsset(files[0], "covers", 5<<20)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid_cover", err.Error())
				return
			}
		}
	} else if !decodeJSON(w, r, &input) {
		return
	}
	input.Title, input.Author = strings.TrimSpace(input.Title), strings.TrimSpace(input.Author)
	input.Category, input.Description = strings.TrimSpace(input.Category), strings.TrimSpace(input.Description)
	input.CoverImage, input.CoverColor = strings.TrimSpace(input.CoverImage), strings.TrimSpace(input.CoverColor)
	if input.Title == "" || len(input.Title) > 200 || input.Author == "" || len(input.Author) > 200 ||
		len(input.Category) > 100 || len(input.Description) > 10000 || input.TotalPages < 0 || input.TotalPages > 100000 {
		writeError(w, http.StatusBadRequest, "invalid_book", "Provide a title, author, and valid book details")
		return
	}
	if input.CoverColor == "" {
		input.CoverColor = "cover-blue"
	}
	if !validCoverColor(input.CoverColor) {
		writeError(w, http.StatusBadRequest, "invalid_book", "Choose a supported cover color")
		return
	}
	if input.CoverImage != "" && !strings.HasPrefix(input.CoverImage, "https://") && !strings.HasPrefix(input.CoverImage, "/") {
		writeError(w, http.StatusBadRequest, "invalid_book", "Cover image must use HTTPS or a local path")
		return
	}
	now := time.Now().UTC()
	id := newUUID()
	if coverAsset != nil {
		input.CoverImage = "/api/public/books/" + id + "/assets/cover"
		input.CoverName, input.CoverMime = coverAsset.filename, coverAsset.contentType
	}
	if bookAsset != nil {
		input.FileName, input.FileMime = bookAsset.filename, bookAsset.contentType
	}
	data := map[string]any{
		"id": id, "title": input.Title, "author": input.Author, "category": input.Category,
		"description": input.Description, "coverImage": input.CoverImage,
		"coverColor": input.CoverColor, "totalPages": input.TotalPages, "createdAt": now, "updatedAt": now,
		"fileName": input.FileName, "fileMimeType": input.FileMime, "coverFileName": input.CoverName,
		"coverMimeType": input.CoverMime,
	}
	if bookAsset != nil {
		data["publicFileUrl"] = "/api/public/books/" + id + "/assets/book"
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not publish book")
		return
	}
	defer tx.Rollback(r.Context())
	raw, err := json.Marshal(data)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not encode public book")
		return
	}
	if _, err := tx.Exec(r.Context(),
		`INSERT INTO shelf_public_books(id,data,created_at,updated_at) VALUES($1,$2,$3,$3)`,
		id, raw, now); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not publish book")
		return
	}
	for _, asset := range []*publicBookAssetData{bookAsset, coverAsset} {
		if asset == nil {
			continue
		}
		if _, err := tx.Exec(r.Context(),
			`INSERT INTO shelf_public_assets(id,book_id,kind,filename,content_type,size_bytes,data) VALUES($1,$2,$3,$4,$5,$6,$7)`,
			newUUID(), id, asset.kind, asset.filename, asset.contentType, len(asset.data), asset.data); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not store published book files")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not publish book")
		return
	}
	writeJSON(w, http.StatusCreated, data)
}

func (a *API) adminBookByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid_id", "Public book id must be a UUID")
		return
	}
	if r.Method != http.MethodDelete {
		methodNotAllowed(w, "DELETE")
		return
	}
	tag, err := a.db.Exec(r.Context(), `DELETE FROM shelf_public_books WHERE id=$1`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not remove public book")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not_found", "Public book not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
