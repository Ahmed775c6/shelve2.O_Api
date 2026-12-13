package controllers

import (
	"net/http"
	"strings"
	"time"
)

func (a *API) adminLogin(w http.ResponseWriter, r *http.Request) {
	rateRequest := r.Clone(r.Context())
	rateRequest.Header.Del("X-Forwarded-For")
	if !a.allowRate(rateRequest, 8, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Too many admin login attempts")
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	username := strings.TrimSpace(input.Username)
	role := ""
	if a.cfg.developerUsername != "" && secureStringEqual(username, a.cfg.developerUsername) &&
		a.cfg.developerPassword != "" && secureStringEqual(input.Password, a.cfg.developerPassword) {
		role = "developer"
	} else {
		authenticated, err := a.authenticatePrimaryAdmin(r.Context(), username, input.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not verify admin account")
			return
		}
		if authenticated {
			role = "admin"
		}
	}
	if role == "" {
		writeError(w, http.StatusUnauthorized, "invalid_admin_credentials", "Username or password is incorrect")
		return
	}
	now := time.Now().UTC()
	token, err := signAdminToken(username, role, a.cfg.jwtSecret, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not create admin session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token, "expiresAt": now.Add(adminTokenLifetime), "username": username, "role": role,
	})
}

func (a *API) adminMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"username": adminNameFrom(r), "role": adminRoleFrom(r)})
}
