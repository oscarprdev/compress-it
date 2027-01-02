package server

// audit records a security event. Never pass it tokens, cookies, passwords,
// emails or file names. Client addresses are for denials only.
func (h *Handler) audit(event, outcome string, attrs ...any) {
	h.log.Info("audit", append([]any{"event", event, "outcome", outcome}, attrs...)...)
}

// denied records a refused caller. userID is empty when nobody is known.
func (h *Handler) denied(client, userID, reason string) {
	attrs := []any{"reason", reason, "client", client}
	if userID != "" {
		attrs = append(attrs, "userId", userID)
	}
	h.audit("auth.denied", "denied", attrs...)
}

// throttled records a client that is cut off, once a minute: the limit stops
// calls to Auth Manager, not requests, so each one would flood the log.
func (h *Handler) throttled(client string) {
	if ok, _ := h.throttledLog.take(client); ok {
		h.denied(client, "", "too_many_failures")
	}
}
