package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	wire "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

func TestServiceResourceSchema(t *testing.T) {
	server := providerserver.NewProtocol6(&rmProvider{})()
	response, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range response.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("schema diagnostic: %s: %s", diagnostic.Summary, diagnostic.Detail)
		}
	}
	service := response.ResourceSchemas["rmfinops_service"]
	if service == nil || service.Block == nil {
		t.Fatal("rmfinops_service resource schema missing")
	}
	attributes := map[string]*tfprotov6.SchemaAttribute{}
	for _, attribute := range service.Block.Attributes {
		attributes[attribute.Name] = attribute
	}
	for _, name := range []string{"id", "definition_json"} {
		if attributes[name] == nil || !attributes[name].Required {
			t.Errorf("%s must be a required attribute", name)
		}
	}
	if attributes["version"] == nil || !attributes["version"].Computed {
		t.Error("version must be computed")
	}
}

func TestServiceResourceLifecycle(t *testing.T) {
	ctx := context.Background()
	const id = "fixture.test"
	const definition = `{"id":"fixture.test","provider":"fixture","name":"Synthetic","measurement":{"meters":[{"id":"writes","allowance":{"value":120}}]},"providerMetadata":{"unknown":{"version":9}}}`
	var current map[string]any
	if err := json.Unmarshal([]byte(definition), &current); err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	var version int
	var methods []string
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.URL.Path != "/api/v1/services/"+id || r.Header.Get("X-RM-Owner") != "terraform" || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "bad request", 400)
			return
		}
		switch r.Method {
		case "PUT":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				http.Error(w, "bad JSON", 400)
				return
			}
			if version > 0 && body["version"] != float64(version) {
				t.Errorf("update version = %v, want %d", body["version"], version)
			}
			def, ok := body["definition"].(map[string]any)
			if !ok {
				t.Error("missing definition object")
				http.Error(w, "missing definition", 400)
				return
			}
			stored = def
			version++
		case "GET":
			if stored == nil {
				http.NotFound(w, r)
				return
			}
		case "DELETE":
			if r.Header.Get("If-Match") != fmt.Sprintf(`"%d"`, version) {
				t.Errorf("delete version = %q", r.Header.Get("If-Match"))
			}
			stored = nil
		default:
			t.Errorf("unexpected method %s", r.Method)
			http.Error(w, "bad method", 405)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "owner": "terraform", "version": version, "definition": stored})
	}))
	defer httpServer.Close()
	t.Setenv("RM_FINOPS_CONTROLLER_URL", httpServer.URL)
	t.Setenv("RM_FINOPS_CONTROLLER_API_TOKEN", "synthetic")
	server := providerserver.NewProtocol6(&rmProvider{})()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || schemas.ResourceSchemas["rmfinops_service"] == nil {
		t.Fatalf("service schema unavailable: %v", err)
	}
	check := func(diags []*tfprotov6.Diagnostic) {
		t.Helper()
		for _, d := range diags {
			if d.Severity == tfprotov6.DiagnosticSeverityError {
				t.Fatalf("%s: %s", d.Summary, d.Detail)
			}
		}
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &tfprotov6.DynamicValue{JSON: []byte("{}")}})
	if err != nil {
		t.Fatal(err)
	}
	check(configured.Diagnostics)
	attributes := schemas.ResourceSchemas["rmfinops_service"].Block.Attributes
	state := func(def string) *tfprotov6.DynamicValue {
		values := map[string]any{}
		for _, a := range attributes {
			values[a.Name] = nil
		}
		values["id"] = id
		values["definition_json"] = def
		raw, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		return &tfprotov6.DynamicValue{JSON: raw}
	}
	null := &tfprotov6.DynamicValue{JSON: []byte("null")}
	planned := state(definition)
	created, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: "rmfinops_service", PriorState: null, PlannedState: planned, Config: planned,
	})
	if err != nil {
		t.Fatal(err)
	}
	check(created.Diagnostics)
	if version != 1 || stored["providerMetadata"] == nil {
		t.Fatalf("definition not retained: %v", stored)
	}
	current["name"] = "Updated"
	updatedJSON, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	updatedPlan := state(string(updatedJSON))
	updated, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: "rmfinops_service", PriorState: created.NewState, PlannedState: updatedPlan, Config: updatedPlan,
	})
	if err != nil {
		t.Fatal(err)
	}
	check(updated.Diagnostics)
	if version != 2 || stored["name"] != "Updated" || stored["providerMetadata"] == nil {
		t.Fatalf("update not retained: %v", stored)
	}
	imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "rmfinops_service", ID: id})
	if err != nil {
		t.Fatal(err)
	}
	check(imported.Diagnostics)
	if len(imported.ImportedResources) != 1 {
		t.Fatal("expected one imported resource")
	}
	read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "rmfinops_service", CurrentState: imported.ImportedResources[0].State})
	if err != nil {
		t.Fatal(err)
	}
	check(read.Diagnostics)
	deleted, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: "rmfinops_service", PriorState: updated.NewState, PlannedState: null, Config: null,
	})
	if err != nil {
		t.Fatal(err)
	}
	check(deleted.Diagnostics)
	if stored != nil || len(methods) < 4 {
		t.Fatalf("incomplete lifecycle: %v", methods)
	}
}

func TestServiceResponseRejectsMismatchedDefinition(t *testing.T) {
	const id = "fixture.enrollment"
	for _, definition := range []string{`{"id":"other.enrollment"}`, `{"name":"Missing identity"}`} {
		var diagnostics diag.Diagnostics
		stored := wire.Service{Id: id, Owner: "terraform", Version: 2, Definition: json.RawMessage(definition)}
		if validateServiceResponse(id, stored, &diagnostics) || !diagnostics.HasError() {
			t.Errorf("accepted %s for %q", definition, id)
		}
	}
}
