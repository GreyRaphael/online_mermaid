package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"time"

	"online_mermaid/internal/auth"
	"online_mermaid/internal/db"
)

type Server struct {
	http *http.Server
}

type Config struct {
	Addr         string
	SecureCookie bool
	Auth         *auth.Handler
	Sessions     *auth.Store
	DB           *db.DB
	Assets       fs.FS
}

func New(cfg Config) *Server {
	mux := http.NewServeMux()

	// Public routes
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/auth/login", cfg.Auth.Login)
	mux.HandleFunc("GET /api/auth/session", cfg.Auth.Session)

	// Authenticated routes allowed even while mustChangePassword is true
	mux.Handle("POST /api/auth/logout", cfg.Sessions.Require(http.HandlerFunc(cfg.Auth.Logout)))
	mux.Handle("POST /api/auth/change-password", cfg.Sessions.Require(http.HandlerFunc(cfg.Auth.ChangePassword)))

	requireReady := func(next http.Handler) http.Handler {
		return cfg.Sessions.Require(cfg.Auth.RequirePasswordChanged(next))
	}

	// Diagram management API
	mux.Handle("GET /api/diagrams", requireReady(listDiagramsHandler(cfg.DB)))
	mux.Handle("POST /api/diagrams", requireReady(createDiagramHandler(cfg.DB)))
	mux.Handle("GET /api/diagrams/{id}", requireReady(getDiagramHandler(cfg.DB)))
	mux.Handle("PUT /api/diagrams/{id}", requireReady(updateDiagramHandler(cfg.DB)))
	mux.Handle("DELETE /api/diagrams/{id}", requireReady(deleteDiagramHandler(cfg.DB)))
	mux.Handle("POST /api/diagrams/{id}/duplicate", requireReady(duplicateDiagramHandler(cfg.DB)))

	// System update API
	mux.Handle("GET /api/system/update/check", requireReady(checkUpdateHandler()))
	mux.Handle("POST /api/system/update/apply", requireReady(applyUpdateHandler()))

	// Fallback for unmatched API routes
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "API route not found")
	})

	// Frontend SPA handler
	mux.Handle("/", spaHandler(cfg.Assets))

	handler := recoverPanic(requestLogger(mux))
	if cfg.SecureCookie {
		handler = securityHeadersWithHSTS(handler)
	} else {
		handler = securityHeaders(handler)
	}

	return &Server{
		http: &http.Server{
			Addr:              cfg.Addr,
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      30 * time.Second,
			IdleTimeout:       90 * time.Second,
			MaxHeaderBytes:    1 << 20,
		},
	}
}

func (s *Server) HTTPServer() *http.Server { return s.http }
func (s *Server) Handler() http.Handler    { return s.http.Handler }

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}
