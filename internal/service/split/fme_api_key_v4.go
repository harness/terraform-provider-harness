package split

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	splitsdk "github.com/harness/harness-go-sdk/harness/split"
)

// FME v4 SDK API keys (FME-22096). Keys are addressed by name, which is unique per account,
// so the Terraform resource id never needs to contain the live SDK credential (FME-18377).
const (
	sdkAPIKeysV4Path     = "/api/v4/sdk-api-keys"
	sdkAPIKeysV4PageSize = 100
)

// fmeAPIKeyScope identifies where a v4 SDK key lives.
type fmeAPIKeyScope struct {
	OrgID         string
	ProjectID     string
	EnvironmentID string
}

// v4SDKAPIKey is key metadata as returned by list. The credential is only returned by create.
type v4SDKAPIKey struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	EnvironmentID string `json:"environmentId"`
}

const fmeRedactedSecret = "[redacted]"

// redactedError hides a live credential from the message while keeping the cause for errors.Is and errors.As.
type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// redactFMESecret removes secret (and its URL-escaped form) from err's message. Legacy imports
// carry the live credential in the request path, and transport errors echo the full URL.
func redactFMESecret(err error, secret string) error {
	if err == nil || secret == "" {
		return err
	}
	msg := strings.ReplaceAll(err.Error(), secret, fmeRedactedSecret)
	msg = strings.ReplaceAll(msg, url.PathEscape(secret), fmeRedactedSecret)
	return &redactedError{msg: msg, err: err}
}

// buildFMEAPIKeyID returns the non-secret Terraform id: org_id/project_id/environment_id/name.
func buildFMEAPIKeyID(scope fmeAPIKeyScope, name string) string {
	return strings.Join([]string{scope.OrgID, scope.ProjectID, scope.EnvironmentID, name}, "/")
}

// parseFMEAPIKeyID reports whether id is in the name-based format. Ids written by earlier
// provider versions hold the live credential and never match (names cannot contain `/`).
func parseFMEAPIKeyID(id string) (scope fmeAPIKeyScope, name string, ok bool) {
	parts := strings.Split(id, "/")
	if len(parts) != 4 {
		return fmeAPIKeyScope{}, "", false
	}
	for _, p := range parts {
		if p == "" {
			return fmeAPIKeyScope{}, "", false
		}
	}
	return fmeAPIKeyScope{OrgID: parts[0], ProjectID: parts[1], EnvironmentID: parts[2]}, parts[3], true
}

// validateFMEAPIKeyName enforces the v4 name rules (reject `%`, `/`, `\`).
func validateFMEAPIKeyName(name string) error {
	if name == "" {
		return fmt.Errorf("name must not be empty")
	}
	if strings.ContainsAny(name, `%/\`) {
		return fmt.Errorf("name %q must not contain '%%', '/' or '\\'", name)
	}
	return nil
}

func v4APIKeyType(apiKeyType string) string {
	return strings.ToUpper(apiKeyType)
}

func v4APIKeyQuery(client *splitsdk.APIClient, scope fmeAPIKeyScope) url.Values {
	q := url.Values{}
	q.Set("account_id", client.AccountId)
	q.Set("organization_identifier", scope.OrgID)
	q.Set("project_identifier", scope.ProjectID)
	q.Set("environment_id", scope.EnvironmentID)
	return q
}

func v4APIKeyError(op string, resp *http.Response, body []byte) error {
	return fmt.Errorf("sdk api key %s: %d %s: %s", op, resp.StatusCode, http.StatusText(resp.StatusCode), strings.TrimSpace(string(body)))
}

// v4CreateAPIKey creates a key and returns the credential. It must not be retried automatically:
// a 5xx after the server committed would leave an orphan key under the same name (409 on retry).
func v4CreateAPIKey(ctx context.Context, client *splitsdk.APIClient, scope fmeAPIKeyScope, name, apiKeyType string) (string, error) {
	payload, err := json.Marshal(map[string]string{"name": name, "type": v4APIKeyType(apiKeyType)})
	if err != nil {
		return "", err
	}
	u := client.BasePath + sdkAPIKeysV4Path + "?" + v4APIKeyQuery(client, scope).Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", v4APIKeyError("create", resp, body)
	}
	var out struct {
		Entity struct {
			Key string `json:"key"`
		} `json:"entity"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("sdk api key create: decode response: %w", err)
	}
	if out.Entity.Key == "" {
		return "", fmt.Errorf("sdk api key create returned success but no entity.key")
	}
	return out.Entity.Key, nil
}

// v4FindAPIKey pages through list and returns the key with the given name, or nil when absent.
func v4FindAPIKey(ctx context.Context, client *splitsdk.APIClient, scope fmeAPIKeyScope, name string) (*v4SDKAPIKey, error) {
	offset := 0
	for {
		q := v4APIKeyQuery(client, scope)
		q.Set("limit", strconv.Itoa(sdkAPIKeysV4PageSize))
		q.Set("offset", strconv.Itoa(offset))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, client.BasePath+sdkAPIKeysV4Path+"?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, v4APIKeyError("list", resp, body)
		}
		var page struct {
			Data       []v4SDKAPIKey `json:"data"`
			TotalCount int           `json:"totalCount"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("sdk api key list: decode response: %w", err)
		}
		for i := range page.Data {
			k := page.Data[i]
			if k.Name == name && (k.EnvironmentID == "" || k.EnvironmentID == scope.EnvironmentID) {
				return &k, nil
			}
		}
		offset += len(page.Data)
		if len(page.Data) == 0 || offset >= page.TotalCount {
			return nil, nil
		}
	}
}

// v4DeleteAPIKey deletes by name. A 404 is ambiguous: the key may be gone, or the v4 feature gates
// may be off for the account (v4 hides itself as 404). The list endpoint tells them apart, because
// it errors when the gates are off, so the key is only treated as gone when list succeeds without it.
func v4DeleteAPIKey(ctx context.Context, client *splitsdk.APIClient, scope fmeAPIKeyScope, name string) error {
	u := client.BasePath + sdkAPIKeysV4Path + "/" + url.PathEscape(name) + "?" + v4APIKeyQuery(client, scope).Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		found, err := v4FindAPIKey(ctx, client, scope, name)
		if err != nil {
			return fmt.Errorf("sdk api key delete returned 404 and the key could not be confirmed gone: %w", err)
		}
		if found != nil {
			return v4APIKeyError("delete", resp, body)
		}
		return nil
	default:
		return v4APIKeyError("delete", resp, body)
	}
}
