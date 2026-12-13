package controllers

import (
	"encoding/json"
	"net/http"
	"time"
)

func (a *API) adminErrors(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	rows, err := a.db.Query(r.Context(), `
		SELECT e.id::text,e.owner_id::text,u.name,u.email,e.message,e.screen,e.platform,e.created_at,e.resolved_at,
		       e.title,e.details,e.reproduction_steps,e.metadata::text,
		       COALESCE((
		         SELECT json_agg(json_build_object(
		           'id',a.id::text,'filename',a.filename,'contentType',a.content_type,'sizeBytes',a.size_bytes
		         ) ORDER BY a.created_at)
		         FROM error_report_attachments a WHERE a.report_id=e.id
		       ),'[]'::json)::text
		FROM error_reports e JOIN users u ON u.id=e.owner_id
		ORDER BY e.created_at DESC LIMIT 500`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load error reports")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, ownerID, name, email, message, screen, platform string
		var title, details, steps, metadataJSON, attachmentsJSON string
		var created time.Time
		var resolved *time.Time
		if err := rows.Scan(&id, &ownerID, &name, &email, &message, &screen, &platform, &created, &resolved,
			&title, &details, &steps, &metadataJSON, &attachmentsJSON); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load error reports")
			return
		}
		var metadata map[string]any
		var attachments []map[string]any
		if err := json.Unmarshal([]byte(metadataJSON), &metadata); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not decode error report diagnostics")
			return
		}
		if err := json.Unmarshal([]byte(attachmentsJSON), &attachments); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not decode error report screenshots")
			return
		}
		items = append(items, map[string]any{
			"id": id, "userId": ownerID, "userName": name, "userEmail": email,
			"message": message, "title": title, "details": details, "steps": steps,
			"metadata": metadata, "attachments": attachments, "screen": screen, "platform": platform,
			"createdAt": created, "resolvedAt": resolved,
		})
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load error reports")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) adminErrorByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid_id", "Error report id must be a UUID")
		return
	}
	var input struct {
		Resolved bool `json:"resolved"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var resolvedAt any
	if input.Resolved {
		resolvedAt = time.Now().UTC()
	}
	tag, err := a.db.Exec(r.Context(), `UPDATE error_reports SET resolved_at=$1 WHERE id=$2`, resolvedAt, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not update error report")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not_found", "Error report not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"updated": true})
}
