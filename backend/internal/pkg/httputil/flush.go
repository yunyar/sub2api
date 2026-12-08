package httputil

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// FlushGinWriter keeps Gin's header state and propagates transport errors.
func FlushGinWriter(w gin.ResponseWriter) error {
	if f, ok := w.(interface{ FlushError() error }); ok {
		return f.FlushError()
	}
	if raw, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
		w.WriteHeaderNow()
		return http.NewResponseController(raw.Unwrap()).Flush()
	}
	return http.NewResponseController(w).Flush()
}
