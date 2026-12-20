package transport

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/qubeekio/micro-docs"
)

const (
	docsRead        = "docs:read"
	docsWrite       = "docs:write"
	docsPublish     = "docs:publish"
	releasesWrite   = "releases:write"
	releasesPublish = "releases:publish"
	versionsManage  = "versions:manage"
)

var (
	errConfig   = errors.New("transport: invalid DOCS_MCP_TOKENS")
	productName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	bearerToken = regexp.MustCompile(`^[a-zA-Z0-9._~+/-]+=*$`)
)

type principal struct {
	products []string
	scopes   []string
}

func (p *principal) allows(product string) bool {
	return p == nil || slices.Contains(p.products, product)
}

func (p *principal) has(scope string) bool {
	return p != nil && slices.Contains(p.scopes, scope)
}

type principalKey struct{}

type credential struct {
	digest  [sha256.Size]byte
	user    *principal
	handler http.Handler
}

// AuthenticatedMCP isolates editor capabilities from both Micro and the public MCP.
func AuthenticatedMCP(repo microdocs.Repository, issue IssuePreview, config string) (http.Handler, error) {
	var rows []json.RawMessage
	if json.Unmarshal([]byte(config), &rows) != nil || len(rows) == 0 {
		return nil, errConfig
	}
	users := make([]credential, len(rows))
	for i, row := range rows {
		token, p, err := parsePrincipal(row)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256([]byte(token))
		for _, u := range users[:i] {
			if subtle.ConstantTimeCompare(digest[:], u.digest[:]) == 1 {
				return nil, errConfig
			}
		}
		users[i] = credential{digest, p, server(repo, p, issue)}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		digest := sha256.Sum256([]byte(token))
		index := -1
		for i, u := range users {
			index = subtle.ConstantTimeSelect(subtle.ConstantTimeCompare(digest[:], u.digest[:]), i, index)
		}
		if index < 0 || len(r.Header.Values("Authorization")) != 1 || !strings.EqualFold(scheme, "Bearer") {
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		u := users[index]
		req := r.Clone(context.WithValue(r.Context(), principalKey{}, u.user))
		req.Header.Del("Authorization")
		u.handler.ServeHTTP(w, req)
	}), nil
}

// Reject duplicate and case-aliased keys instead of letting the last scope list win.
func parsePrincipal(row json.RawMessage) (string, *principal, error) {
	dec := json.NewDecoder(strings.NewReader(string(row)))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return "", nil, errConfig
	}
	var token string
	p := new(principal)
	fields := map[string]any{"token": &token, "products": &p.products, "scopes": &p.scopes}
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok || fields[key] == nil || dec.Decode(fields[key]) != nil {
			return "", nil, errConfig
		}
		delete(fields, key)
	}
	if _, err := dec.Token(); err != nil || len(fields) != 0 || len(token) < 32 || !bearerToken.MatchString(token) || len(p.products) == 0 || !p.has(docsRead) {
		return "", nil, errConfig
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", nil, errConfig
	}
	for i, product := range p.products {
		if len(product) > 100 || !productName.MatchString(product) || slices.Contains(p.products[:i], product) {
			return "", nil, errConfig
		}
	}
	for i, scope := range p.scopes {
		if slices.Contains(p.scopes[:i], scope) {
			return "", nil, errConfig
		}
		switch scope {
		case docsRead, docsWrite, docsPublish, releasesWrite, releasesPublish, versionsManage:
		default:
			return "", nil, errConfig
		}
	}
	return token, p, nil
}
