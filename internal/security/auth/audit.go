package auth

import (
	"net/http"

	"rsg/internal/platform/server"
	"rsg/internal/security/audit"
)

// AuditEntry builds an audit entry for the request's principal.
func AuditEntry(r *http.Request, action, targetType, targetID string, details any) audit.Entry {
	return auditEntry(r, From(r.Context()), action, targetType, targetID, details)
}

func clientIP(r *http.Request) string {
	if a := server.ClientIP(r.Context()); a.IsValid() {
		return a.String()
	}
	return ""
}

func auditEntry(r *http.Request, p *Principal, action, targetType, targetID string, details any) audit.Entry {
	e := audit.Entry{Actor: "anonymous", ClientIP: clientIP(r), Action: action, TargetType: targetType, TargetID: targetID, Details: details}
	if p != nil && !p.Anonymous {
		e.Actor, e.ActorID = p.Username, &p.UserID
	}
	return e
}

// audit is best-effort, for events with no change to commit (sign-in,
// sign-out). Changes write their audit row inside their own transaction.
func (s *Service) audit(r *http.Request, p *Principal, action, targetType, targetID string, details any) {
	if err := audit.Write(r.Context(), s.pool, auditEntry(r, p, action, targetType, targetID, details)); err != nil {
		s.log.ErrorContext(r.Context(), "audit write failed", "action", action, "err", err)
	}
}
