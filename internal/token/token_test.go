package token

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func makeTestJWT(email, sub string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`))
	payloadBytes, _ := json.Marshal(map[string]string{"email": email, "sub": sub})
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return header + "." + payload + ".sig"
}

func TestParseConsumerAndGCP(t *testing.T) {
	jwt := makeTestJWT("alice@gmail.com", "sub-123")
	consumerJSON := `{"token":{"access_token":"at-1","refresh_token":"rt-1","expiry":"2026-12-12T10:00:00Z"},"auth_method":"consumer","id_token":"` + jwt + `"}`
	_, id1, err := Parse([]byte(consumerJSON))
	if err != nil {
		t.Fatalf("Parse consumer failed: %v", err)
	}
	if id1.Email != "alice@gmail.com" || id1.Subject != "sub-123" || id1.AuthMethod != AuthMethodConsumer {
		t.Fatalf("unexpected consumer identity: %+v", id1)
	}

	// Same Google user with GCP PayGo project gets distinct AccountID.
	gcpJSON := `{"token":{"access_token":"at-2","refresh_token":"rt-2"},"auth_method":"gcp","project_id":"my-proj","region":"us","id_token":"` + jwt + `"}`
	_, id2, err := Parse([]byte(gcpJSON))
	if err != nil {
		t.Fatalf("Parse gcp failed: %v", err)
	}
	if id2.AccountID == id1.AccountID {
		t.Fatalf("expected distinct account IDs for consumer vs gcp project")
	}
	if id2.ProjectID != "my-proj" || id2.Region != "us" {
		t.Fatalf("unexpected gcp metadata: %+v", id2)
	}
}

func TestNormalizeGoKeyringEnvelopes(t *testing.T) {
	raw := `{"token":{"access_token":"a","refresh_token":"r"},"id_token_email":"bob@gmail.com"}`
	b64 := "go-keyring-base64:" + base64.StdEncoding.EncodeToString([]byte(raw))
	_, id, err := Parse([]byte(b64))
	if err != nil {
		t.Fatalf("Parse base64 envelope failed: %v", err)
	}
	if id.Email != "bob@gmail.com" {
		t.Fatalf("got email %q, want bob@gmail.com", id.Email)
	}
}

func TestParseUnifiedCredential(t *testing.T) {
	legacyJSON := `{"token":{"access_token":"at-1","token_type":"Bearer","refresh_token":"rt-1","expiry":"2026-12-24T10:00:00Z"},"auth_method":"consumer","id_token_email":"carol@gmail.com"}`
	unifiedJSON := `{"token":{"access_token":"at-2","token_type":"Bearer","refresh_token":"rt-2","expiry":"2026-12-24T11:00:00Z"},"auth_method":"consumer","unified":true,"id_token_email":"carol@gmail.com"}`

	_, idLegacy, err := Parse([]byte(legacyJSON))
	if err != nil {
		t.Fatalf("Parse legacy failed: %v", err)
	}
	_, idUnified, err := Parse([]byte(unifiedJSON))
	if err != nil {
		t.Fatalf("Parse unified failed: %v", err)
	}
	if idLegacy.Unified {
		t.Fatalf("expected legacy Unified=false")
	}
	if !idUnified.Unified {
		t.Fatalf("expected unified Unified=true")
	}
	if idUnified.Email != "carol@gmail.com" || idUnified.AccountID != idLegacy.AccountID {
		t.Fatalf("expected stable AccountID across legacy/unified for same email: legacy=%+v unified=%+v", idLegacy, idUnified)
	}
}

func TestMaskEmail(t *testing.T) {
	cases := map[string]string{
		"a@gmail.com":        "a*****@gmail.com",
		"ab@gmail.com":       "a*****@gmail.com",
		"abc@gmail.com":      "a*****c@gmail.com",
		"abcd@gmail.com":     "a*****d@gmail.com",
		"someone@gmail.com":  "so*****ne@gmail.com",
		"not-an-email":       "not-an-email",
	}
	for in, want := range cases {
		if got := MaskEmail(in); got != want {
			t.Errorf("MaskEmail(%q) = %q, want %q", in, got, want)
		}
	}
}
