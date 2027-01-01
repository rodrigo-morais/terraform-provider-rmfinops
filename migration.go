package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Terraform registration schema 0 stored a dedicated binding. Its historical
// template and binding keys are retained only for state migration.
//
//go:embed legacy-registration-template.json
var legacyRegistrationJSON []byte

type historicalTemplate struct {
	ID       string            `json:"id"`
	Provider string            `json:"provider"`
	Service  string            `json:"service"`
	Inputs   map[string]string `json:"inputs"`
}

var legacyRegistration = func() historicalTemplate {
	var definition historicalTemplate
	if err := json.Unmarshal(legacyRegistrationJSON, &definition); err != nil {
		panic(err)
	}
	return definition
}()

func (m *managed) schemaZero() schema.Schema {
	a := map[string]schema.Attribute{"id": schema.StringAttribute{Required: true}}
	if m.kind == "policy" {
		a["mode"] = schema.StringAttribute{Required: true}
		a["limit_percent"] = schema.Int64Attribute{Required: true}
		a["fail_closed"] = schema.BoolAttribute{Required: true}
	} else {
		for _, k := range []string{"account", "project"} {
			a[k] = schema.StringAttribute{Required: true}
		}
		for _, k := range []string{"label", "monitor_ref", "control_ref"} {
			a[k] = schema.StringAttribute{Optional: true, Computed: true}
		}
		for key := range legacyRegistration.Inputs {
			if _, configured := a[key]; !configured {
				a[key] = schema.StringAttribute{Optional: true, Computed: true}
			}
		}
	}
	return schema.Schema{Attributes: a}
}

func (m *managed) registrationSchemaOne() schema.Schema {
	metadata := registrationFieldsV2()
	delete(metadata, "inputs")
	for key, wire := range map[string]string{
		"resource_id": "resourceId", "control_target": "controlTarget", "region": "region",
	} {
		metadata[key] = field{wire, "optionalFixed"}
	}
	metadata["account"] = field{"account", "inherited"}
	metadata["project"] = field{"project", "inherited"}
	metadata["writer_inventory_until"] = field{"writerInventoryUntil", "optional"}
	metadata["publisher_identities"] = field{"publisherIdentities", "strings"}
	return m.resourceSchema(metadata)
}

func registrationFieldsV3() map[string]field {
	metadata := fields("registration")
	delete(metadata, "inventory")
	return metadata
}

func registrationFieldsV2() map[string]field {
	metadata := registrationFieldsV3()
	delete(metadata, "account")
	delete(metadata, "restriction_target")
	return metadata
}

func (m *managed) templateSchemaZero() schema.Schema {
	metadata := fields("template")
	for _, key := range []string{"inputs", "credential_mode", "evidence_kinds"} {
		delete(metadata, key)
	}
	return m.resourceSchema(metadata)
}

func (m *managed) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	switch m.kind {
	case "registration":
		return map[int64]resource.StateUpgrader{
			0: m.stateUpgrader(m.schemaZero(), 0),
			1: m.stateUpgrader(m.registrationSchemaOne(), 1),
			2: m.stateUpgrader(m.resourceSchema(registrationFieldsV2()), 2),
			3: m.addInventoryState(),
		}
	case "policy":
		return map[int64]resource.StateUpgrader{0: m.stateUpgrader(m.schemaZero(), 0)}
	case "template":
		return map[int64]resource.StateUpgrader{0: m.stateUpgrader(m.templateSchemaZero(), 0)}
	default:
		return nil
	}
}

// Version 4 adds one optional object. Copy every prior value verbatim,
// including null inherited bindings. Existing resources never opt in.
func (m *managed) addInventoryState() resource.StateUpgrader {
	old := m.resourceSchema(registrationFieldsV3())
	return resource.StateUpgrader{PriorSchema: &old, StateUpgrader: func(ctx context.Context, q resource.UpgradeStateRequest, r *resource.UpgradeStateResponse) {
		var attrs map[string]tftypes.Value
		if err := q.State.Raw.As(&attrs); err != nil {
			r.Diagnostics.AddError("Cannot upgrade registration state", err.Error())
			return
		}
		typ := r.State.Schema.Type().TerraformType(ctx).(tftypes.Object)
		attrs["inventory"] = tftypes.NewValue(typ.AttributeTypes["inventory"], nil)
		r.State.Raw = tftypes.NewValue(typ, attrs)
	}}
}

func (m *managed) stateUpgrader(before schema.Schema, version int64) resource.StateUpgrader {
	return resource.StateUpgrader{PriorSchema: &before, StateUpgrader: func(ctx context.Context, q resource.UpgradeStateRequest, r *resource.UpgradeStateResponse) {
		r.State.Raw = tftypes.NewValue(r.State.Schema.Type().TerraformType(ctx), nil)
		for key, field := range fields(m.kind) {
			var value any
			switch field.mode {
			case "inventory":
				value = types.ObjectNull(inventoryTypes())
			case "inputValues":
				value = migratedInputs(ctx, q.State, &r.Diagnostics, version)
			case "inputDefinitions":
				value = map[string]inputDefinition{}
			case "optionalStrings":
				value = []string{}
			case "metrics":
				metrics := []metric{}
				r.Diagnostics.Append(q.State.GetAttribute(ctx, path.Root(key), &metrics)...)
				value = metrics
			case "number", "numberOutput":
				var n types.Int64
				if _, exists := before.Attributes[key]; exists {
					r.Diagnostics.Append(q.State.GetAttribute(ctx, path.Root(key), &n)...)
				}
				value = n.ValueInt64()
			case "bool", "flag":
				var flag types.Bool
				if _, exists := before.Attributes[key]; exists {
					r.Diagnostics.Append(q.State.GetAttribute(ctx, path.Root(key), &flag)...)
				}
				value = flag.ValueBool()
			default:
				if _, exists := before.Attributes[key]; exists {
					value = priorString(ctx, q.State, &r.Diagnostics, key)
				} else {
					value = legacyDefault[key]
				}
			}
			r.Diagnostics.Append(r.State.SetAttribute(ctx, path.Root(key), value)...)
		}
	}}
}

var legacyDefault = map[string]string{
	"template_id": legacyRegistration.ID, "cloud_provider": legacyRegistration.Provider,
	"service": legacyRegistration.Service, "owner": "terraform",
}

func priorString(ctx context.Context, state reader, d *diag.Diagnostics, key string) string {
	var value types.String
	d.Append(state.GetAttribute(ctx, path.Root(key), &value)...)
	return value.ValueString()
}

func migratedInputs(ctx context.Context, state reader, d *diag.Diagnostics, version int64) map[string]string {
	if version == 2 {
		var inputs map[string]string
		d.Append(state.GetAttribute(ctx, path.Root("inputs"), &inputs)...)
		return inputs
	}
	keys := map[string]string{"account": "account", "project": "project"}
	if version == 0 {
		keys = legacyRegistration.Inputs
	} else {
		keys["resource_id"], keys["control_target"] = "resourceId", "controlTarget"
		keys["writer_inventory_until"], keys["region"] = "writerInventoryUntil", "region"
		if priorString(ctx, state, d, "account_id") != "" {
			delete(keys, "account")
		}
	}
	out := make(map[string]string, len(keys))
	for previous, current := range keys {
		if value := priorString(ctx, state, d, previous); value != "" {
			out[current] = value
		}
	}
	if version == 1 {
		var publishers []string
		d.Append(state.GetAttribute(ctx, path.Root("publisher_identities"), &publishers)...)
		if len(publishers) != 0 {
			out["publisherIdentities"] = strings.Join(publishers, ",")
		}
	}
	return out
}
