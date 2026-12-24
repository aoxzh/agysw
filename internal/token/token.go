package token

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	AuthMethodConsumer = "consumer"
	AuthMethodGCP      = "gcp"

	goKeyringBase64Prefix = "go-keyring-base64:"
	goKeyringHexPrefix    = "go-keyring-encoded:"
)

// OAuthToken mirrors the Go oauth2.Token JSON written by agy / language_server.
type OAuthToken struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Expiry       string `json:"expiry,omitempty"`
}

// Document represents the credential JSON stored in the OS keyring
// (gemini:antigravity-unified on Antigravity 2.40+ or legacy gemini:antigravity).
type Document struct {
	Token        OAuthToken `json:"token"`
	AuthMethod   string     `json:"auth_method,omitempty"`
	Unified      bool       `json:"unified,omitempty"`
	IDToken      string     `json:"id_token,omitempty"`
	IDTokenEmail string     `json:"id_token_email,omitempty"`
	ProjectID    string     `json:"project_id,omitempty"`
	Region       string     `json:"region,omitempty"`
	WriterID     string     `json:"writer_id,omitempty"`
}

// Claims holds non-verified JWT payload fields parsed offline from id_token.
type Claims struct {
	Email   string `json:"email"`
	Subject string `json:"sub"`
	Name    string `json:"name"`
}

// Identity describes the parsed non-secret metadata of a credential blob.
type Identity struct {
	AccountID   string
	Email       string
	Subject     string
	AuthMethod  string
	Unified     bool
	ProjectID   string
	Region      string
	Fingerprint string
	HasRefresh  bool
	Expiry      time.Time
	HasExpiry   bool
}

// Normalize unwraps optional go-keyring envelopes and trims whitespace around the JSON payload.
func Normalize(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("empty credential payload")
	}
	s := string(trimmed)
	if strings.HasPrefix(s, goKeyringBase64Prefix) {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, goKeyringBase64Prefix))
		if err != nil {
			return nil, fmt.Errorf("decode go-keyring-base64 envelope: %w", err)
		}
		trimmed = bytes.TrimSpace(decoded)
	} else if strings.HasPrefix(s, goKeyringHexPrefix) {
		decoded, err := hex.DecodeString(strings.TrimPrefix(s, goKeyringHexPrefix))
		if err != nil {
			return nil, fmt.Errorf("decode go-keyring-encoded envelope: %w", err)
		}
		trimmed = bytes.TrimSpace(decoded)
	}
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("credential payload is not a JSON object")
	}
	return trimmed, nil
}

// Parse parses an Antigravity credential JSON blob completely offline.
func Parse(raw []byte) (*Document, *Identity, error) {
	norm, err := Normalize(raw)
	if err != nil {
		return nil, nil, err
	}
	var doc Document
	if err := json.Unmarshal(norm, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse credential JSON: %w", err)
	}
	if strings.TrimSpace(doc.Token.AccessToken) == "" && strings.TrimSpace(doc.Token.RefreshToken) == "" {
		return nil, nil, errors.New("credential contains neither access_token nor refresh_token")
	}

	claims, _ := ParseIDToken(doc.IDToken)
	email := strings.TrimSpace(claims.Email)
	if email == "" {
		email = strings.TrimSpace(doc.IDTokenEmail)
	}
	subject := strings.TrimSpace(claims.Subject)

	authMethod := strings.TrimSpace(doc.AuthMethod)
	if authMethod == "" {
		authMethod = AuthMethodConsumer
	}
	projectID := strings.TrimSpace(doc.ProjectID)
	region := strings.TrimSpace(doc.Region)
	if authMethod == AuthMethodGCP && region == "" {
		region = "global"
	}

	fp := fingerprint(doc.Token.RefreshToken, doc.Token.AccessToken)
	acctID := deriveAccountID(subject, email, authMethod, projectID, fp)

	expiry, hasExpiry := parseExpiry(doc.Token.Expiry)
	id := &Identity{
		AccountID:   acctID,
		Email:       email,
		Subject:     subject,
		AuthMethod:  authMethod,
		Unified:     doc.Unified,
		ProjectID:   projectID,
		Region:      region,
		Fingerprint: fp,
		HasRefresh:  strings.TrimSpace(doc.Token.RefreshToken) != "",
		Expiry:      expiry,
		HasExpiry:   hasExpiry,
	}
	return &doc, id, nil
}

// ParseIDToken decodes the JWT payload without network verification (strictly offline).
func ParseIDToken(jwt string) (Claims, error) {
	parts := strings.Split(strings.TrimSpace(jwt), ".")
	if len(parts) < 2 {
		return Claims{}, errors.New("malformed id_token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, err
	}
	var c Claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return Claims{}, err
	}
	return c, nil
}

func fingerprint(refreshToken, accessToken string) string {
	secret := strings.TrimSpace(refreshToken)
	if secret == "" {
		secret = strings.TrimSpace(accessToken)
	}
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])[:16]
}

func deriveAccountID(subject, email, authMethod, projectID, fp string) string {
	base := strings.TrimSpace(subject)
	if base == "" {
		base = strings.ToLower(strings.TrimSpace(email))
	}
	if base == "" {
		base = fp
	}
	if authMethod == AuthMethodGCP && projectID != "" {
		base = base + ":gcp:" + projectID
	}
	sum := sha256.Sum256([]byte(base))
	return "acct_" + hex.EncodeToString(sum[:])[:12]
}

func parseExpiry(raw string) (time.Time, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999 -0700 MST",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, v); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// MaskEmail masks the middle of the local part while keeping domain readable:
// "someone@gmail.com" -> "so*****ne@gmail.com".
func MaskEmail(email string) string {
	email = strings.TrimSpace(email)
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return email
	}
	local := []rune(email[:at])
	domain := email[at:]
	const stars = "*****"
	switch {
	case len(local) <= 2:
		return string(local[:1]) + stars + domain
	case len(local) <= 4:
		return string(local[:1]) + stars + string(local[len(local)-1:]) + domain
	default:
		return string(local[:2]) + stars + string(local[len(local)-2:]) + domain
	}
}
