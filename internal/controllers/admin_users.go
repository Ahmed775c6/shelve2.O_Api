package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

func (a *API) adminUsers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	rows, err := a.db.Query(r.Context(), `
		SELECT u.id::text,u.name,u.email,u.created_at,u.updated_at,u.email_verified_at,u.banned_at,u.last_seen_at,u.platform,
		       (SELECT a.created_at FROM user_activity a WHERE a.user_id=u.id ORDER BY a.created_at DESC LIMIT 1),
		       (SELECT l.source_ip::text FROM request_logs l WHERE l.actor_type='user' AND l.actor_id=u.id::text AND l.source_ip IS NOT NULL ORDER BY l.created_at DESC LIMIT 1),
		       (SELECT COUNT(*) FROM records r WHERE r.owner_id=u.id AND r.collection='books' AND r.deleted_at IS NULL),
		       (SELECT COUNT(*) FROM records r WHERE r.owner_id=u.id AND r.collection='writings' AND r.deleted_at IS NULL),
		       (SELECT COUNT(*) FROM files f WHERE f.owner_id=u.id),
		       (SELECT COUNT(*) FROM error_reports e WHERE e.owner_id=u.id)
		FROM users u ORDER BY u.created_at DESC LIMIT 500`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load users")
		return
	}
	defer rows.Close()
	users := make([]map[string]any, 0)
	for rows.Next() {
		var id, name, email string
		var created, updated time.Time
		var verified, bannedAt, lastSeen, activity *time.Time
		var platform string
		var lastIP *string
		var books, writings, files, reports int64
		if err := rows.Scan(&id, &name, &email, &created, &updated, &verified, &bannedAt, &lastSeen, &platform, &activity, &lastIP, &books, &writings, &files, &reports); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load users")
			return
		}
		users = append(users, map[string]any{
			"id": id, "name": name, "email": email, "createdAt": created, "updatedAt": updated,
			"emailVerified": verified != nil, "books": books, "writings": writings,
			"files": files, "errorReports": reports, "banned": bannedAt != nil,
			"bannedAt": bannedAt, "lastSeenAt": lastSeen, "platform": platform, "latestActivityAt": activity, "lastIpAddress": lastIP,
		})
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load users")
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (a *API) adminUserByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid_id", "User id must be a UUID")
		return
	}
	switch r.Method {
	case http.MethodGet:
		a.adminUserDetails(w, r, id)
	case http.MethodPatch:
		a.updateAdminUser(w, r, id)
	case http.MethodDelete:
		a.deleteAdminUser(w, r, id)
	default:
		methodNotAllowed(w, "GET, PATCH, DELETE")
	}
}

func (a *API) adminUserDetails(w http.ResponseWriter, r *http.Request, id string) {
	var user map[string]any
	var name, email string
	var created, updated time.Time
	var verified, bannedAt, lastSeen *time.Time
	var platform string
	var lastIP *string
	var books, writings int64
	err := a.db.QueryRow(r.Context(),
		`SELECT name,email,created_at,updated_at,email_verified_at,banned_at,last_seen_at,platform,
		 (SELECT l.source_ip::text FROM request_logs l WHERE l.actor_type='user' AND l.actor_id=users.id::text AND l.source_ip IS NOT NULL ORDER BY l.created_at DESC LIMIT 1),
		 (SELECT COUNT(*) FROM records WHERE owner_id=users.id AND collection='books' AND deleted_at IS NULL),
		 (SELECT COUNT(*) FROM records WHERE owner_id=users.id AND collection='writings' AND deleted_at IS NULL)
		 FROM users WHERE id=$1`, id).
		Scan(&name, &email, &created, &updated, &verified, &bannedAt, &lastSeen, &platform, &lastIP, &books, &writings)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "User not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user")
		return
	}
	user = map[string]any{
		"id": id, "name": name, "email": email, "createdAt": created, "updatedAt": updated,
		"emailVerified": verified != nil, "banned": bannedAt != nil, "bannedAt": bannedAt,
		"lastSeenAt": lastSeen, "platform": platform, "books": books, "writings": writings, "lastIpAddress": lastIP,
	}
	rows, err := a.db.Query(r.Context(),
		`SELECT collection,id::text,data,updated_at,deleted_at FROM records WHERE owner_id=$1 ORDER BY collection,updated_at DESC`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user records")
		return
	}
	records := make([]map[string]any, 0)
	for rows.Next() {
		var collection, recordID string
		var raw []byte
		var updatedAt time.Time
		var deletedAt *time.Time
		if err := rows.Scan(&collection, &recordID, &raw, &updatedAt, &deletedAt); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user records")
			return
		}
		var data map[string]any
		if err := json.Unmarshal(raw, &data); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not decode user records")
			return
		}
		records = append(records, map[string]any{
			"collection": collection, "id": recordID, "data": data,
			"updatedAt": updatedAt, "deletedAt": deletedAt,
		})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user records")
		return
	}
	rows.Close()
	user["records"] = records
	fileRows, err := a.db.Query(r.Context(),
		`SELECT filename,kind,content_type,size_bytes,created_at FROM files WHERE owner_id=$1 ORDER BY created_at DESC`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user files")
		return
	}
	files := make([]map[string]any, 0)
	for fileRows.Next() {
		var filename, kind, contentType string
		var size int64
		var createdAt time.Time
		if err := fileRows.Scan(&filename, &kind, &contentType, &size, &createdAt); err != nil {
			fileRows.Close()
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user files")
			return
		}
		files = append(files, map[string]any{
			"filename": filename, "kind": kind, "contentType": contentType, "sizeBytes": size, "createdAt": createdAt,
		})
	}
	if err := fileRows.Err(); err != nil {
		fileRows.Close()
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user files")
		return
	}
	fileRows.Close()
	user["files"] = files
	activityRows, err := a.db.Query(r.Context(),
		`SELECT method,path,status,COALESCE(source_ip::text,''),created_at FROM request_logs
		 WHERE actor_type='user' AND actor_id=$1 ORDER BY created_at DESC LIMIT 100`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user activity")
		return
	}
	activities := make([]map[string]any, 0)
	for activityRows.Next() {
		var method, path, sourceIP string
		var status int
		var createdAt time.Time
		if err := activityRows.Scan(&method, &path, &status, &sourceIP, &createdAt); err != nil {
			activityRows.Close()
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user activity")
			return
		}
		activities = append(activities, map[string]any{
			"method": method, "path": path, "status": status, "ipAddress": sourceIP, "platform": platform, "createdAt": createdAt,
		})
	}
	if err := activityRows.Err(); err != nil {
		activityRows.Close()
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user activity")
		return
	}
	activityRows.Close()
	user["activities"] = activities
	writeJSON(w, http.StatusOK, user)
}

func (a *API) updateAdminUser(w http.ResponseWriter, r *http.Request, id string) {
	var input struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Banned   *bool  `json:"banned"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if input.Name == "" || len(input.Name) > 100 || !validEmail(input.Email) {
		writeError(w, http.StatusBadRequest, "invalid_user", "A name up to 100 bytes and a valid email are required")
		return
	}
	if input.Password != "" && (len(input.Password) < 8 || len(input.Password) > 72) {
		writeError(w, http.StatusBadRequest, "invalid_password", "Password must contain 8 to 72 bytes")
		return
	}
	var passwordHash any
	if input.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not update user password")
			return
		}
		passwordHash = string(hash)
	}
	var name, email string
	var created, updated time.Time
	var verified, bannedAt *time.Time
	err := a.db.QueryRow(r.Context(),
		`UPDATE users SET name=$1,email=$2,updated_at=NOW(),password_hash=COALESCE($4,password_hash),
		 email_verified_at=CASE WHEN LOWER(email)<>LOWER($2) THEN NULL ELSE email_verified_at END,
		 email_notifications=CASE WHEN LOWER(email)<>LOWER($2) THEN FALSE ELSE email_notifications END,
		 banned_at=CASE WHEN $3::boolean IS NULL THEN banned_at WHEN $3 THEN COALESCE(banned_at,NOW()) ELSE NULL END,
		 session_revoked_at=CASE WHEN $3 IS TRUE OR $4::text IS NOT NULL THEN NOW() ELSE session_revoked_at END
		 WHERE id=$5
		 RETURNING name,email,created_at,updated_at,email_verified_at,banned_at`,
		input.Name, input.Email, input.Banned, passwordHash, id).Scan(&name, &email, &created, &updated, &verified, &bannedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "email_in_use", "That email belongs to another account")
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "User not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not update user")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "name": name, "email": email, "createdAt": created, "updatedAt": updated,
		"emailVerified": verified != nil, "banned": bannedAt != nil,
	})
}

func (a *API) deleteAdminUser(w http.ResponseWriter, r *http.Request, id string) {
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not delete user")
		return
	}
	defer tx.Rollback(r.Context())
	rows, err := tx.Query(r.Context(), `SELECT filename,kind FROM files WHERE owner_id=$1`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user uploads")
		return
	}
	files := make([]adminOwnedFile, 0)
	for rows.Next() {
		var file adminOwnedFile
		if err := rows.Scan(&file.filename, &file.kind); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user uploads")
			return
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load user uploads")
		return
	}
	rows.Close()
	tag, err := tx.Exec(r.Context(), `DELETE FROM users WHERE id=$1`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not delete user")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not_found", "User not found")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not delete user")
		return
	}
	a.removeUnsharedUploads(r.Context(), files)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

type adminOwnedFile struct{ filename, kind string }

func (a *API) removeUnsharedUploads(ctx context.Context, files []adminOwnedFile) {
	removed := make(map[string]struct{})
	for _, file := range files {
		key := file.kind + "\x00" + file.filename
		if _, ok := removed[key]; ok {
			continue
		}
		removed[key] = struct{}{}
		var shared bool
		if err := a.db.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM files WHERE kind=$1 AND filename=$2)`,
			file.kind, file.filename).Scan(&shared); err != nil {
			log.Printf("could not check shared upload %q: %v", file.filename, err)
			continue
		}
		if shared {
			continue
		}
		path, err := safeFilePath(a.cfg.uploadDir, file.kind, file.filename)
		if err == nil {
			err = os.Remove(path)
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			log.Printf("could not remove upload %q: %v", file.filename, err)
		}
	}
}
