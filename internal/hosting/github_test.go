// SPDX-License-Identifier: ISC

package hosting

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type githubProvisionTransport struct {
	t      *testing.T
	status int
	body   string
}

func (transport githubProvisionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || req.URL.String() != "https://api.github.com/user/repos" ||
		req.Header.Get("Authorization") != "Bearer test-token" {
		transport.t.Fatalf("unexpected provisioning request: %s %s", req.Method, req.URL)
	}
	var body struct {
		Name    string
		Private *bool
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Name != "project" || body.Private == nil || *body.Private {
		transport.t.Fatalf("expected a public project repository, got %+v, %v", body, err)
	}
	return &http.Response{StatusCode: transport.status, Body: io.NopCloser(strings.NewReader(transport.body))}, nil
}

func TestGitHubRepository(t *testing.T) {
	client := testClient(t)
	provider := Provider{backend: githubBackend{owner: "alice"}, client: client}

	draft, err := provider.Repository("my project?")

	if err != nil || draft.ID != "my project?" || draft.Name != "my project?" ||
		!slices.Equal(draft.Clone, []string{"https://github.com/alice/my%20project%3F.git"}) || !slices.Equal(draft.Relays, client.URLs()) {
		t.Fatalf("Repository = %v, %v", draft, err)
	}
}

func TestProvisionGitHub(t *testing.T) {
	provider := Provider{backend: githubBackend{owner: "alice", token: "test-token", http: &http.Client{
		Transport: githubProvisionTransport{t: t, status: http.StatusCreated},
	}}}

	err := provider.Provision(t.Context(), "project", "trunk")

	if err != nil {
		t.Fatal(err)
	}
}

func TestProvisionGitHubFailure(t *testing.T) {
	provider := Provider{backend: githubBackend{owner: "alice", token: "test-token", http: &http.Client{
		Transport: githubProvisionTransport{
			t: t, status: http.StatusForbidden, body: `{"message":"Resource not accessible by integration"}`,
		},
	}}}

	err := provider.Provision(t.Context(), "project", "")

	if err == nil || !strings.Contains(err.Error(), `HTTP 403: "Resource not accessible by integration"`) {
		t.Fatalf("Provision = %v, want GitHub’s 403 message", err)
	}
}
