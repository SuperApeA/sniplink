package handler

import (
	"errors"
	"net/http"
	"testing"

	"sniplink/internal/service"
)

func TestMapErr(t *testing.T) {
	cases := []struct {
		err         error
		wantStatus  int
		wantMsg     string
	}{
		{service.ErrInvalidURL, http.StatusBadRequest, "invalid url, must be http/https"},
		{service.ErrInvalidCode, http.StatusBadRequest, "invalid custom_code, must match [0-9A-Za-z_-]{1,16}"},
		{service.ErrReservedCode, http.StatusBadRequest, "code is reserved"},
		{service.ErrCodeTaken, http.StatusConflict, "custom code already taken"},
		{service.ErrNotFound, http.StatusNotFound, "link not found"},
		{service.ErrUnauthorized, http.StatusUnauthorized, "unauthorized"},
		{service.ErrPermissionDenied, http.StatusForbidden, "permission denied"},
		{service.ErrQueryDBFailed, http.StatusInternalServerError, "db error"},
		{service.ErrInvalidParams, http.StatusBadRequest, "invalid parameters"},
		{service.ErrUserExists, http.StatusConflict, "username already exists"},
		{service.ErrInvalidCredentials, http.StatusUnauthorized, "invalid username or password"},
		{service.ErrTokenGeneration, http.StatusInternalServerError, "failed to generate token"},
		{errors.New("unknown"), http.StatusInternalServerError, "internal error"},
	}
	for _, c := range cases {
		status, msg := mapErr(c.err)
		if status != c.wantStatus || msg != c.wantMsg {
			t.Errorf("mapErr(%v) = (%d,%q), 期望 (%d,%q)", c.err, status, msg, c.wantStatus, c.wantMsg)
		}
	}
}
