package main

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	c "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

func TestUpgradeRegistrationV3KeepsExplicitTarget(t *testing.T) {
	m := &managed{kind: "registration"}
	state := upgradeFixture(t, m, 3, map[string]any{
		"id": "unchanged", "owner": "terraform", "revision": int64(9), "account": "tenant",
		"template_id": "custom", "restriction_target": "writer", "discovery": false,
		"inputs": map[string]string{"scope": "team"},
	})
	for name, want := range map[string]any{"owner": "terraform", "revision": int64(9), "account": "tenant", "restriction_target": "writer", "discovery": false, "inputs": map[string]string{"scope": "team"}} {
		assertMigratedAttribute(t, state, name, want)
	}
	var monitor types.String
	if d := state.GetAttribute(context.Background(), path.Root("monitor_ref"), &monitor); d.HasError() || !monitor.IsNull() {
		t.Fatalf("migration changed an unset reference: %v %v", monitor, d)
	}
	var inventory types.Object
	if d := state.GetAttribute(context.Background(), path.Root("inventory"), &inventory); d.HasError() || !inventory.IsNull() {
		t.Fatalf("migration changed discovery scope: %v %v", inventory, d)
	}
}

func TestInventoryValidation(t *testing.T) {
	ctx := context.Background()
	m := &managed{kind: "registration"}
	var schema resource.SchemaResponse
	m.Schema(ctx, resource.SchemaRequest{}, &schema)
	typ := schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
	inv, ok := typ.AttributeTypes["inventory"].(tftypes.Object)
	if !ok {
		t.Fatal("missing nested inventory")
	}
	for _, tc := range []struct {
		name  string
		attrs map[string]any
		valid bool
	}{
		{"minimal", nil, true},
		{"explicit exclusions", map[string]any{"exceptions": []string{"a", "group/b"}}, true},
		{"paged", map[string]any{"pagination": "cursor", "next": "paging.id", "parameter": "after"}, true},
		{"next link", map[string]any{"pagination": "next-link", "next": "next"}, true},
		{"monitor only", map[string]any{"protect_all": false}, true},
		{"unknown interpolation", map[string]any{"url": tftypes.UnknownValue}, true},
		{"requires https", map[string]any{"url": "http://unit.invalid/list"}, false},
		{"userinfo", map[string]any{"url": "https://user:pass@unit.invalid/list"}, false},
		{"missing cursor", map[string]any{"pagination": "cursor"}, false},
		{"ambiguous cursor", map[string]any{"pagination": "cursor", "parameter": "key", "next": "after", "url": "https://unit.invalid/list?key=old"}, false},
		{"paging without mode", map[string]any{"next": "link"}, false},
		{"unsupported pagination", map[string]any{"pagination": "pages"}, false},
		{"empty selector", map[string]any{"rows": ""}, false},
		{"invalid path", map[string]any{"key": "../key"}, false},
		{"wildcard", map[string]any{"exceptions": []string{"*"}}, false},
		{"duplicate", map[string]any{"exceptions": []string{"foo", "foo"}}, false},
		{"empty target", map[string]any{"exceptions": []string{""}}, false},
		{"reserved ID", map[string]any{"exceptions": []string{"@inventory"}}, false},
		{"no placeholder", map[string]any{"resource_pattern": "fixed"}, false},
		{"region without source", map[string]any{"url": "https://unit.invalid/{region}"}, false},
		{"incomplete region", map[string]any{"location_key": "id"}, false},
		{"valid region", map[string]any{"url": "https://{region}.unit.invalid/list", "location_url": "https://unit.invalid/regions", "location_method": "GET", "locations": "items", "location_key": "id", "exceptions": []string{"eu|record"}, "resource_pattern": "{region}/{target}"}, true},
		{"unqualified ID", map[string]any{"url": "https://{region}.unit.invalid/list", "location_url": "https://unit.invalid/regions", "location_method": "GET", "locations": "items", "location_key": "id", "exceptions": []string{"record"}}, false},
		{"deferred URL with conflicting discovery", map[string]any{"url": tftypes.UnknownValue, "discovery": true}, false},
		{"deferred exceptions with explicit target", map[string]any{"exceptions": tftypes.UnknownValue, "restriction_target": "writer"}, false},
		{"unknown exception", map[string]any{"exceptions": []tftypes.Value{tftypes.NewValue(tftypes.String, tftypes.UnknownValue)}}, true},
		{"null exception", map[string]any{"exceptions": []tftypes.Value{tftypes.NewValue(tftypes.String, nil)}}, false},
		{"empty location status filter", map[string]any{"url": "https://{region}.unit.invalid/list", "location_url": "https://unit.invalid/regions", "location_method": "GET", "locations": "items", "location_key": "id", "location_status": "status"}, false},
		{"path location", map[string]any{"url": "https://unit.invalid/{region}/list", "location_url": "https://unit.invalid/regions", "location_method": "GET", "locations": "items", "location_key": "id", "exceptions": []string{"zone.Name|record"}}, true},
		{"DNS location injection", map[string]any{"url": "https://{region}.unit.invalid/list", "location_url": "https://unit.invalid/regions", "location_method": "GET", "locations": "items", "location_key": "id", "exceptions": []string{"zone.Name|record"}}, false},
		{"conflicting discovery", map[string]any{"discovery": true}, false},
		{"single target conflict", map[string]any{"restriction_target": "writer"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]any{"url": "https://unit.invalid/list", "rows": "items", "key": "id"}
			for k, v := range tc.attrs {
				values[k] = v
			}
			nested := map[string]tftypes.Value{}
			for k, at := range inv.AttributeTypes {
				val := values[k]
				if ids, ok := val.([]string); ok {
					list := []tftypes.Value{}
					for _, id := range ids {
						list = append(list, tftypes.NewValue(tftypes.String, id))
					}
					val = list
				}
				nested[k] = tftypes.NewValue(at, val)
			}
			top := map[string]tftypes.Value{}
			for k, at := range typ.AttributeTypes {
				top[k] = tftypes.NewValue(at, nil)
			}
			for k, v := range map[string]any{"id": "test", "account": "tenant", "template_id": "service", "inventory": nested, "discovery": values["discovery"], "restriction_target": values["restriction_target"]} {
				top[k] = tftypes.NewValue(typ.AttributeTypes[k], v)
			}
			q := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: schema.Schema, Raw: tftypes.NewValue(typ, top)}}
			var reply resource.ValidateConfigResponse
			m.ValidateConfig(ctx, q, &reply)
			if reply.Diagnostics.HasError() == tc.valid {
				t.Fatalf("expected valid=%t, diagnostics %v", tc.valid, reply.Diagnostics)
			}
		})
	}
}

func TestInventoryRefreshRejectsConflictingScopes(t *testing.T) {
	for _, reg := range []c.Registration{
		{ControlTarget: "@inventory"},
		{ControlTarget: "one-resource", Inventory: &c.ResourceInventory{Url: "https://example.invalid/list", Rows: "items", Key: "id", Pagination: "none"}},
	} {
		var diagnostics diag.Diagnostics
		inventoryState(t.Context(), reg, &diagnostics)
		if !diagnostics.HasError() {
			t.Fatal("contradictory protection scope on refresh")
		}
	}
}

func TestInventoryStatusSchema(t *testing.T) {
	var def datasource.SchemaResponse
	(&statusLookup{}).Schema(context.Background(), datasource.SchemaRequest{}, &def)
	for _, key := range []string{"inventory_targets", "inventory_exempt", "inventory_checked", "inventory_complete"} {
		a, ok := def.Schema.Attributes[key]
		if !ok || !a.IsComputed() || a.IsOptional() {
			t.Errorf("missing read-only %q", key)
		}
	}
}
