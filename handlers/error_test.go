package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	vqlerrors "vqlite/errors"

	"github.com/gin-gonic/gin"
)

func TestHTTPStatusForError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "invalid argument", err: vqlerrors.New(vqlerrors.InvalidArgument, "bad request"), want: http.StatusBadRequest},
		{name: "not found", err: vqlerrors.New(vqlerrors.NotFound, "missing"), want: http.StatusNotFound},
		{name: "already exists", err: vqlerrors.New(vqlerrors.AlreadyExists, "exists"), want: http.StatusConflict},
		{name: "conflict", err: vqlerrors.New(vqlerrors.Conflict, "conflict"), want: http.StatusConflict},
		{name: "unavailable", err: vqlerrors.New(vqlerrors.Unavailable, "busy"), want: http.StatusServiceUnavailable},
		{name: "plain error", err: errors.New("boom"), want: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := httpStatusForError(tt.err); got != tt.want {
				t.Fatalf("httpStatusForError() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestAbortWithErrorWritesStandardJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)

	abortWithError(ctx, vqlerrors.New(vqlerrors.NotFound, "collection missing"))

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNotFound)
	}

	var body struct {
		Status string `json:"status"`
		Error  struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if body.Status != "error" {
		t.Fatalf("status body = %q, want error", body.Status)
	}
	if body.Error.Code != "not_found" {
		t.Fatalf("error code = %q, want not_found", body.Error.Code)
	}
	if body.Error.Message != "collection missing" {
		t.Fatalf("error message = %q, want collection missing", body.Error.Message)
	}
}
