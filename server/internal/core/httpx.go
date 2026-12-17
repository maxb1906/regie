package core

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// APIError : format d'erreur unique de l'API REST.
//
//	{"error": {"code": "not_found", "message": "Machine introuvable"}}
type APIError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string { return e.Message }

// Erreurs prédéfinies.
func ErrBadRequest(msg string) *APIError { return &APIError{http.StatusBadRequest, "bad_request", msg} }
func ErrNotFound(msg string) *APIError   { return &APIError{http.StatusNotFound, "not_found", msg} }
func ErrForbidden(msg string) *APIError  { return &APIError{http.StatusForbidden, "forbidden", msg} }
func ErrConflict(msg string) *APIError   { return &APIError{http.StatusConflict, "conflict", msg} }
func ErrUnauthorized(msg string) *APIError {
	return &APIError{http.StatusUnauthorized, "unauthorized", msg}
}
func ErrUnavailable(msg string) *APIError {
	return &APIError{http.StatusServiceUnavailable, "unavailable", msg}
}

// JSON écrit une réponse JSON.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// OK écrit 200 + JSON.
func OK(w http.ResponseWriter, v any) { JSON(w, http.StatusOK, v) }

// Fail écrit une erreur ; les erreurs non typées deviennent 500 et sont journalisées.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	var ae *APIError
	if errors.As(err, &ae) {
		JSON(w, ae.Status, map[string]any{"error": ae})
		return
	}
	if IsNoRows(err) {
		JSON(w, http.StatusNotFound, map[string]any{"error": ErrNotFound("Élément introuvable")})
		return
	}
	if IsUniqueViolation(err) {
		JSON(w, http.StatusConflict, map[string]any{"error": ErrConflict("Un élément portant ce nom existe déjà")})
		return
	}
	slog.Error("erreur interne", "method", r.Method, "path", r.URL.Path, "err", err)
	JSON(w, http.StatusInternalServerError, map[string]any{"error": &APIError{500, "internal", "Erreur interne du serveur"}})
}

// Decode lit un corps JSON (1 Mio max) en refusant les champs inconnus.
func Decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return ErrBadRequest("Corps JSON invalide : " + err.Error())
	}
	return nil
}

// Page : pagination standard ?page=1&per_page=50 (max 500).
type Page struct {
	Page    int
	PerPage int
}

func (p Page) Offset() int { return (p.Page - 1) * p.PerPage }

// ParsePage lit les paramètres de pagination.
func ParsePage(r *http.Request) Page {
	p := Page{Page: 1, PerPage: 50}
	if v, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && v > 0 {
		p.Page = v
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("per_page")); err == nil && v > 0 {
		p.PerPage = min(v, 500)
	}
	return p
}

// Paged : enveloppe de liste paginée.
type Paged[T any] struct {
	Items   []T `json:"items"`
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
}

// NewPaged construit la réponse (jamais de items null).
func NewPaged[T any](items []T, total int, p Page) Paged[T] {
	if items == nil {
		items = []T{}
	}
	return Paged[T]{Items: items, Total: total, Page: p.Page, PerPage: p.PerPage}
}

// ClientIP retourne l'IP du client (X-Forwarded-For si trustProxy).
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			return strings.TrimSpace(strings.Split(xff, ",")[0])
		}
		if xr := r.Header.Get("X-Real-IP"); xr != "" {
			return xr
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// NonNilMap remplace une map nil par une map vide.
func NonNilMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}

// NonNil remplace une tranche nil par une tranche vide (JSON []).
func NonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
