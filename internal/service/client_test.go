package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestClient(t *testing.T) {
	logins, query := 0, ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/tokens" {
			var user struct{ Username, Password string }
			if err := json.NewDecoder(r.Body).Decode(&user); err != nil || user.Username != "u@internal" || user.Password != "p" {
				t.Errorf("login with %+v, %v", user, err)
			}
			logins++
			fmt.Fprintf(w, `{"token":"t%d","expires_at":null}`, logins)
			return
		}
		// the first session has expired
		if r.Header.Get("Authorization") != "Bearer t2" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"detail":"An SSO token of the engine is required"}`)
			return
		}
		query = r.URL.RawQuery
		fmt.Fprintf(w, `{"id":%q}`, r.Method+" "+r.URL.EscapedPath())
	}))
	defer server.Close()
	client := New(Config{URL: server.URL + "/api/", Version: "v2", Username: "u@internal", Password: "p"})
	for range 2 {
		object, err := client.Get(t.Context(), "groups", "a/b")
		if err != nil || object["id"] != "GET /api/v2/groups/a%2Fb" {
			t.Errorf("got %v, %v", object, err)
		}
	}
	if err := client.DeleteWith(t.Context(), url.Values{"force": {"true"}}, "groups", "a"); err != nil || query != "force=true" {
		t.Errorf("deleted with %q, %v", query, err)
	}
	if logins != 2 {
		t.Errorf("%d logins, want 2", logins)
	}
	if _, err := client.Get(t.Context(), "groups", ""); err == nil {
		t.Error("an object without an ID is the whole collection")
	}
}

func TestClientErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		status   int
		body     string
		notFound bool
		want     string
	}{
		"object":       {404, `{"detail":"Group not found"}`, true, "Group not found (404)"},
		"unknown path": {404, `{"detail":"Not Found"}`, false, "Not Found (404)"},
		"path of oVKS": {404, `{"detail":"Not found"}`, false, "Not found (404)"},
		"no service":   {404, `<html>404</html>`, false, "is ovirt-autoscaling installed and running there?"},
		"proxy":        {503, `<html>503</html>`, false, "503 Service Unavailable, is ovirt-autoscaling"},
		"conflict":     {409, `{"detail":"An autoscaling group named a exists"}`, false, "An autoscaling group named a exists (409)"},
		"schema": {422, `{"detail":[{"loc":["body","network_interfaces",0,"nic"],"msg":"too short","type":"x"},{"loc":["body"],"msg":"wrong","type":"y"}]}`,
			false, "network_interfaces.0.nic: too short; wrong (422)"},
		"no JSON": {200, `<html>welcome</html>`, false, "the answer is not one of ovirt-autoscaling"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v2/tokens" {
				fmt.Fprint(w, `{"token":"t"}`)
				return
			}
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		_, err := New(Config{Name: "ovirt-autoscaling", URL: server.URL, Version: "v2"}).Get(t.Context(), "groups", "g")
		server.Close()
		if err == nil || errors.Is(err, ErrNotFound) != tc.notFound || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, not found: %v", name, err, errors.Is(err, ErrNotFound))
		}
	}
}

// Without the service nothing may look like an object that is gone.
func TestClientLoginFails(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	_, err := New(Config{URL: server.URL}).Get(t.Context(), "groups", "g")
	if err == nil || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "failed to log in") {
		t.Errorf("got %v", err)
	}
}

func TestURLOfEngine(t *testing.T) {
	got, err := URLOfEngine("https://engine.example.com:8443/ovirt-engine/api", "/ovirt-autoscaling-api")
	if err != nil || got != "https://engine.example.com:8443/ovirt-autoscaling-api" {
		t.Errorf("got %s, %v", got, err)
	}
}
