package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestUpgradeTemplateBeforeInputMetadata(t *testing.T) {
	m := &managed{kind: "template"}
	metrics := []metric{{ID: "events", Label: "Events", Unit: "requests", Query: "usage.count", Allowance: 100}}
	original := map[string]any{
		"id": "lab.events", "owner": "terraform", "revision": int64(7), "name": "Custom events",
		"cloud_provider": "lab", "service": "events", "connector": "rest", "scope": "account",
		"period": "monthly", "auth": "bearer", "expires": "2027-03-26",
		"read_path": "/usage/{account}", "observed_path": "at", "metrics": metrics,
	}
	state := upgradeFixture(t, m, 0, original)
	check := map[string]any{
		"id": "lab.events", "owner": "terraform", "revision": int64(7), "name": "Custom events",
		"read_path": "/usage/{account}", "observed_path": "at", "metrics": metrics,
		"inputs": map[string]inputDefinition{}, "evidence_kinds": []string{},
	}
	for key, expected := range check {
		assertMigratedAttribute(t, state, key, expected)
	}
}

func TestUpgradeRegistrationUsesHistoricalTemplate(t *testing.T) {
	m := &managed{kind: "registration"}
	state := upgradeFixture(t, m, 0, map[string]any{
		"id": "held", "account": "payer", "project": "team", "bucket": "events",
		"token_id": "writer", "monitor_ref": "env:MONITOR", "control_ref": "env:CONTROL",
	})
	assertMigratedAttribute(t, state, "template_id", legacyRegistration.ID)
	assertMigratedAttribute(t, state, "cloud_provider", legacyRegistration.Provider)
	assertMigratedAttribute(t, state, "service", legacyRegistration.Service)
	assertMigratedAttribute(t, state, "monitor_ref", "env:MONITOR")
	assertMigratedAttribute(t, state, "control_ref", "env:CONTROL")
	assertMigratedAttribute(t, state, "inputs", map[string]string{
		"account": "payer", "project": "team", "resourceId": "events", "controlTarget": "writer",
	})
}

func TestUpgradeRegistrationPreservesExistingInputMap(t *testing.T) {
	m := &managed{kind: "registration"}
	inputs := map[string]string{"account": "workspace", "optional": "value"}
	state := upgradeFixture(t, m, 2, map[string]any{
		"id": "active", "template_id": "workspace.events", "owner": "terraform",
		"revision": int64(4), "inputs": inputs, "monitor_ref": "env:CLOUD_READ",
	})
	assertMigratedAttribute(t, state, "template_id", "workspace.events")
	assertMigratedAttribute(t, state, "revision", int64(4))
	assertMigratedAttribute(t, state, "inputs", inputs)
	assertMigratedAttribute(t, state, "monitor_ref", "env:CLOUD_READ")
}

func upgradeFixture(t *testing.T, m *managed, version int64, initial map[string]any) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	upgrade, ok := m.UpgradeState(ctx)[version]
	if !ok {
		t.Fatalf("no state upgrader for %s version %d", m.kind, version)
	}
	oldType := upgrade.PriorSchema.Type().TerraformType(ctx)
	before := tfsdk.State{Schema: *upgrade.PriorSchema, Raw: tftypes.NewValue(oldType, nil)}
	for key, value := range initial {
		if diagnostics := before.SetAttribute(ctx, path.Root(key), value); diagnostics.HasError() {
			t.Fatalf("cannot set old %s: %v", key, diagnostics)
		}
	}
	var schema resource.SchemaResponse
	m.Schema(ctx, resource.SchemaRequest{}, &schema)
	if schema.Schema.Version <= version {
		t.Fatalf("new schema version %d does not exceed %d", schema.Schema.Version, version)
	}
	reply := resource.UpgradeStateResponse{State: tfsdk.State{Schema: schema.Schema}}
	upgrade.StateUpgrader(ctx, resource.UpgradeStateRequest{State: &before}, &reply)
	if reply.Diagnostics.HasError() {
		t.Fatal(reply.Diagnostics)
	}
	return reply.State
}

func assertMigratedAttribute(t *testing.T, state tfsdk.State, key string, expected any) {
	t.Helper()
	actual := reflect.New(reflect.TypeOf(expected)).Interface()
	diagnostics := state.GetAttribute(context.Background(), path.Root(key), actual)
	if diagnostics.HasError() || !reflect.DeepEqual(reflect.ValueOf(actual).Elem().Interface(), expected) {
		t.Fatalf("%s: got %v, want %v (%v)", key, actual, expected, diagnostics)
	}
}
