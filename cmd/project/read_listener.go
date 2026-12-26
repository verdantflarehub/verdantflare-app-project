package main

import (
	"errors"
	"net"
	"strconv"
	"strings"
)

// The optional peer listener preserves Open's principal, fixed revision and
// require_write checks without granting access to mutation or MCP routes.
func validateReadListener(business, protocol, read string, secure bool, token string, otherTokens []string) error {
	if read == "" && token == "" {
		return nil
	}
	invalid := errors.New("separate authenticated read listener required")
	if read == "" || len(token) < 32 || strings.ContainsAny(token, " \r\n\t") {
		return invalid
	}
	for _, other := range otherTokens {
		if token == other {
			return invalid
		}
	}
	host, port, err := net.SplitHostPort(read)
	n, parseErr := strconv.Atoi(port)
	if err != nil || parseErr != nil || n < 1 || n > 65535 {
		return invalid
	}
	if !secure {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return invalid
		}
	}
	for _, addr := range []string{business, protocol} {
		if addr == "" {
			continue
		}
		_, otherPort, splitErr := net.SplitHostPort(addr)
		other, numberErr := strconv.Atoi(otherPort)
		if splitErr != nil || numberErr != nil || other == n {
			return invalid
		}
	}
	return nil
}
