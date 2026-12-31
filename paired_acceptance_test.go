//go:build paired_acceptance

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	wire "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

func TestPairedTerraformProtocol(t *testing.T) {
	reply := startPairedController(t)
	var token wire.Secret
	reply(http.MethodPost, "tokens", wire.Issue{User: wire.User{Id: "terraform", Role: "admin", Scope: "global"}, Days: 1, Terraform: true}, &token, 200)
	ctx := context.Background()
	server := providerserver.NewProtocol6(&rmProvider{})()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	checkProtocol(t, err, schemas.Diagnostics, "")
	t.Setenv("RM_FINOPS_CONTROLLER_API_TOKEN", token.Token)
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: pairedJSON(t, map[string]any{})})
	checkProtocol(t, err, configured.Diagnostics, "")
	api, err := wire.New(os.Getenv("RM_FINOPS_CONTROLLER_URL"), token.Token)
	if err != nil {
		t.Fatal(err)
	}

	apply := func(kind string, before, plan *tfprotov6.DynamicValue, wantError string) *tfprotov6.DynamicValue {
		t.Helper()
		out, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
			TypeName: kind, PriorState: before, PlannedState: plan, Config: plan,
		})
		checkProtocol(t, err, out.Diagnostics, wantError)
		return out.NewState
	}
	read := func(kind string, state *tfprotov6.DynamicValue, wantError string) *tfprotov6.DynamicValue {
		t.Helper()
		out, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: state})
		checkProtocol(t, err, out.Diagnostics, wantError)
		return out.NewState
	}
	importObject := func(kind, id string) *tfprotov6.DynamicValue {
		t.Helper()
		out, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: kind, ID: id})
		checkProtocol(t, err, out.Diagnostics, "")
		if len(out.ImportedResources) != 1 {
			t.Fatalf("import %s returned %d objects", id, len(out.ImportedResources))
		}
		return read(kind, out.ImportedResources[0].State, "")
	}
	dataSource := func(kind string, config map[string]any) map[string]tftypes.Value {
		t.Helper()
		out, err := server.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{TypeName: kind, Config: pairedJSON(t, config)})
		checkProtocol(t, err, out.Diagnostics, "")
		return pairedAttributes(t, out.State, schemas.DataSourceSchemas[kind])
	}

	const serviceKind, regKind, accountKind, policyKind = "rmfinops_service", "rmfinops_registration", "rmfinops_account", "rmfinops_policy"
	null := pairedJSON(t, nil)
	definition, err := os.ReadFile("examples/local/service.json")
	if err != nil {
		t.Fatal(err)
	}
	// Swap familiar names: permissions must follow the operations, not the labels.
	definition = []byte(strings.NewReplacer("monitorCredential", "controlCredential", "controlCredential", "monitorCredential").Replace(string(definition)))
	var serviceDef map[string]any
	if err := json.Unmarshal(definition, &serviceDef); err != nil {
		t.Fatal(err)
	}
	if _, embedded := serviceDef["usagePolicy"]; embedded {
		t.Fatal("the Terraform example must inherit the controller usage policy")
	}
	eligibility := serviceDef["eligibility"].(map[string]any)
	guards := eligibility["guards"].(map[string]any)
	if _, duplicate := eligibility["conditions"]; duplicate || len(guards["accept"].(map[string]any)) == 0 {
		t.Fatal("the example must declare eligibility.guards.accept without eligibility.conditions")
	}
	if _, duplicate := guards["failure"]; duplicate {
		t.Fatal("the example must inherit the controller's eligibility failure policy")
	}
	if _, duplicate := guards["accept"].(map[string]any)["scope"]; duplicate {
		t.Fatal("the example must inherit the controller's scope check")
	}
	note := serviceDef["onIncompleteEvidence"].(map[string]any)
	if len(note) != 2 || note["reason"] == nil || note["requiredEvidence"] == nil {
		t.Fatal("the example must describe the evidence gap without declaring controller behavior")
	}
	if _, embedded := serviceDef["execution"].(map[string]any)["onUnknown"]; embedded {
		t.Fatal("the example must inherit the controller's unknown-usage behavior")
	}
	limit := serviceDef["freeLimitReview"].(map[string]any)["limits"].([]any)[0].(map[string]any)
	meter := serviceDef["measurement"].(map[string]any)["meters"].([]any)[0].(map[string]any)
	allowance := meter["allowance"].(map[string]any)
	if _, duplicate := limit["source"]; duplicate || len(allowance) != 1 || allowance["limitId"] != limit["id"] {
		t.Fatal("the example must inherit the review source and reference its limit by ID")
	}
	id := serviceDef["id"].(string)
	definitionPlan := func(def map[string]any) *tfprotov6.DynamicValue {
		return pairedJSON(t, map[string]any{"id": id, "definition_json": string(pairedJSON(t, def).JSON)})
	}
	var current wire.Service
	verifyService := func(wantVersion int64) {
		t.Helper()
		reply(http.MethodGet, "services/"+id, nil, &current, 200)
		if current.Owner != "terraform" || current.Version != wantVersion || !sameServiceDefinition(string(current.SourceDefinition), string(pairedJSON(t, serviceDef).JSON)) {
			t.Fatalf("unexpected registry state: owner %s, version %d", current.Owner, current.Version)
		}
	}
	managedService := apply(serviceKind, null, definitionPlan(serviceDef), "")
	verifyService(1)
	checkEffectiveExample(t, current.Definition)
	name := serviceDef["name"].(string)
	serviceDef["name"] = name + " revised"
	managedService = apply(serviceKind, managedService, definitionPlan(serviceDef), "")
	verifyService(2)
	serviceDef["name"] = name
	managedService = apply(serviceKind, managedService, definitionPlan(serviceDef), "")
	verifyService(3)
	managedService = importObject(serviceKind, id)

	catalog := dataSource("rmfinops_catalog", map[string]any{})
	var rows []tftypes.Value
	if err := catalog["services"].As(&rows); err != nil || len(rows) != 344 {
		t.Fatalf("catalog: %d services, %v", len(rows), err)
	}
	found := false
	for _, row := range rows {
		var fields map[string]tftypes.Value
		if err := row.As(&fields); err != nil {
			t.Fatal(err)
		}
		var rowID string
		if err := fields["id"].As(&rowID); err != nil {
			t.Fatal(err)
		}
		// Compare every catalog entry to the controller's computed policy.
		service, err := api.GetService(ctx, rowID)
		if err != nil {
			t.Fatal(err)
		}
		var policy struct {
			Usage, Action, Outcome string
			Recovery               struct{ Restore string }
		}
		if err := json.Unmarshal(service.EffectiveExecution, &policy); err != nil {
			t.Fatalf("%s: %v", rowID, err)
		}
		for name, want := range map[string]string{"usage": policy.Usage, "action": policy.Action, "decision": policy.Outcome, "recovery": policy.Recovery.Restore} {
			var got string
			if err := fields[name].As(&got); err != nil || want == "" || got != want {
				t.Fatalf("%s: %s = %q, controller returned %q (%v)", rowID, name, got, want, err)
			}
		}
		if rowID == id {
			var inputs map[string]tftypes.Value
			if err := fields["inputs"].As(&inputs); err != nil || len(inputs) != 3 {
				t.Fatalf("custom input metadata: %v, %v", inputs, err)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("Terraform catalog has no user-defined service")
	}
	t.Log("Registry catalog has all 343 seeds and the versioned custom service")

	offerUntil := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	const readRef, writeRef = "env:CLOUD_DEMO_READ", "env:CLOUD_DEMO_WRITE"
	account := apply(accountKind, null, pairedJSON(t, map[string]any{
		"id": "sandbox", "cloud_provider": "cloudflare", "project": "demo", "label": "Lab",
	}), "")
	seed := apply(regKind, null, pairedJSON(t, map[string]any{
		"id": "seed", "template_id": "cloudflare.queues", "account_id": "sandbox", "label": "Queue usage",
		"eligibility_until": offerUntil, "offer_kind": "recurring", "offer_evidence": "https://developers.cloudflare.com/queues/platform/pricing/",
		"inputs": map[string]string{"account": "sandbox"}, "discovery": false,
	}), "")
	policy := apply(policyKind, null, pairedJSON(t, map[string]any{
		"id": "global", "mode": "enforce", "limit_percent": 75, "fail_closed": true, "manual_recovery": false, "require_full_coverage": false,
	}), "")
	inputs := map[string]string{"workspace": "workspace", "controlCredential": readRef, "monitorCredential": writeRef}
	enrollment := map[string]any{
		"id": "custom", "template_id": id, "account": "workspace-account", "restriction_target": "workspace", "label": "Workspace writes",
		"eligibility_until": offerUntil, "offer_kind": "recurring", "offer_evidence": "https://fixture.example/free-plan",
		"inputs": inputs, "discovery": false,
	}
	draft := wire.Registration{
		Id: "custom", TemplateId: id, Account: "workspace-account", ControlTarget: "workspace", Label: "Workspace writes",
		EligibilityUntil: offerUntil, OfferKind: "recurring", OfferEvidence: "https://fixture.example/free-plan", Inputs: inputs,
	}
	preview, err := api.PreviewRegistration(ctx, draft)
	if err != nil || preview.Fingerprint == "" {
		t.Fatalf("Terraform could not preview the enrollment binding: %v", err)
	}
	reply(http.MethodGet, "status/custom", nil, nil, 404)
	custom := apply(regKind, null, pairedJSON(t, enrollment), "")
	var saved wire.Registration
	reply(http.MethodGet, "registrations/seed", nil, &saved, 200)
	if saved.Owner != "terraform" || saved.AccountId != "sandbox" || saved.MonitorRef != readRef || len(saved.Inputs) != 1 {
		t.Fatalf("linked seed not enrolled: %+v", saved)
	}
	reply(http.MethodGet, "registrations/custom", nil, &saved, 200)
	if saved.Owner != "terraform" || saved.ControlTarget != "workspace" || saved.MonitorRef != readRef || saved.ControlRef != writeRef {
		t.Fatalf("generic custom enrollment not retained: %+v", saved)
	}
	var applied wire.RegistrationReview
	reply(http.MethodGet, "registration-evidence/custom", nil, &applied, 200)
	if applied.Fingerprint != preview.Fingerprint {
		t.Fatal("Terraform preview and applied registration refer to different capture bindings")
	}
	if _, err := api.ControlOptions(ctx, "custom"); err == nil || !strings.Contains(err.Error(), "(403)") {
		t.Fatalf("Terraform could access control authorization: %v", err)
	}

	simulate := func(used int64, problem string) {
		t.Helper()
		reply(http.MethodPost, "simulate", wire.Sample{
			RegistrationId: "custom", Problem: problem, Readings: []wire.Reading{{Id: "writes", Used: used}},
		}, nil, 200)
	}
	simulate(1, "")
	statusConfig := map[string]any{"id": "custom"}
	report := dataSource("rmfinops_registration_status", statusConfig)
	var percent string
	if err := report["usage_percent_exact"].As(&percent); err != nil || percent != "5/6" || !report["usage_percent"].IsNull() {
		t.Fatalf("usage status lost its exact fraction: %q, %v", percent, err)
	}
	var status wire.RegistrationStatus
	reply(http.MethodGet, "status/custom", nil, &status, 200)
	if status.UsagePercent != percent || len(status.Meters) != 1 || status.Meters[0].Allowance != "120" || status.Meters[0].Used != "1" {
		t.Fatalf("exact status differs from simulated usage: %+v", status)
	}

	action := func(command string) {
		t.Helper()
		body := wire.Action{Ids: []string{"custom"}, Command: command}
		var preview wire.Preview
		reply(http.MethodPost, "preview", body, &preview, 200)
		body.Confirm = preview.Confirmation
		var result wire.Result
		reply(http.MethodPost, "actions", body, &result, 200)
		if !result.Ok {
			t.Fatalf("simulated %s did not apply: %+v", command, result)
		}
	}
	action("suspend")
	enrollment["label"] = "Workspace traffic"
	apply(regKind, custom, pairedJSON(t, enrollment), "(409)")
	apply(regKind, custom, null, "(409)")
	custom = importObject(regKind, "custom")
	report = dataSource("rmfinops_registration_status", statusConfig)
	var blocked bool
	var holds []tftypes.Value
	if err := report["blocked"].As(&blocked); err != nil || !blocked {
		t.Fatalf("controller hold not reflected in Terraform state: %v", err)
	}
	if err := report["holds"].As(&holds); err != nil || !slices.ContainsFunc(holds, func(value tftypes.Value) bool {
		var hold string
		return value.As(&hold) == nil && hold == "manual"
	}) {
		t.Fatalf("manual hold not reflected in Terraform state: %v", err)
	}
	reply(http.MethodPost, "ownership", wire.Change{Kind: "registrations", Id: "custom", Owner: "app"}, nil, 200)
	read(regKind, custom, "Ownership conflict")
	reply(http.MethodPost, "ownership", wire.Change{Kind: "registrations", Id: "custom", Owner: "terraform"}, nil, 200)
	custom = read(regKind, custom, "")
	simulate(0, "reset")
	action("activate")
	custom = apply(regKind, custom, pairedJSON(t, enrollment), "")
	reply(http.MethodGet, "registrations/custom", nil, &saved, 200)
	if saved.Label != "Workspace traffic" {
		t.Fatal("Terraform did not update registration after the hold was released")
	}
	apply(regKind, custom, null, "")
	apply(regKind, seed, null, "")
	apply(accountKind, account, null, "")
	apply(policyKind, policy, null, "")
	apply(serviceKind, managedService, null, "")
	reply(http.MethodGet, "services/"+id, nil, nil, 404)
	reply(http.MethodGet, "status/custom", nil, nil, 404)
	t.Log("Exact status, hold, ownership transfer, import and teardown passed against the demo controller")
}

func pairedJSON(t *testing.T, value any) *tfprotov6.DynamicValue {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return &tfprotov6.DynamicValue{JSON: raw}
}

func pairedAttributes(t *testing.T, raw *tfprotov6.DynamicValue, schema *tfprotov6.Schema) map[string]tftypes.Value {
	t.Helper()
	value, err := raw.Unmarshal(schema.ValueType())
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]tftypes.Value
	if err := value.As(&result); err != nil {
		t.Fatal(err)
	}
	return result
}

func checkProtocol(t *testing.T, err error, diagnostics []*tfprotov6.Diagnostic, wantError string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var errors []string
	for _, d := range diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			errors = append(errors, d.Summary+": "+d.Detail)
		}
	}
	if wantError == "" && len(errors) != 0 || wantError != "" && !strings.Contains(strings.Join(errors, "\n"), wantError) {
		t.Fatalf("protocol errors %v, expected %q", errors, wantError)
	}
}

func startPairedController(t *testing.T) func(string, string, any, any, int) {
	t.Helper()
	binary := os.Getenv("CONTROLLER_BIN")
	if binary == "" || !filepath.IsAbs(binary) {
		t.Fatal("CONTROLLER_BIN must point to a local controller executable")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := listener.Addr().String()
	listener.Close()
	origin := "http://" + endpoint
	dir := t.TempDir()
	log, err := os.Create(filepath.Join(dir, "controller.log"))
	if err != nil {
		t.Fatal(err)
	}
	proc := exec.Command(binary, "demo")
	proc.Dir = dir
	proc.Env = []string{"RM_BIND=" + endpoint, "RM_ORIGIN=" + origin}
	proc.Stdout, proc.Stderr = log, log
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = proc.Process.Kill()
		_ = proc.Wait()
		log.Close()
		if t.Failed() {
			output, _ := os.ReadFile(log.Name())
			t.Log(string(output))
		}
	})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	httpClient := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	deadline := time.Now().Add(20 * time.Second)
	for {
		response, err := httpClient.Get(origin + "/api/v1/session")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == 200 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("controller failed to start: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	csrf := ""
	reply := func(method, path string, input, output any, status int) {
		t.Helper()
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(method, origin+"/api/v1/"+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		response, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != status {
			body, _ := io.ReadAll(response.Body)
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.StatusCode, status, body)
		}
		if output != nil {
			if err := json.NewDecoder(response.Body).Decode(output); err != nil {
				t.Fatal(err)
			}
		}
	}
	code, err := os.ReadFile(filepath.Join(dir, "controller.db.setup"))
	if err != nil {
		t.Fatal(err)
	}
	var identity wire.Identity
	reply(http.MethodPost, "setup", wire.Login{Id: "tester", Password: "demo-test-password", Code: strings.TrimSpace(string(code))}, &identity, 200)
	csrf = identity.Csrf
	t.Setenv("RM_FINOPS_CONTROLLER_URL", origin)
	return reply
}
