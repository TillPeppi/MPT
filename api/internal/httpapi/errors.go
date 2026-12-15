package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
)

// errNotImplemented: Endpunkt steht in der Spec, ist aber noch nicht umgesetzt → 501.
var errNotImplemented = errors.New("not implemented")

// APIError ist ein fachlicher Fehler mit HTTP-Status und deutschem Text für den Client.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return e.Message }

// Fail erzeugt einen fachlichen Fehler (Status 400, wenn 0).
func Fail(status int, msg string) error {
	if status == 0 {
		status = http.StatusBadRequest
	}
	return &APIError{Status: status, Message: msg}
}

const msgInternal = "Es ist ein Fehler aufgetreten. Bitte versuche es später erneut."

// requestError: Body/Parameter passen nicht zur Spec (JSON kaputt, falscher Typ) → 400.
func (s *Server) requestError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Debug("ungültige anfrage", "path", r.URL.Path, "err", err, "request_id", middleware.GetReqID(r.Context()))
	writeError(w, http.StatusBadRequest, "Ungültige Anfrage.")
}

// responseError: Fehler aus einem Handler → APIError mit eigenem Status, sonst 500 (Details nur im Log).
func (s *Server) responseError(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *APIError
	switch {
	case errors.As(err, &apiErr):
		writeError(w, apiErr.Status, apiErr.Message)
	case errors.Is(err, errNotImplemented):
		writeError(w, http.StatusNotImplemented, "Noch nicht umgesetzt.")
	default:
		s.log.Error("handler-fehler", "path", r.URL.Path, "err", err, "request_id", middleware.GetReqID(r.Context()))
		writeError(w, http.StatusInternalServerError, msgInternal)
	}
}
