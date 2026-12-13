package controllers

import (
	"net/http"
	"strconv"
	"time"
)

func (a *API) adminRequests(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 500 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 500")
			return
		}
		limit = value
	}
	actorType := r.URL.Query().Get("actorType")
	if actorType != "" && actorType != "admin" && actorType != "user" && actorType != "anonymous" {
		writeError(w, http.StatusBadRequest, "invalid_actor_type", "actorType must be admin, user, or anonymous")
		return
	}
	rows, err := a.db.Query(r.Context(),
		`SELECT id,method,path,status,duration_ms,created_at,actor_type,actor_id,COALESCE(source_ip::text,''),
		        user_agent,request_bytes,response_bytes
		 FROM request_logs WHERE ($1='' OR actor_type=$1) ORDER BY id DESC LIMIT $2`, actorType, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load request history")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, duration int64
		var method, path, requestActorType, actorID, sourceIP, userAgent string
		var status int
		var requestBytes, responseBytes int64
		var created time.Time
		if err := rows.Scan(&id, &method, &path, &status, &duration, &created, &requestActorType,
			&actorID, &sourceIP, &userAgent, &requestBytes, &responseBytes); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load request history")
			return
		}
		items = append(items, map[string]any{
			"id": id, "method": method, "path": path, "status": status,
			"durationMs": duration, "createdAt": created, "actorType": requestActorType,
			"actorId": actorID, "ipAddress": sourceIP, "userAgent": userAgent,
			"requestBytes": requestBytes, "responseBytes": responseBytes,
		})
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load request history")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) adminAlerts(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `
		SELECT id,category,title,details,created_at FROM (
			SELECT id::text,'error'::text AS category,COALESCE(NULLIF(screen,''),'App error') AS title,
			       message AS details,created_at
			FROM error_reports WHERE resolved_at IS NULL
			UNION ALL
			SELECT id::text,'insight'::text,category,message,created_at
			FROM user_feedback WHERE status='new'
			UNION ALL
			SELECT id::text,'server_error'::text,method || ' ' || path,'HTTP ' || status,created_at
			FROM request_logs WHERE status>=500 AND created_at>NOW()-INTERVAL '24 hours'
		) alerts ORDER BY created_at DESC LIMIT 50`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load admin alerts")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, category, title, details string
		var created time.Time
		if err := rows.Scan(&id, &category, &title, &details, &created); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load admin alerts")
			return
		}
		items = append(items, map[string]any{
			"id": id, "category": category, "title": title, "details": details, "createdAt": created,
		})
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load admin alerts")
		return
	}
	writeJSON(w, http.StatusOK, items)
}
