package split

import (
	"testing"
)

func TestParseSplitAPIKeyMetadataJSON(t *testing.T) {
	t.Parallel()
	body := []byte(`{"name":"k1","apiKeyType":"client_side","environments":[{"id":"env-1"}]}`)
	n, typ, env, ok, err := parseSplitAPIKeyMetadataJSON(body)
	if err != nil || !ok || n != "k1" || typ != "client_side" || env != "env-1" {
		t.Fatalf("got ok=%v n=%q typ=%q env=%q err=%v", ok, n, typ, env, err)
	}
	n, typ, env, ok, err = parseSplitAPIKeyMetadataJSON([]byte(`{"name":"x","type":"server_side","environmentIds":["e2"]}`))
	if err != nil || !ok || n != "x" || typ != "server_side" || env != "e2" {
		t.Fatalf("environmentIds: ok=%v n=%q typ=%q env=%q err=%v", ok, n, typ, env, err)
	}
	_, _, _, ok, err = parseSplitAPIKeyMetadataJSON([]byte(`{"name":"x","apiKeyType":"server_side"}`))
	if err != nil || ok {
		t.Fatalf("missing env: ok=%v err=%v", ok, err)
	}
}

// key_id can hold the live SDK credential when the Split create response omits id (FME-18377),
// so it must be redacted from plan and apply output.
func TestFMEAPIKeySchemaSensitiveFields(t *testing.T) {
	s := ResourceFMEApiKey().Schema
	for _, field := range []string{"api_key", "key_id"} {
		attr, ok := s[field]
		if !ok {
			t.Fatalf("schema is missing %q", field)
		}
		if !attr.Sensitive {
			t.Errorf("%q must be Sensitive: it can contain the live SDK credential", field)
		}
	}
}
