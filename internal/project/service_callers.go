package project

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
)

const MaxTokenRotationWindow = 24 * time.Hour

// WorldMCPAllowedProjectRoutes is the exact allowlist of Project internal
// endpoints permitted for the world-mcp service caller (design section 7.1).
var WorldMCPAllowedProjectRoutes = []string{
	"POST /internal/v1/project/open",
	"POST /internal/v1/project/commit",
}

// ScopedCallerToken stores only the SHA-256 digest of a caller's bearer secret
// and an optional expiry timestamp.
type ScopedCallerToken struct {
	SHA256    string
	ExpiresAt *time.Time
}

// ScopedCaller registers an independent downstream service identity with
// explicit route restrictions and optional dual-digest rotation.
type ScopedCaller struct {
	Name          string
	Tokens        []ScopedCallerToken
	AllowedRoutes []string
}

type compiledCaller struct {
	name          string
	tokens        []compiledCallerToken
	allowedRoutes map[string]bool
}

type compiledCallerToken struct {
	digest    [32]byte
	expiresAt *time.Time
}

// ParseWorldMCPCallerFromEnv loads the optional world-mcp service caller
// credentials from environment variables. It enforces SHA-256 hex format,
// distinctness from primaryServiceToken, and a <= 24h rotation window.
func ParseWorldMCPCallerFromEnv(getenv func(string) string, primaryServiceToken string, now time.Time) (*ScopedCaller, error) {
	return parseScopedCaller(getenv, primaryServiceToken, now, "world-mcp", "PROJECT_WORLD_MCP_", WorldMCPAllowedProjectRoutes)
}

// ParsePhotoCraftSpecCallerFromEnv limits the control plane to project
// authorization and fixed references. No manifest open or commit.
func ParsePhotoCraftSpecCallerFromEnv(getenv func(string) string, primary string, now time.Time) (*ScopedCaller, error) {
	return parseScopedCaller(getenv, primary, now, "photocraft-spec", "PROJECT_PHOTOCRAFT_SPEC_", []string{
		"POST /internal/v1/project/budget_access",
		"POST /internal/v1/project/budget_source",
	})
}

func ParseTryOnCallerFromEnv(getenv func(string) string, primary string, now time.Time) (*ScopedCaller, error) {
	return parseScopedCaller(getenv, primary, now, "tryon", "PROJECT_TRYON_", []string{"POST " + tryonPhotoPath})
}

func parseScopedCaller(getenv func(string) string, primaryServiceToken string, now time.Time, name, prefix string, routes []string) (*ScopedCaller, error) {
	primaryHex := strings.ToLower(strings.TrimSpace(getenv(prefix + "TOKEN_SHA256")))
	prevHex := strings.ToLower(strings.TrimSpace(getenv(prefix + "PREVIOUS_TOKEN_SHA256")))
	if primaryHex == "" && prevHex == "" {
		return nil, nil
	}
	primaryTokenSum := sha256.Sum256([]byte(primaryServiceToken))
	primaryTokenHex := hex.EncodeToString(primaryTokenSum[:])

	var tokens []ScopedCallerToken
	parseOne := func(hexStr, expEnv string, isPrevious bool) error {
		if hexStr == "" {
			return nil
		}
		if len(hexStr) != 64 {
			return errors.New(name + " token sha256 must be 64 lowercase hex chars")
		}
		if _, err := hex.DecodeString(hexStr); err != nil {
			return errors.New(name + " token sha256 invalid hex")
		}
		if hexStr == primaryTokenHex {
			return errors.New(name + " token must not share primary PROJECT_SERVICE_TOKEN")
		}
		var exp *time.Time
		if rawExp := strings.TrimSpace(getenv(expEnv)); rawExp != "" {
			parsed, err := time.Parse(time.RFC3339, rawExp)
			if err != nil {
				return errors.New("invalid " + name + " token expiry")
			}
			utc := parsed.UTC()
			if isPrevious && utc.Sub(now.UTC()) > MaxTokenRotationWindow {
				return errors.New(name + " previous token rotation window exceeds 24h")
			}
			exp = &utc
		}
		tokens = append(tokens, ScopedCallerToken{SHA256: hexStr, ExpiresAt: exp})
		return nil
	}
	if err := parseOne(primaryHex, prefix+"TOKEN_EXPIRES_AT", false); err != nil {
		return nil, err
	}
	if err := parseOne(prevHex, prefix+"PREVIOUS_TOKEN_EXPIRES_AT", true); err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, nil
	}
	return &ScopedCaller{
		Name:          name,
		Tokens:        tokens,
		AllowedRoutes: slices.Clone(routes),
	}, nil
}

func compileScopedCallers(primaryServiceToken string, callers []ScopedCaller) ([]compiledCaller, error) {
	primaryRawSum := sha256.Sum256([]byte(primaryServiceToken))
	seen := map[[32]byte]bool{}
	out := make([]compiledCaller, 0, len(callers))
	for _, c := range callers {
		if strings.TrimSpace(c.Name) == "" || len(c.Tokens) == 0 || len(c.Tokens) > 2 || len(c.AllowedRoutes) == 0 {
			return nil, ErrInvalid
		}
		cc := compiledCaller{
			name:          c.Name,
			tokens:        make([]compiledCallerToken, 0, len(c.Tokens)),
			allowedRoutes: make(map[string]bool, len(c.AllowedRoutes)),
		}
		for _, r := range c.AllowedRoutes {
			cc.allowedRoutes[r] = true
		}
		for _, tok := range c.Tokens {
			rawBytes, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(tok.SHA256)))
			if err != nil || len(rawBytes) != 32 {
				return nil, ErrInvalid
			}
			var sum [32]byte
			copy(sum[:], rawBytes)
			if subtle.ConstantTimeCompare(sum[:], primaryRawSum[:]) == 1 {
				return nil, ErrInvalid
			}
			if seen[sum] {
				return nil, ErrInvalid
			}
			seen[sum] = true
			cc.tokens = append(cc.tokens, compiledCallerToken{digest: sum, expiresAt: tok.ExpiresAt})
		}
		out = append(out, cc)
	}
	return out, nil
}

func matchScopedCaller(authHeader, method, path string, callers []compiledCaller, now time.Time) (matchedCaller bool, routeAllowed bool) {
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return false, false
	}
	rawToken := strings.TrimPrefix(authHeader, "Bearer ")
	if len(rawToken) < 32 || strings.ContainsAny(rawToken, " \r\n\t") {
		return false, false
	}
	sum := sha256.Sum256([]byte(rawToken))
	routeKey := method + " " + path
	for _, c := range callers {
		for _, tok := range c.tokens {
			if subtle.ConstantTimeCompare(sum[:], tok.digest[:]) == 1 {
				if tok.expiresAt != nil && !now.Before(*tok.expiresAt) {
					return true, false
				}
				return true, c.allowedRoutes[routeKey]
			}
		}
	}
	return false, false
}
