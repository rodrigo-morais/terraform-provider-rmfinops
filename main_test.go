package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

func TestConfigureController(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/overview" || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("unexpected controller request")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte("{}"))
	}))
	defer server.Close()

	t.Setenv("RM_FINOPS_CONTROLLER_URL", server.URL)
	t.Setenv("RM_FINOPS_CONTROLLER_API_TOKEN", "")
	p := &rmProvider{}
	var missing provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{}, &missing)
	if !missing.Diagnostics.HasError() {
		t.Fatal("expected a missing token error")
	}

	t.Setenv("RM_FINOPS_CONTROLLER_API_TOKEN", "synthetic")
	var configured provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{}, &configured)
	api, ok := configured.ResourceData.(*client.Client)
	if !ok || configured.Diagnostics.HasError() {
		t.Fatal("expected a configured controller client")
	}
	if _, err := api.Overview(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSchema(t *testing.T) {
	server := providerserver.NewProtocol6(&rmProvider{})()
	r, e := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if e != nil || len(r.Diagnostics) != 0 || len(r.ResourceSchemas) != 6 || r.ResourceSchemas["rmfinops_service"] == nil || len(r.DataSourceSchemas) != 7 ||
		r.ResourceSchemas["rmfinops_settings"] == nil || r.DataSourceSchemas["rmfinops_catalog"] == nil || r.DataSourceSchemas["rmfinops_registration_status"] == nil {
		t.Fatalf("invalid schema %v %+v", e, r)
	}
	for _, x := range r.ResourceSchemas {
		for _, a := range x.Block.Attributes {
			if a.Name == "token" || a.Name == "password" {
				t.Fatal("secret field in state")
			}
		}
	}
}
