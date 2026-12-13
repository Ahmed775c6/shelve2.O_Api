package controllers

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (a *API) createAdminNotifications(w http.ResponseWriter, r *http.Request) {
	var input struct {
		AllUsers bool     `json:"allUsers"`
		UserIDs  []string `json:"userIds"`
		Title    string   `json:"title"`
		Body     string   `json:"body"`
		Channel  string   `json:"channel"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Body = strings.TrimSpace(input.Body)
	if input.Title == "" || len(input.Title) > 160 || input.Body == "" || len(input.Body) > 4000 {
		writeError(w, http.StatusBadRequest, "invalid_notification", "Title (1-160 characters) and message (1-4000 characters) are required")
		return
	}
	if input.Channel == "" {
		input.Channel = "both"
	}
	if input.Channel != "both" && input.Channel != "in_app" && input.Channel != "email" {
		writeError(w, http.StatusBadRequest, "invalid_notification", "channel must be in_app, email, or both")
		return
	}
	if input.AllUsers == (len(input.UserIDs) > 0) || len(input.UserIDs) > 1000 {
		writeError(w, http.StatusBadRequest, "invalid_recipients", "Choose all users or provide up to 1000 user IDs")
		return
	}
	var rows pgx.Rows
	var err error
	if input.AllUsers {
		rows, err = a.db.Query(r.Context(), `SELECT id::text,email,email_verified_at IS NOT NULL FROM users ORDER BY id`)
	} else {
		seen := make(map[string]struct{}, len(input.UserIDs))
		for _, id := range input.UserIDs {
			if !validUUID(id) {
				writeError(w, http.StatusBadRequest, "invalid_recipients", "Every recipient id must be a UUID")
				return
			}
			if _, duplicate := seen[id]; duplicate {
				writeError(w, http.StatusBadRequest, "invalid_recipients", "Recipient IDs cannot be duplicated")
				return
			}
			seen[id] = struct{}{}
		}
		rows, err = a.db.Query(r.Context(),
			`SELECT id::text,email,email_verified_at IS NOT NULL FROM users WHERE id=ANY($1::uuid[]) ORDER BY id`,
			input.UserIDs)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load notification recipients")
		return
	}
	type recipient struct {
		id, email string
		verified  bool
	}
	recipients := make([]recipient, 0)
	for rows.Next() {
		var item recipient
		if err := rows.Scan(&item.id, &item.email, &item.verified); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load notification recipients")
			return
		}
		recipients = append(recipients, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load notification recipients")
		return
	}
	rows.Close()
	if len(recipients) == 0 || (!input.AllUsers && len(recipients) != len(input.UserIDs)) {
		writeError(w, http.StatusNotFound, "recipients_not_found", "One or more selected users could not be found")
		return
	}
	emailSent, emailFailed, emailSkipped := 0, 0, 0
	for _, user := range recipients {
		if input.Channel != "email" && input.Channel != "both" {
			continue
		}
		if a.cfg.mailer == nil || !user.verified {
			emailSkipped++
			continue
		}
		if err := a.cfg.mailer.Send(r.Context(), user.email, input.Title, input.Body); err != nil {
			log.Printf("admin notification email delivery failed for user %s: %v", user.id, err)
			emailFailed++
			continue
		}
		emailSent++
	}
	inAppCreated := 0
	if input.Channel == "in_app" || input.Channel == "both" {
		tx, err := a.db.Begin(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not save notifications")
			return
		}
		for _, user := range recipients {
			if _, err := tx.Exec(r.Context(),
				`INSERT INTO user_notifications(id,user_id,title,body) VALUES($1,$2,$3,$4)`,
				newUUID(), user.id, input.Title, input.Body); err != nil {
				_ = tx.Rollback(r.Context())
				writeError(w, http.StatusInternalServerError, "internal_error", "Could not save notifications")
				return
			}
			inAppCreated++
		}
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not save notifications")
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"recipients": len(recipients), "inAppCreated": inAppCreated,
		"emailSent": emailSent, "emailFailed": emailFailed, "emailSkipped": emailSkipped,
	})
}

func (a *API) listNotifications(w http.ResponseWriter, r *http.Request) {
	limit, offset := 100, 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 100")
			return
		}
		limit = value
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 || value > 1000000 {
			writeError(w, http.StatusBadRequest, "invalid_offset", "offset must be between 0 and 1000000")
			return
		}
		offset = value
	}
	rows, err := a.db.Query(r.Context(),
		`SELECT id::text,title,body,created_at,read_at FROM user_notifications
		 WHERE user_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`,
		userIDFrom(r), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load notifications")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, title, body string
		var created time.Time
		var readAt *time.Time
		if err := rows.Scan(&id, &title, &body, &created, &readAt); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load notifications")
			return
		}
		items = append(items, map[string]any{
			"id": id, "title": title, "body": body, "createdAt": created, "readAt": readAt,
		})
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load notifications")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) notifications(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.listNotifications(w, r)
	case http.MethodDelete:
		tag, err := a.db.Exec(r.Context(), `DELETE FROM user_notifications WHERE user_id=$1`, userIDFrom(r))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not delete notifications")
			return
		}
		writeJSON(w, http.StatusOK, map[string]int64{"deleted": tag.RowsAffected()})
	default:
		methodNotAllowed(w, "GET, DELETE")
	}
}

func (a *API) readNotification(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid_id", "Notification id must be a UUID")
		return
	}
	tag, err := a.db.Exec(r.Context(),
		`UPDATE user_notifications SET read_at=COALESCE(read_at,NOW()) WHERE id=$1 AND user_id=$2`,
		id, userIDFrom(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not update notification")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not_found", "Notification not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"read": true})
}

func (a *API) deleteNotification(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid_id", "Notification id must be a UUID")
		return
	}
	tag, err := a.db.Exec(r.Context(),
		`DELETE FROM user_notifications WHERE id=$1 AND user_id=$2`, id, userIDFrom(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not delete notification")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not_found", "Notification not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
