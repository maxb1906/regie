package core

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
)

// ShortNetError : message court et lisible pour une erreur réseau
// (connexion refusée, hôte injoignable, nom introuvable, délai dépassé).
func ShortNetError(err error) string {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "délai dépassé"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "délai dépassé"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch {
		case errno == syscall.ECONNREFUSED || uintptr(errno) == 10061: // 10061 : WSAECONNREFUSED
			return "connexion refusée"
		case errno == syscall.EHOSTUNREACH || errno == syscall.ENETUNREACH || uintptr(errno) == 10065 || uintptr(errno) == 10051:
			return "hôte injoignable"
		}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "nom introuvable"
	}
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i > 0 && len(s)-i < 80 {
		s = s[i+2:]
	}
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120]) + "…"
	}
	return s
}
