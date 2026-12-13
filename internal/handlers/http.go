package handlers

import (
	"encoding/json"
	"io"
	"net/http"

	apierrors "github.com/AhmedA3001894/Shelve_Api.git/internal/errors"
)

const maxJSONBody = 1 << 20

func MethodGate(method string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			apierrors.MethodNotAllowed(w, method)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func DecodeJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(destination); err != nil {
		apierrors.Write(w, http.StatusBadRequest, "invalid_json", "Request must contain valid JSON no larger than 1 MiB")
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		apierrors.Write(w, http.StatusBadRequest, "invalid_json", "Request must contain exactly one JSON value")
		return false
	}
	return true
}
