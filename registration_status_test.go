package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	wire "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

func TestRegistrationStatusUsesOnlyScopedStatus(t *testing.T) {
	response := `{"id":"work","templateId":"test","availability":"control","scope":"azure:fixture:lab:worker:work","mode":"enforce","cutoffPercent":75,"usagePercent":"42","blocked":true,"verified":true,"eligibility":"confirmed","holds":["Manual suspension"],"warnings":[],"protection":"verified-restriction","evidence":"retrieval-only","evidenceAt":41,"period":"2026-12","meters":[{"id":"op","used":"42","allowance":"100","remaining":"58","forecast":"50","committed":"0"}],"monitorRef":"sensitive-ref","bindingFingerprint":"sensitive-fingerprint"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/status/another-scope" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/status/work" || r.Header.Get("Authorization") != "Bearer synthetic" ||
			r.Header.Get("X-RM-Owner") != "terraform" {
			t.Errorf("Unexpected controller request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, err := w.Write([]byte(response)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	api, err := wire.New(server.URL, "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	lookup := &statusLookup{lookup{managed{api: api}}}
	var def datasource.SchemaResponse
	lookup.Schema(ctx, datasource.SchemaRequest{}, &def)
	valueType := def.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for attr, attrType := range valueType.AttributeTypes {
		values[attr] = tftypes.NewValue(attrType, nil)
	}
	values["id"] = tftypes.NewValue(tftypes.String, "work")
	config := tfsdk.Config{Raw: tftypes.NewValue(valueType, values), Schema: def.Schema}
	reply := datasource.ReadResponse{State: tfsdk.State{Schema: def.Schema}}
	lookup.Read(ctx, datasource.ReadRequest{Config: config}, &reply)
	var got registrationStatus
	diags := reply.State.Get(ctx, &got)
	if reply.Diagnostics.HasError() || diags.HasError() {
		t.Fatalf("read failed: %v %v", reply.Diagnostics, diags)
	}
	if got.Evidence != "retrieval-only" || got.Protection != "verified-restriction" || !slices.Equal(got.Holds, []string{"Manual suspension"}) ||
		len(got.Meters) != 1 || got.Meters[0].Remaining.IsNull() || got.Meters[0].Remaining.ValueInt64() != 58 || !got.Meters[0].MeasuredAt.IsNull() {
		t.Fatal(got)
	}
	if strings.Contains(reply.State.Raw.String(), "sensitive-") {
		t.Fatal("Credential metadata or approval fingerprints appeared in status state")
	}
	response = `{"id":"work","templateId":"test","availability":"eligibility-only","holds":[],"warnings":[],"meters":[]}`
	reply = datasource.ReadResponse{State: tfsdk.State{Schema: def.Schema}}
	lookup.Read(ctx, datasource.ReadRequest{Config: config}, &reply)
	diags = reply.State.Get(ctx, &got)
	if reply.Diagnostics.HasError() || diags.HasError() || !got.UsagePercent.IsNull() || !got.CutoffPercent.IsNull() || !got.ForecastPercent.IsNull() || len(got.Meters) != 0 {
		t.Fatal("Eligibility-only feature emitted usage metrics", got)
	}
	values["id"] = tftypes.NewValue(tftypes.String, "another-scope")
	config.Raw = tftypes.NewValue(valueType, values)
	reply = datasource.ReadResponse{State: tfsdk.State{Schema: def.Schema}}
	lookup.Read(ctx, datasource.ReadRequest{Config: config}, &reply)
	if !reply.Diagnostics.HasError() {
		t.Fatal("Returned an out-of-scope registration")
	}
}
