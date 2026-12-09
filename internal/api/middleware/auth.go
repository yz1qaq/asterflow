package middleware

import (
	"net/http"

	"github.com/yz1qaq/asterflow/internal/platform/iam"
)

func Auth(*iam.Service) Func {
	return func(next http.Handler) http.Handler {
		return next
	}
}
