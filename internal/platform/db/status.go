package db

import (
	"errors"
	"net"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
)

// Status is the HTTP status of a request that failed with err: 503 when the
// database cannot be reached, so clients and load balancers retry (spec 032
// O4), else 500.
func Status(err error) int {
	var ce *pgconn.ConnectError
	var oe *net.OpError
	if errors.As(err, &ce) || errors.As(err, &oe) || pgconn.Timeout(err) {
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}
