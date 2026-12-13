package routes

import "net/http"

func New(register func(*http.ServeMux)) http.Handler {
	mux := http.NewServeMux()
	register(mux)
	return mux
}
