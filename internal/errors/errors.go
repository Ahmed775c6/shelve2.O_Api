package errors

import (
	"encoding/json"
	"net/http"
)

func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func Write(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, map[string]any{
		"error": map[string]any{"code": code, "message": message},
	})
}

func MethodNotAllowed(w http.ResponseWriter, methods string) {
	w.Header().Set("Allow", methods)
	Write(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed")
}
