package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/mktdp/core/internal/biometric"
	"github.com/mktdp/core/internal/models"
)

// Server handles HTTP API requests
type Server struct {
	provider       biometric.BiometricProvider
	router         *mux.Router
	upgrader       websocket.Upgrader
	mu             sync.RWMutex
	addr           string
	allowedOrigins map[string]struct{}
}

const (
	maxJSONBodyBytes = 4096
)

var (
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	allowedFingers  = map[string]struct{}{
		"left-thumb": {}, "left-index-finger": {}, "left-middle-finger": {}, "left-ring-finger": {}, "left-little-finger": {},
		"right-thumb": {}, "right-index-finger": {}, "right-middle-finger": {}, "right-ring-finger": {}, "right-little-finger": {},
	}
)

// NewServer creates a new API server
func NewServer(provider biometric.BiometricProvider, addr string) *Server {
	s := &Server{
		provider:       provider,
		router:         mux.NewRouter(),
		addr:           addr,
		allowedOrigins: loadAllowedOrigins(),
		upgrader:       websocket.Upgrader{},
	}
	s.upgrader.CheckOrigin = func(r *http.Request) bool { return s.isAllowedOrigin(r) }
	s.router.Use(s.securityHeadersMiddleware)
	s.setupRoutes()
	return s
}

// setupRoutes configures all API endpoints
func (s *Server) setupRoutes() {
	s.router.HandleFunc("/api/v1/status", s.handleStatus).Methods("GET")
	s.router.HandleFunc("/api/v1/enroll", s.handleEnroll).Methods("POST")
	s.router.HandleFunc("/api/v1/enroll/stop", s.handleEnrollStop).Methods("POST")
	s.router.HandleFunc("/api/v1/verify", s.handleVerify).Methods("POST")
	s.router.HandleFunc("/api/v1/verify/stop", s.handleVerifyStop).Methods("POST")
	s.router.HandleFunc("/api/v1/identify", s.handleIdentify).Methods("POST")
	s.router.HandleFunc("/api/v1/fingers/{username}", s.handleListFingers).Methods("GET")
	s.router.HandleFunc("/api/v1/fingers/{username}/{finger}", s.handleDeleteFinger).Methods("DELETE")
	s.router.HandleFunc("/api/v1/device/info", s.handleDeviceInfo).Methods("GET")
	s.router.HandleFunc("/api/v1/ws/enroll", s.handleWSEnroll)
	s.router.HandleFunc("/api/v1/ws/verify", s.handleWSVerify)
	s.router.HandleFunc("/health", s.handleHealth).Methods("GET")
}

// Start begins serving HTTP requests
func (s *Server) Start() error {
	fmt.Printf("Starting fingerprint adapter API on %s\n", s.addr)
	server := &http.Server{
		Addr:              s.addr,
		Handler:           s.router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1 MiB
	}
	return server.ListenAndServe()
}

// -- HTTP Handlers --
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	status, err := s.provider.GetStatus(ctx)
	if err != nil {
		s.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sendJSON(w, http.StatusOK, status)
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	var req models.EnrollRequest
	if err := s.decodeJSONBody(w, r, &req); err != nil {
		s.sendError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !isValidUsername(req.Username) || !isValidFinger(req.Finger) {
		s.sendError(w, http.StatusBadRequest, "invalid username or finger")
		return
	}
	ctx := r.Context()
	if timeout := s.getEnrollTimeout(); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	progressChan := make(chan models.EnrollProgress, 10)
	errChan := make(chan error, 1)
	go func() { errChan <- s.provider.EnrollStart(ctx, req.Username, req.Finger, progressChan) }()
	// SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		s.sendError(w, http.StatusInternalServerError, "streaming not supported")
		return
	}
	for {
		select {
		case prog := <-progressChan:
			data, _ := json.Marshal(prog)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
			if prog.Done {
				return
			}
		case err := <-errChan:
			if err != nil {
				errData, _ := json.Marshal(models.ErrorResponse{Error: err.Error()})
				fmt.Fprintf(w, "data: %s\n\n", errData)
				flusher.Flush()
			}
			return
		case <-ctx.Done():
			errData, _ := json.Marshal(models.ErrorResponse{Error: "timeout or cancelled"})
			fmt.Fprintf(w, "data: %s\n\n", errData)
			flusher.Flush()
			return
		}
	}
}

func (s *Server) handleEnrollStop(w http.ResponseWriter, r *http.Request) {
	if err := s.provider.EnrollStop(r.Context()); err != nil {
		s.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sendJSON(w, http.StatusOK, map[string]bool{"stopped": true})
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var req models.VerifyRequest
	if err := s.decodeJSONBody(w, r, &req); err != nil {
		s.sendError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !isValidUsername(req.Username) {
		s.sendError(w, http.StatusBadRequest, "invalid username")
		return
	}
	ctx := r.Context()
	if timeout := s.getVerifyTimeout(); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	progressChan := make(chan models.VerifyProgress, 10)
	errChan := make(chan error, 1)
	go func() { errChan <- s.provider.VerifyStart(ctx, req.Username, progressChan) }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		s.sendError(w, http.StatusInternalServerError, "streaming not supported")
		return
	}
	for {
		select {
		case prog := <-progressChan:
			data, _ := json.Marshal(prog)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
			if prog.Done {
				return
			}
		case err := <-errChan:
			if err != nil {
				errData, _ := json.Marshal(models.ErrorResponse{Error: err.Error()})
				fmt.Fprintf(w, "data: %s\n\n", errData)
				flusher.Flush()
			}
			return
		case <-ctx.Done():
			errData, _ := json.Marshal(models.ErrorResponse{Error: "timeout or cancelled"})
			fmt.Fprintf(w, "data: %s\n\n", errData)
			flusher.Flush()
			return
		}
	}
}

func (s *Server) handleVerifyStop(w http.ResponseWriter, r *http.Request) {
	if err := s.provider.VerifyStop(r.Context()); err != nil {
		s.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sendJSON(w, http.StatusOK, map[string]bool{"stopped": true})
}

func (s *Server) handleIdentify(w http.ResponseWriter, r *http.Request) {
	progressChan := make(chan models.VerifyProgress, 10)
	username, finger, err := s.provider.Identify(r.Context(), progressChan)
	if err != nil {
		s.sendError(w, http.StatusNotImplemented, err.Error())
		return
	}
	s.sendJSON(w, http.StatusOK, models.IdentifyResponse{Success: true, Username: username, Finger: finger})
}

func (s *Server) handleListFingers(w http.ResponseWriter, r *http.Request) {
	username := mux.Vars(r)["username"]
	if !isValidUsername(username) {
		s.sendError(w, http.StatusBadRequest, "invalid username")
		return
	}
	fingers, err := s.provider.ListEnrolledFingers(r.Context(), username)
	if err != nil {
		s.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sendJSON(w, http.StatusOK, map[string]interface{}{"username": username, "fingers": fingers})
}

func (s *Server) handleDeleteFinger(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	if !isValidUsername(vars["username"]) || !isValidFinger(vars["finger"]) {
		s.sendError(w, http.StatusBadRequest, "invalid username or finger")
		return
	}
	if err := s.provider.DeleteEnrolledFinger(r.Context(), vars["username"], vars["finger"]); err != nil {
		s.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sendJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleDeviceInfo(w http.ResponseWriter, r *http.Request) {
	info, err := s.provider.GetDeviceInfo(r.Context())
	if err != nil {
		s.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sendJSON(w, http.StatusOK, info)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.sendJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleWSEnroll(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	conn.SetReadLimit(maxJSONBodyBytes)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var req models.EnrollRequest
	if err := conn.ReadJSON(&req); err != nil {
		conn.WriteJSON(models.ErrorResponse{Error: "invalid request"})
		return
	}
	if !isValidUsername(req.Username) || !isValidFinger(req.Finger) {
		conn.WriteJSON(models.ErrorResponse{Error: "invalid username or finger"})
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	progressChan := make(chan models.EnrollProgress, 10)
	errChan := make(chan error, 1)
	go func() { errChan <- s.provider.EnrollStart(r.Context(), req.Username, req.Finger, progressChan) }()
	for {
		select {
		case prog := <-progressChan:
			if err := conn.WriteJSON(prog); err != nil {
				return
			}
			if prog.Done {
				return
			}
		case err := <-errChan:
			if err != nil {
				conn.WriteJSON(models.ErrorResponse{Error: err.Error()})
			}
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleWSVerify(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	conn.SetReadLimit(maxJSONBodyBytes)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var req models.VerifyRequest
	if err := conn.ReadJSON(&req); err != nil {
		conn.WriteJSON(models.ErrorResponse{Error: "invalid request"})
		return
	}
	if !isValidUsername(req.Username) {
		conn.WriteJSON(models.ErrorResponse{Error: "invalid username"})
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	progressChan := make(chan models.VerifyProgress, 10)
	errChan := make(chan error, 1)
	go func() { errChan <- s.provider.VerifyStart(r.Context(), req.Username, progressChan) }()
	for {
		select {
		case prog := <-progressChan:
			if err := conn.WriteJSON(prog); err != nil {
				return
			}
			if prog.Done {
				return
			}
		case err := <-errChan:
			if err != nil {
				conn.WriteJSON(models.ErrorResponse{Error: err.Error()})
			}
			return
		case <-r.Context().Done():
			return
		}
	}
}

// Helper functions
func (s *Server) sendJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func (s *Server) sendError(w http.ResponseWriter, status int, message string) {
	s.sendJSON(w, status, models.ErrorResponse{Error: message})
}

func (s *Server) decodeJSONBody(w http.ResponseWriter, r *http.Request, dst interface{}) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != nil && !errors.Is(err, io.EOF) {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func loadAllowedOrigins() map[string]struct{} {
	value := strings.TrimSpace(os.Getenv("FP_ADAPTER_ALLOWED_ORIGINS"))
	if value == "" {
		return nil
	}

	origins := make(map[string]struct{})
	for _, raw := range strings.Split(value, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}

		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			continue
		}
		origins[strings.ToLower(u.Scheme)+"://"+strings.ToLower(u.Host)] = struct{}{}
	}

	if len(origins) == 0 {
		return nil
	}
	return origins
}

func (s *Server) isAllowedOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// Non-browser clients may not send Origin.
		return true
	}

	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.Scheme == "" {
		return false
	}

	normalized := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	if len(s.allowedOrigins) > 0 {
		_, ok := s.allowedOrigins[normalized]
		return ok
	}

	host := strings.ToLower(u.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func isValidUsername(username string) bool {
	return usernamePattern.MatchString(username)
}

func isValidFinger(finger string) bool {
	_, ok := allowedFingers[finger]
	return ok
}

func (s *Server) getEnrollTimeout() time.Duration { return 60 * time.Second }
func (s *Server) getVerifyTimeout() time.Duration { return 30 * time.Second }
