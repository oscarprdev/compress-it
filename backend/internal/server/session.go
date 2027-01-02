package server

import (
	"net/http"

	"github.com/oscarprdev/compress-it/backend/internal/auth"
)

// endSession signs the caller out.
//
//	DELETE /api/session
//
// It answers 204 once Auth Manager confirms the session is over, whether this
// call ended it or it already was, and 502 when that can't be confirmed.
func (h *Handler) endSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", http.MethodDelete)
		writeError(w, http.StatusMethodNotAllowed, "use DELETE")
		return
	}
	client := clientKey(r, h.limits.ClientIPHeader)
	token := auth.BearerToken(r)
	if token == "" || h.auth.Config() == nil {
		h.denied(client, "", "no_session")
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	// Never refunded: a junk token also ends in 204, so it can't be told apart
	// from a real sign-out.
	if ok, wait := h.signIns.take(client); !ok {
		retryAfter(w, wait)
		h.throttled(client)
		writeError(w, http.StatusTooManyRequests, "too many attempts, wait a minute and try again")
		return
	}
	userID, err := h.auth.Revoke(r.Context(), token)
	if err != nil {
		h.audit("auth.unavailable", "error", "userId", userID, "err", err)
		writeError(w, http.StatusBadGateway, "could not confirm the sign-out")
		return
	}
	h.audit("session.revoked", "ok", "userId", userID)
	w.WriteHeader(http.StatusNoContent)
}
