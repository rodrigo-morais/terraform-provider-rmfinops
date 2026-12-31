package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	wire "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

func TestRegistrationWritesTemplateInputMap(t *testing.T) {
	values := map[string]string{"queue": "jobs", "allowedOrigins": "east,west", "readInvoices": "env:CLOUD_METER", "pauseJobs": "env:CLOUD_STOP", "resumeJobs": "env:CLOUD_RESUME"}
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPut || r.URL.Path != "/api/v1/registrations/sample" {
			t.Errorf("unexpected controller request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var registration wire.Registration
		if err := json.NewDecoder(r.Body).Decode(&registration); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !reflect.DeepEqual(registration.Inputs, values) || registration.ResourceId != "" || registration.TemplateId != "lab.jobs" {
			t.Errorf("registration inputs changed: %+v", registration)
		}
		registration.Account = "linked"
		registration.Owner = "terraform"
		registration.Version = 1
		if err := json.NewEncoder(w).Encode(registration); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	api, err := wire.New(server.URL, "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg := &managed{kind: "registration", api: api}
	var def resource.SchemaResponse
	reg.Schema(ctx, resource.SchemaRequest{}, &def)
	for _, retired := range []string{"resource_id", "control_target", "publisher_identities", "writer_inventory_until", "region"} {
		if _, ok := def.Schema.Attributes[retired]; ok {
			t.Fatalf("current schema exposes legacy argument %q", retired)
		}
	}
	typ := def.Schema.Type().TerraformType(ctx).(tftypes.Object)
	attributes := map[string]tftypes.Value{}
	for key, val := range typ.AttributeTypes {
		attributes[key] = tftypes.NewValue(val, nil)
	}
	for key, value := range map[string]string{"id": "sample", "template_id": "lab.jobs", "account_id": "linked"} {
		attributes[key] = tftypes.NewValue(tftypes.String, value)
	}
	attributes["discovery"] = tftypes.NewValue(tftypes.Bool, false)
	inputs := map[string]tftypes.Value{}
	for key, value := range values {
		inputs[key] = tftypes.NewValue(tftypes.String, value)
	}
	attributes["inputs"] = tftypes.NewValue(typ.AttributeTypes["inputs"], inputs)
	plan := tfsdk.Plan{Raw: tftypes.NewValue(typ, attributes), Schema: def.Schema}
	state := tfsdk.State{Raw: tftypes.NewValue(typ, nil), Schema: def.Schema}
	var diagnostics diag.Diagnostics
	reg.write(ctx, plan, nil, &state, &diagnostics)
	if diagnostics.HasError() || requests != 1 {
		t.Fatalf("write failed: %v, %d requests", diagnostics, requests)
	}
	var actual map[string]string
	read := state.GetAttribute(ctx, path.Root("inputs"), &actual)
	if read.HasError() || !reflect.DeepEqual(actual, values) {
		t.Fatalf("state did not preserve the input map: %v, %v", actual, read)
	}
}

func FuzzRegistrationInputRoundTrip(f *testing.F) {
	f.Add("where", `{"regions":["north","south"],"enabled":true}`)
	f.Add("credential", "env:SYNTHETIC_READ")
	f.Add("入力", "quote\" line\n null\x00 value")
	f.Add("optional", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var registration wire.Registration
		if r.Method != http.MethodPut || r.URL.Path != "/api/v1/registrations/sample" || json.NewDecoder(r.Body).Decode(&registration) != nil {
			http.Error(w, "unexpected registration request", http.StatusBadRequest)
			return
		}
		registration.Owner, registration.Version = "terraform", 1
		_ = json.NewEncoder(w).Encode(registration)
	}))
	f.Cleanup(server.Close)
	api, err := wire.New(server.URL, "synthetic")
	if err != nil {
		f.Fatal(err)
	}
	ctx := context.Background()
	reg := &managed{kind: "registration", api: api}
	var schema resource.SchemaResponse
	reg.Schema(ctx, resource.SchemaRequest{}, &schema)
	typ := schema.Schema.Type().TerraformType(ctx)
	f.Fuzz(func(t *testing.T, key, value string) {
		if key == "" || key == "account" || len(key) > 1024 || len(value) > 4096 || !utf8.ValidString(key) || !utf8.ValidString(value) {
			t.Skip()
		}
		inputs := map[string]string{"account": "synthetic-scope", key: value}
		planned := tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(typ, nil)}
		for attr, attrValue := range map[string]any{"id": "sample", "template_id": "new-vendor.dynamic-resource", "inputs": inputs, "discovery": false} {
			if diagnostics := planned.SetAttribute(ctx, path.Root(attr), attrValue); diagnostics.HasError() {
				t.Fatal(diagnostics)
			}
		}
		plan := tfsdk.Plan{Schema: planned.Schema, Raw: planned.Raw}
		state := tfsdk.State{Schema: planned.Schema, Raw: tftypes.NewValue(typ, nil)}
		var diagnostics diag.Diagnostics
		reg.write(ctx, plan, nil, &state, &diagnostics)
		if diagnostics.HasError() {
			t.Fatal(diagnostics)
		}
		var got map[string]string
		if diagnostics := state.GetAttribute(ctx, path.Root("inputs"), &got); diagnostics.HasError() || !reflect.DeepEqual(got, inputs) {
			t.Fatalf("controller round trip returned %#v, want %#v (%v)", got, inputs, diagnostics)
		}
	})
}

func TestTemplateMetadataState(t *testing.T) {
	ctx := context.Background()
	managed := &managed{kind: "template"}
	var def resource.SchemaResponse
	managed.Schema(ctx, resource.SchemaRequest{}, &def)
	typ := def.Schema.Type().TerraformType(ctx)
	state := tfsdk.State{Raw: tftypes.NewValue(typ, nil), Schema: def.Schema}
	template := wire.Template{
		Id: "lab.jobs", Owner: "terraform", CredentialMode: "remote", EvidenceKinds: []string{"recurring"},
		Inputs:  map[string]wire.RegistrationInput{"queue": {Label: "Queue name", Type: "text", Required: true}},
		Metrics: []wire.Metric{},
	}
	var diagnostics diag.Diagnostics
	managed.store(ctx, &state, &diagnostics, template, nil, true)
	var got map[string]inputDefinition
	read := state.GetAttribute(ctx, path.Root("inputs"), &got)
	if diagnostics.HasError() || read.HasError() || got["queue"].Label != "Queue name" || !got["queue"].Required {
		t.Fatalf("template input metadata not kept in state: %v, %v, %v", got, diagnostics, read)
	}
}

func TestRegistrationAccountScope(t *testing.T) {
	ctx := context.Background()
	reg := &managed{kind: "registration"}
	var def resource.SchemaResponse
	reg.Schema(ctx, resource.SchemaRequest{}, &def)
	typ := def.Schema.Type().TerraformType(ctx).(tftypes.Object)
	tests := []struct {
		name, account, linked, inputAccount string
		wantError                           bool
	}{
		{name: "standalone scope", account: "workspace"},
		{name: "linked required input", linked: "group", inputAccount: "group"},
		{name: "legacy standalone input", inputAccount: "workspace"},
		{name: "legacy linked", linked: "group"},
		{name: "different linked input", linked: "group", inputAccount: "another", wantError: true},
		{name: "different explicit scope", account: "workspace", inputAccount: "another", wantError: true},
		{name: "missing account", wantError: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			attrs := map[string]tftypes.Value{}
			for key, val := range typ.AttributeTypes {
				attrs[key] = tftypes.NewValue(val, nil)
			}
			for key, value := range map[string]string{"id": "sample", "template_id": "lab.jobs", "account": tc.account, "account_id": tc.linked} {
				if value != "" {
					attrs[key] = tftypes.NewValue(tftypes.String, value)
				}
			}
			inputs := map[string]tftypes.Value{"workspace": tftypes.NewValue(tftypes.String, "jobs")}
			if tc.inputAccount != "" {
				inputs["account"] = tftypes.NewValue(tftypes.String, tc.inputAccount)
			}
			attrs["inputs"] = tftypes.NewValue(typ.AttributeTypes["inputs"], inputs)
			config := tfsdk.Config{Raw: tftypes.NewValue(typ, attrs), Schema: def.Schema}
			var reply resource.ValidateConfigResponse
			reg.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: config}, &reply)
			if reply.Diagnostics.HasError() != tc.wantError {
				t.Fatalf("validation errors = %v, want error %v", reply.Diagnostics, tc.wantError)
			}
		})
	}
}
