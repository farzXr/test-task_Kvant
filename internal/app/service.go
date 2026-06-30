package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	UpstreamBaseURL        string
	CacheTTL               time.Duration
	UpstreamTimeout        time.Duration
	MaxUpstreamConcurrency int
}

type Service struct {
	cfg    Config
	client *http.Client
	cache  *Cache
	logger *slog.Logger
	limit  chan struct{}
	group  *SingleFlight
}

type User struct {
	ID       int    `json:"id"`
	FullName string `json:"full_name"`
	Email    string `json:"email,omitempty"`
	Company  string `json:"company,omitempty"`
	City     string `json:"city,omitempty"`
}

type upstreamUser struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Address struct {
		City string `json:"city"`
	} `json:"address"`
	Company struct {
		Name string `json:"name"`
	} `json:"company"`
}

func NewService(cfg Config, logger *slog.Logger) *Service {
	if cfg.UpstreamBaseURL == "" {
		cfg.UpstreamBaseURL = "https://jsonplaceholder.typicode.com"
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = time.Minute
	}
	if cfg.UpstreamTimeout <= 0 {
		cfg.UpstreamTimeout = 5 * time.Second
	}
	if cfg.MaxUpstreamConcurrency <= 0 {
		cfg.MaxUpstreamConcurrency = 8
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &Service{
		cfg: cfg,
		client: &http.Client{
			Timeout: cfg.UpstreamTimeout,
		},
		cache:  NewCache(cfg.CacheTTL),
		logger: logger,
		limit:  make(chan struct{}, cfg.MaxUpstreamConcurrency),
		group:  NewSingleFlight(),
	}
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users", s.handleUsers)
	mux.HandleFunc("GET /users/{id}", s.handleUser)
	return s.loggingMiddleware(mux)
}

func (s *Service) handleUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.users(r.Context())
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Service) handleUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid user id"})
		return
	}

	user, err := s.user(r.Context(), id)
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (s *Service) users(ctx context.Context) ([]User, error) {
	const key = "users"
	if value, ok := s.cache.Get(key); ok {
		return value.([]User), nil
	}

	value, err := s.group.Do(key, func() (any, error) {
		if value, ok := s.cache.Get(key); ok {
			return value, nil
		}

		var upstream []upstreamUser
		if err := s.fetch(ctx, "/users", &upstream); err != nil {
			return nil, err
		}

		users := make([]User, 0, len(upstream))
		for _, item := range upstream {
			users = append(users, mapUser(item))
		}
		s.cache.Set(key, users)
		return users, nil
	})
	if err != nil {
		return nil, err
	}
	return value.([]User), nil
}

func (s *Service) user(ctx context.Context, id int) (User, error) {
	key := fmt.Sprintf("user:%d", id)
	if value, ok := s.cache.Get(key); ok {
		return value.(User), nil
	}

	value, err := s.group.Do(key, func() (any, error) {
		if value, ok := s.cache.Get(key); ok {
			return value, nil
		}

		var upstream upstreamUser
		if err := s.fetch(ctx, fmt.Sprintf("/users/%d", id), &upstream); err != nil {
			return nil, err
		}

		user := mapUser(upstream)
		s.cache.Set(key, user)
		return user, nil
	})
	if err != nil {
		return User{}, err
	}
	return value.(User), nil
}

func (s *Service) fetch(ctx context.Context, path string, dst any) error {
	select {
	case s.limit <- struct{}{}:
		defer func() { <-s.limit }()
	case <-ctx.Done():
		return ctx.Err()
	}

	url := strings.TrimRight(s.cfg.UpstreamBaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%w: %s", ErrUpstream, resp.Status)
	}

	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		return err
	}
	return nil
}

func (s *Service) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "user not found"})
	case errors.Is(err, context.Canceled):
		writeJSON(w, http.StatusRequestTimeout, map[string]string{"error": "request canceled"})
	case errors.Is(err, context.DeadlineExceeded):
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "upstream timeout"})
	default:
		s.logger.Error("request failed", "error", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "upstream service unavailable"})
	}
}

func (s *Service) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		s.logger.Info(
			"http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote_addr", r.RemoteAddr,
		)
	})
}

func mapUser(user upstreamUser) User {
	return User{
		ID:       user.ID,
		FullName: user.Name,
		Email:    user.Email,
		Company:  user.Company.Name,
		City:     user.Address.City,
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

var (
	ErrNotFound = errors.New("not found")
	ErrUpstream = errors.New("upstream error")
)
