package main

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	wire "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

func TestCatalogResolvesReviewedLimits(t *testing.T) {
	var d registryDefinition
	if err := json.Unmarshal([]byte(`{
		"freeLimitReview":{"source":"https://example.org/offer","limits":[
			{"id":"grant","kind":"fixed","unit":"items","period":"daily","value":12.5}
		]},
		"measurement":{"meters":[
			{"id":"reads","unit":"items","period":"daily","allowance":{"limitId":"grant"}},
			{"id":"writes","unit":"items","period":"daily","allowance":{"kind":"dynamic","limitId":"grant"}},
			{"id":"legacy","unit":"items","period":"daily","allowance":{"kind":"fixed","value":17}}
		]}
	}`), &d); err != nil {
		t.Fatal(err)
	}
	item, err := d.catalogItem()
	if err != nil {
		t.Fatal(err)
	}
	if item.Source != "https://example.org/offer" || item.Meters[0].AllowanceKind != "fixed" ||
		item.Meters[0].AllowanceExact.ValueString() != "12.5" || !item.Meters[0].Allowance.IsNull() ||
		item.Meters[1].AllowanceKind != "dynamic" || !item.Meters[1].AllowanceExact.IsNull() ||
		item.Meters[2].Allowance.ValueInt64() != 17 {
		t.Fatalf("bad catalog projection: %+v", item)
	}
	d.Measurement.Meters[0].Allowance.LimitID = "missing"
	if _, err := d.catalogItem(); err == nil {
		t.Fatal("unresolved catalog reference accepted")
	}
}

func TestProviderExecutionRemainsServiceNeutral(t *testing.T) {
	// The historical registration ID lives in the embedded migration data.
	serviceLiteral := regexp.MustCompile(`(?i)(^|[^[:alnum:]_])(aws|azure|cloudflare|gcp)\.[a-z][a-z0-9_-]*|^([a-z][a-z0-9_-]*\.[a-z][a-z0-9_-]*|aws|azure|cloudflare|gcp)$`)
	fset := token.NewFileSet()
	for _, pattern := range []string{"*.go", "client/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("cannot scan production sources matching %q: %v", pattern, err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(node ast.Node) bool {
				switch expr := node.(type) {
				case *ast.BasicLit:
					if value := stringLiteral(expr); value == "monitorCredential" || value == "controlCredential" || value == "billingReader" || value == "accessManager" {
						t.Errorf("%s contains a compiled credential name", fset.Position(expr.Pos()))
					}
					if value := stringLiteral(expr); serviceLiteral.MatchString(value) {
						t.Errorf("%s contains a compiled cloud or service literal %q", fset.Position(expr.Pos()), value)
					}
				case *ast.BinaryExpr:
					if expr.Op != token.EQL && expr.Op != token.NEQ {
						break
					}
					if serviceIdentity(expr.X) && stringLiteral(expr.Y) != "" || serviceIdentity(expr.Y) && stringLiteral(expr.X) != "" {
						t.Errorf("%s compares a service identity to a fixed value", fset.Position(expr.Pos()))
					}
				case *ast.SwitchStmt:
					if serviceIdentity(expr.Tag) {
						t.Errorf("%s switches on service identity", fset.Position(expr.Pos()))
					}
				}
				return true
			})
		}
	}
}

func stringLiteral(expr ast.Expr) string {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		value, _ := strconv.Unquote(lit.Value)
		return value
	}
	return ""
}

func serviceIdentity(expr ast.Expr) bool {
	var name string
	switch expr := expr.(type) {
	case *ast.Ident:
		name = expr.Name
	case *ast.SelectorExpr:
		name = expr.Sel.Name
	}
	switch strings.ToLower(name) {
	case "provider", "cloudprovider", "templateid", "serviceid":
		return true
	}
	return false
}

// Registry projection must treat arbitrary user services and installed seeds alike.
func TestCatalogReadsGenericRegistryDefinitions(t *testing.T) {
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer synthetic" || r.Header.Get("X-RM-Owner") != "terraform" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", 400)
			return
		}
		switch r.URL.Path {
		case "/api/v1/services":
			_, _ = w.Write([]byte(`{"services":[{"id":"fixture.user-defined","name":"User service","provider":"fixture","owner":"terraform","version":4},{"id":"other.service","name":"Other service","provider":"other","owner":"app","version":1}]}`))
		case "/api/v1/services/fixture.user-defined":
			_, _ = w.Write([]byte(`{"id":"fixture.user-defined","owner":"terraform","version":4,"credentialBindings":{"takeReadings":"monitor","denyNew":"control","audit":"explicit"},"definition":{"id":"fixture.user-defined","name":"User service","provider":"fixture","inputs":{"takeReadings":{"type":"credential-ref"},"denyNew":{"type":"credential-ref"},"audit":{"type":"credential-ref"},"workspace":{"type":"text","required":true,"description":"Workspace slug","pattern":"^[a-z]+$","allowedValues":["east"]}},"eligibility":{"source":"https://fixture.example/terms","terms":"Synthetic allowance"},"measurement":{"meters":[{"id":"writes","label":"Writes","unit":"requests","period":"monthly","allowance":{"kind":"fixed","value":120}},{"id":"dynamic","unit":"bytes","period":"monthly","allowance":{"kind":"response","field":"grant"}}]},"execution":{"usage":"measured","action":"alert-only"},"providerMetadata":{"futureKey":true}}}`))
		case "/api/v1/services/other.service":
			_, _ = w.Write([]byte(`{"id":"other.service","owner":"app","version":1,"definition":{"id":"other.service","name":"Other service","provider":"other","measurement":{"meters":[]},"inputs":{},"execution":{"usage":"eligibility","action":"alert-only"}}}`))
		default:
			t.Errorf("catalog used a legacy or unexpected endpoint %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	api, err := wire.New(server.URL, "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	lookup := &catalogLookup{lookup{managed{api: api}}}
	var schema datasource.SchemaResponse
	lookup.Schema(context.Background(), datasource.SchemaRequest{}, &schema)
	config := datasourceConfig(t, schema, map[string]string{"cloud_provider": "FIXTURE"})
	reply := datasource.ReadResponse{State: tfsdk.State{Schema: schema.Schema}}
	lookup.Read(context.Background(), datasource.ReadRequest{Config: config}, &reply)
	if reply.Diagnostics.HasError() {
		t.Fatal(reply.Diagnostics)
	}
	var got catalogState
	if diags := reply.State.Get(context.Background(), &got); diags.HasError() {
		t.Fatal(diags)
	}
	if len(got.Services) != 1 {
		t.Fatalf("provider filter: %+v", got.Services)
	}
	service := got.Services[0]
	for key, expected := range map[string]string{"takeReadings": "monitor", "denyNew": "control", "audit": "explicit", "workspace": ""} {
		payload, err := json.Marshal(service.Inputs[key])
		var metadata map[string]any
		if err != nil || json.Unmarshal(payload, &metadata) != nil || metadata["accountBinding"] != expected {
			t.Errorf("%s missing credential binding %s", key, expected)
		}
	}
	input := service.Inputs["workspace"]
	if service.ID != "fixture.user-defined" || service.Name != "User service" || input.Type != "text" || !input.Required ||
		input.Description != "Workspace slug" || input.Pattern != "^[a-z]+$" || !reflect.DeepEqual(input.AllowedValues, []string{"east"}) {
		t.Fatalf("generic definition metadata lost: %+v", service)
	}
	if len(service.Meters) != 2 || service.Meters[0].ID != "writes" || service.Meters[0].Allowance.ValueInt64() != 120 || !service.Meters[1].Allowance.IsNull() {
		t.Fatalf("generic meters lost or invented: %+v", service.Meters)
	}
	if len(requests) < 2 || requests[0] != "GET /api/v1/services" {
		t.Fatalf("registry path: %v", requests)
	}
}

func TestRegistrationStatusUsesExactScopedEndpoint(t *testing.T) {
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/status/fractional" || r.Header.Get("Authorization") != "Bearer synthetic" || r.Header.Get("X-RM-Owner") != "terraform" {
			t.Errorf("unexpected status request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"id":"fractional","templateId":"fixture.user-defined","availability":"monitor","scope":"fixture:workspace","mode":"dry-run","eligibility":"confirmed","protection":"dry-run","evidence":"source-measurement","period":"2026-12","usagePercent":"1/3","forecastPercent":"9007199254740993","cutoffPercent":75,"evidenceAt":123,"nextCheck":124,"holds":[],"warnings":[],"meters":[{"id":"writes","label":"Writes","unit":"requests","used":"1/3","allowance":"0.5","remaining":"1/6","forecast":"9007199254740993","committed":"0","measuredAt":123}]}`))
	}))
	defer server.Close()
	api, err := wire.New(server.URL, "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	lookup := &statusLookup{lookup{managed{api: api}}}
	var schema datasource.SchemaResponse
	lookup.Schema(context.Background(), datasource.SchemaRequest{}, &schema)
	config := datasourceConfig(t, schema, map[string]string{"id": "fractional"})
	reply := datasource.ReadResponse{State: tfsdk.State{Schema: schema.Schema}}
	lookup.Read(context.Background(), datasource.ReadRequest{Config: config}, &reply)
	if reply.Diagnostics.HasError() {
		t.Fatal(reply.Diagnostics)
	}
	for attr, want := range map[string]string{"usage_percent_exact": "1/3", "forecast_percent_exact": "9007199254740993"} {
		var got string
		if diags := reply.State.GetAttribute(context.Background(), path.Root(attr), &got); diags.HasError() || got != want {
			t.Fatalf("%s = %q, want %q (%v)", attr, got, want, diags)
		}
	}
	var meters []map[string]tftypes.Value
	var attributes map[string]tftypes.Value
	if err = reply.State.Raw.As(&attributes); err != nil {
		t.Fatal(err)
	}
	var list []tftypes.Value
	if err = attributes["meters"].As(&list); err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		var row map[string]tftypes.Value
		if err = item.As(&row); err != nil {
			t.Fatal(err)
		}
		meters = append(meters, row)
	}
	if len(meters) != 1 {
		t.Fatal(meters)
	}
	for attr, want := range map[string]string{"used_exact": "1/3", "allowance_exact": "0.5", "remaining_exact": "1/6", "forecast_exact": "9007199254740993", "committed_exact": "0"} {
		var got string
		if err = meters[0][attr].As(&got); err != nil || got != want {
			t.Fatalf("meter %s = %q, want %q (%v)", attr, got, want, err)
		}
	}
	for _, attr := range []string{"used", "allowance", "remaining"} {
		if !meters[0][attr].IsNull() {
			t.Fatalf("fractional meter %s has a rounded value", attr)
		}
	}
	if !reflect.DeepEqual(requests, []string{"GET /api/v1/status/fractional"}) {
		t.Fatal(requests)
	}
	if strings.Contains(reply.State.Raw.String(), "sensitive-") {
		t.Fatal("private metadata in status state")
	}
}

func datasourceConfig(t *testing.T, schema datasource.SchemaResponse, configured map[string]string) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	typ := schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, attr := range typ.AttributeTypes {
		values[name] = tftypes.NewValue(attr, nil)
	}
	for name, value := range configured {
		values[name] = tftypes.NewValue(tftypes.String, value)
	}
	return tfsdk.Config{Raw: tftypes.NewValue(typ, values), Schema: schema.Schema}
}
