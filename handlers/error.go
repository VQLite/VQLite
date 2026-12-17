package handlers

import (
	"net/http"
	vqlerrors "vqlite/errors"

	"github.com/gin-gonic/gin"
)

func abortWithError(c *gin.Context, err error) {
	c.AbortWithStatusJSON(httpStatusForError(err), gin.H{
		"status": "error",
		"error": gin.H{
			"code":    vqlerrors.Code(err),
			"message": vqlerrors.Message(err),
		},
	})
}

func abortBadRequest(c *gin.Context, err error) {
	abortWithError(c, vqlerrors.Wrap(vqlerrors.InvalidArgument, err, "%s", err.Error()))
}

func httpStatusForError(err error) int {
	switch vqlerrors.KindOf(err) {
	case vqlerrors.InvalidArgument:
		return http.StatusBadRequest
	case vqlerrors.NotFound:
		return http.StatusNotFound
	case vqlerrors.AlreadyExists, vqlerrors.Conflict:
		return http.StatusConflict
	case vqlerrors.Unavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
