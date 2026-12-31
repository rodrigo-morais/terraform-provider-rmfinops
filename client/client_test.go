package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalAPI(t *testing.T) {
	if _, e := New("http://non-local.invalid", "fake"); e == nil {
		t.Fatal("plaintext remote endpoint")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic" || r.Header.Get("X-RM-Owner") != "terraform" {
			t.Error("wrong identity")
		}
		if r.URL.Path != "/api/v1/policies/cloudflare:demo" {
			t.Error(r.URL.Path)
		}
		switch r.Method {
		case "PUT":
			var v Policy
			if e := json.NewDecoder(r.Body).Decode(&v); e != nil {
				t.Error(e)
			}
			if v.Limit != 75 {
				t.Error("wrong threshold")
			}
			json.NewEncoder(w).Encode(v)
		case "GET":
			http.NotFound(w, r)
		case "DELETE":
			http.Error(w, "synthetic", 409)
		}
	}))
	defer server.Close()
	api, e := New(server.URL, "synthetic")
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	id := "cloudflare:demo"
	if _, e = api.GetPolicy(ctx, id); !errors.Is(e, ErrAbsent) {
		t.Fatal(e)
	}
	v := Policy{Id: id, Mode: "dry-run", Limit: 75, FailClosed: true, Owner: "terraform"}
	if saved, e := api.SavePolicy(ctx, id, v); e != nil || saved != v {
		t.Fatal(saved, e)
	}
	if _, e = api.DeletePolicy(ctx, id, 1); e == nil || strings.Contains(e.Error(), "synthetic") {
		t.Fatal("expected redacted error")
	}
}
