// SPDX-License-Identifier: ISC

package hosting

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"git-nostr.dev/internal/git"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
)

const githubClientID = "Ov23liNVQ8nvfhfmvpaD"
const githubCredentialURL = "https://api.github.com/git-nostr.dev"

type githubToken struct {
	AccessToken      string
	RefreshToken     string
	ExpiresAt        time.Time
	RefreshExpiresAt time.Time
}

type githubBackend struct {
	owner string
	token string
	http  *http.Client
}

// LoginGitHub guides the user through GitHub's device flow, saves the resulting
// credentials through Git's credential helper, and returns the authenticated login.
func LoginGitHub(ctx context.Context, out io.Writer) (string, error) {
	client := newGitHubHTTPClient()
	config := githubOAuthConfig()
	oauthCtx := context.WithValue(ctx, oauth2.HTTPClient, client)
	device, err := config.DeviceAuth(oauthCtx)
	if err != nil {
		return "", fmt.Errorf("start GitHub login: %w", err)
	}
	if device.DeviceCode == "" || device.UserCode == "" || device.VerificationURI == "" || device.Expiry.IsZero() {
		return "", errors.New("GitHub did not return a device authorization code")
	}
	if _, err := fmt.Fprintf(out, "Open %s and enter code %s\n", device.VerificationURI, device.UserCode); err != nil {
		return "", err
	}
	token, err := config.DeviceAccessToken(oauthCtx, device)
	if err != nil {
		return "", fmt.Errorf("wait for GitHub authorization: %w", err)
	}
	credentials, err := githubCredentials(token, time.Now())
	if err != nil {
		return "", err
	}

	login, err := githubLogin(ctx, client, token.AccessToken)
	if err != nil {
		return "", err
	}
	if err := saveGitHubToken(ctx, credentials); err != nil {
		return "", fmt.Errorf("save GitHub login: %w", err)
	}
	return login, nil
}

func (p githubBackend) cloneURL(id string) (string, error) {
	return "https://github.com/" + p.owner + "/" + url.PathEscape(id) + ".git", nil
}

func (p githubBackend) pushURL(id string) string {
	return "ssh://git@github.com/" + p.owner + "/" + url.PathEscape(id) + ".git"
}

func (p githubBackend) provision(ctx context.Context, id, _ string) error {
	body, err := json.Marshal(struct {
		Name    string `json:"name"`
		Private bool   `json:"private"`
	}{Name: id})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.github.com/user/repos", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		return fmt.Errorf("provision GitHub repository %q: %w", id, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		var failure struct {
			Message string `json:"message"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&failure); err == nil && failure.Message != "" {
			return fmt.Errorf("provision GitHub repository %q: GitHub returned HTTP %d: %q", id, resp.StatusCode, failure.Message)
		}
		return fmt.Errorf("provision GitHub repository %q: GitHub returned HTTP %d", id, resp.StatusCode)
	}
	return nil
}

func resolveGitHub(ctx context.Context) (githubBackend, error) {
	token, err := githubAccessToken(ctx)
	if err != nil {
		return githubBackend{}, err
	}
	httpClient := newGitHubHTTPClient()
	owner, err := githubLogin(ctx, httpClient, token)
	if err != nil {
		return githubBackend{}, err
	}
	return githubBackend{owner: owner, token: token, http: httpClient}, nil
}

func githubLogin(ctx context.Context, client *http.Client, token string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("read GitHub account: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("read GitHub account: GitHub returned HTTP %d", resp.StatusCode)
	}
	var user struct {
		Login string `json:"login"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&user); err != nil {
		return "", errors.New("read GitHub account: invalid JSON response from GitHub")
	}
	return user.Login, nil
}

func githubAccessToken(ctx context.Context) (string, error) {
	saved, err := git.LookupCredential(ctx, githubCredentialURL, githubClientID)
	if err != nil {
		return "", fmt.Errorf("read GitHub login, run git nostr login github: %w", err)
	}
	if saved == nil {
		return "", errors.New("no saved GitHub login, run git nostr login github")
	}
	var token githubToken
	if err := json.Unmarshal([]byte(*saved), &token); err != nil || token.AccessToken == "" {
		return "", errors.New("invalid GitHub login, run git nostr login github")
	}
	now := time.Now()
	if token.ExpiresAt.IsZero() || token.ExpiresAt.After(now.Add(time.Minute)) {
		return token.AccessToken, nil
	}
	if token.RefreshToken == "" || !token.RefreshExpiresAt.After(now) {
		return "", errors.New("GitHub login expired, run git nostr login github")
	}
	config := githubOAuthConfig()
	oauthCtx := context.WithValue(ctx, oauth2.HTTPClient, newGitHubHTTPClient())
	refreshed, err := config.TokenSource(oauthCtx, &oauth2.Token{RefreshToken: token.RefreshToken}).Token()
	if err != nil {
		var response *oauth2.RetrieveError
		if errors.As(err, &response) && response.ErrorCode == "bad_refresh_token" {
			return "", errors.New("GitHub rejected the refresh token, run git nostr login github")
		}
		return "", fmt.Errorf("refresh GitHub login: %w", err)
	}
	token, err = githubCredentials(refreshed, time.Now())
	if err != nil {
		return "", err
	}

	if err := saveGitHubToken(ctx, token); err != nil {
		return "", fmt.Errorf("save refreshed GitHub login, run git nostr login github: %w", err)
	}
	return token.AccessToken, nil
}

func githubOAuthConfig() oauth2.Config {
	endpoint := github.Endpoint
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	return oauth2.Config{ClientID: githubClientID, Endpoint: endpoint, Scopes: []string{"public_repo"}}
}

func githubCredentials(token *oauth2.Token, now time.Time) (githubToken, error) {
	credentials := githubToken{AccessToken: token.AccessToken, ExpiresAt: token.Expiry}
	if token.Expiry.IsZero() {
		return credentials, nil
	}
	var seconds time.Duration
	switch lifetime := token.Extra("refresh_token_expires_in").(type) {
	case float64:
		seconds = time.Duration(lifetime)
	case int64:
		seconds = time.Duration(lifetime)
	}
	if token.RefreshToken == "" || seconds <= 0 {
		return githubToken{}, errors.New("GitHub did not return a usable refresh token")
	}
	credentials.RefreshToken = token.RefreshToken
	credentials.RefreshExpiresAt = now.Add(seconds * time.Second)
	return credentials, nil
}

func saveGitHubToken(ctx context.Context, token githubToken) error {
	data, err := json.Marshal(token)
	if err != nil {
		return err
	}
	return git.SaveCredential(ctx, githubCredentialURL, githubClientID, string(data))
}

func newGitHubHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
