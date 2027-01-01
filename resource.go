package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	c "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
	"strings"
)

type metric struct {
	ID        string `tfsdk:"id" json:"id"`
	Label     string `tfsdk:"label" json:"label"`
	Unit      string `tfsdk:"unit" json:"unit"`
	Query     string `tfsdk:"query" json:"query"`
	Allowance int64  `tfsdk:"allowance" json:"allowance"`
}
type reader interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}

func idOf(ctx context.Context, in reader, d *diag.Diagnostics) string {
	var id types.String
	d.Append(in.GetAttribute(ctx, path.Root("id"), &id)...)
	return id.ValueString()
}
func (m *managed) ImportState(ctx context.Context, q resource.ImportStateRequest, r *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), q, r)
}
func (m *managed) Create(ctx context.Context, q resource.CreateRequest, r *resource.CreateResponse) {
	m.write(ctx, q.Plan, nil, &r.State, &r.Diagnostics)
}
func (m *managed) Update(ctx context.Context, q resource.UpdateRequest, r *resource.UpdateResponse) {
	m.write(ctx, q.Plan, &q.State, &r.State, &r.Diagnostics)
}
func (m *managed) write(ctx context.Context, p tfsdk.Plan, prev *tfsdk.State, s *tfsdk.State, d *diag.Diagnostics) {
	obj := map[string]any{}
	for k, v := range fields(m.kind) {
		key := path.Root(k)
		switch v.mode {
		case "output", "numberOutput", "inventory":
			continue
		case "metrics":
			var x []metric
			d.Append(p.GetAttribute(ctx, key, &x)...)
			obj[v.wire] = x
		case "strings":
			var x []string
			d.Append(p.GetAttribute(ctx, key, &x)...)
			if x == nil {
				x = []string{}
			}
			obj[v.wire] = x
		case "optionalStrings":
			var values types.List
			d.Append(p.GetAttribute(ctx, key, &values)...)
			if !values.IsUnknown() && !values.IsNull() {
				var x []string
				d.Append(values.ElementsAs(ctx, &x, false)...)
				obj[v.wire] = x
			}
		case "inputValues":
			var x map[string]string
			d.Append(p.GetAttribute(ctx, key, &x)...)
			obj[v.wire] = x
		case "inputDefinitions":
			var values types.Map
			d.Append(p.GetAttribute(ctx, key, &values)...)
			if !values.IsUnknown() && !values.IsNull() {
				var x map[string]inputDefinition
				d.Append(values.ElementsAs(ctx, &x, false)...)
				obj[v.wire] = x
			}
		case "number":
			var x int64
			d.Append(p.GetAttribute(ctx, key, &x)...)
			obj[v.wire] = x
		case "bool", "flag":
			var x bool
			d.Append(p.GetAttribute(ctx, key, &x)...)
			obj[v.wire] = x
		default:
			var x types.String
			d.Append(p.GetAttribute(ctx, key, &x)...)
			obj[v.wire] = x.ValueString()
		}
	}
	if prev != nil {
		var rev int64
		d.Append(prev.GetAttribute(ctx, path.Root("revision"), &rev)...)
		obj["version"] = rev
	}
	if d.HasError() {
		return
	}
	id := obj["id"].(string)
	raw, e := json.Marshal(obj)
	if e != nil {
		d.AddError("Encoding configuration", e.Error())
		return
	}
	var out any
	switch m.kind {
	case "account":
		var x c.Account
		if e = json.Unmarshal(raw, &x); e == nil {
			out, e = m.api.SaveAccount(ctx, id, x)
		}
	case "registration":
		var x c.Registration
		if e = json.Unmarshal(raw, &x); e == nil {
			inv, target, known := decodeInventory(inventoryObject(ctx, p, d), d)
			if !known {
				d.AddAttributeError(path.Root("inventory"), "Incomplete inventory", "All inventory values must be known before enrollment.")
			}
			if d.HasError() {
				return
			}
			if inv != nil {
				x.Inventory = inv
				x.ControlTarget = target
			}
			out, e = m.api.SaveRegistration(ctx, id, x)
		}
	case "policy":
		var x c.Policy
		if e = json.Unmarshal(raw, &x); e == nil {
			out, e = m.api.SavePolicy(ctx, id, x)
		}
	case "template":
		var x c.Template
		if e = json.Unmarshal(raw, &x); e == nil {
			out, e = m.api.SaveTemplate(ctx, id, x)
		}
	case "settings":
		if id != "global" {
			d.AddError("Invalid settings ID", "Use the singleton ID global.")
			return
		}
		var x c.Settings
		if e = json.Unmarshal(raw, &x); e == nil {
			var settings c.Settings
			settings, e = m.api.GetSettings(ctx)
			if e == nil && prev == nil {
				x.Version = settings.Version
			}
			if e == nil {
				_, e = m.api.Settings(ctx, x)
			}
			if e == nil {
				out, e = m.api.GetSettings(ctx)
			}
		}
	}
	m.store(ctx, s, d, out, e, true)
}
func (m *managed) store(ctx context.Context, s *tfsdk.State, d *diag.Diagnostics, out any, err error, owned bool) {
	if err != nil {
		d.AddError("Controller "+m.kind+" request failed", err.Error())
		return
	}
	raw, e := json.Marshal(out)
	obj := map[string]json.RawMessage{}
	if e != nil || json.Unmarshal(raw, &obj) != nil {
		d.AddError("Invalid response", "Cannot decode configuration.")
		return
	}
	if m.kind == "settings" {
		obj["id"] = json.RawMessage(`"global"`)
	}
	if owned && string(obj["owner"]) != "\"terraform\"" {
		d.AddError("Ownership conflict", "Transfer ownership explicitly before import. Remove transferred objects from state.")
		return
	}
	for k, v := range fields(m.kind) {
		var target any
		switch v.mode {
		case "inventory":
			reg, ok := out.(c.Registration)
			if !ok {
				d.AddError("Invalid controller response", "Expected a registration.")
				return
			}
			value := inventoryState(ctx, reg, d)
			if d.HasError() {
				return
			}
			d.Append(s.SetAttribute(ctx, path.Root(k), value)...)
			continue
		case "number", "numberOutput":
			target = new(int64)
		case "bool", "flag":
			target = new(bool)
		case "metrics":
			target = new([]metric)
		case "strings", "optionalStrings":
			target = new([]string)
		case "inputValues":
			value := map[string]string{}
			target = &value
		case "inputDefinitions":
			value := map[string]inputDefinition{}
			target = &value
		default:
			target = new(string)
		}
		value := obj[v.wire]
		if len(value) != 0 && string(value) != "null" {
			if err := json.Unmarshal(value, target); err != nil {
				d.AddError("Invalid controller response", "Missing or invalid "+k)
				return
			}
		} else if v.mode != "inputValues" && v.mode != "inputDefinitions" && v.mode != "optionalStrings" && k != "credential_mode" && len(value) == 0 {
			d.AddError("Invalid controller response", "Missing or invalid "+k)
			return
		}
		if (v.mode == "strings" || v.mode == "optionalStrings") && *target.(*[]string) == nil {
			*target.(*[]string) = []string{}
		}
		d.Append(s.SetAttribute(ctx, path.Root(k), target)...)
	}
}
func (m *managed) read(ctx context.Context, q reader, s *tfsdk.State, d *diag.Diagnostics, owned bool) {
	id := idOf(ctx, q, d)
	if d.HasError() {
		return
	}
	var out any
	var e error
	switch m.kind {
	case "account":
		out, e = m.api.GetAccount(ctx, id)
	case "policy":
		out, e = m.api.GetPolicy(ctx, id)
	case "template":
		out, e = m.api.GetTemplate(ctx, id)
	case "registration":
		out, e = m.api.GetRegistration(ctx, id)
	case "settings":
		if id != "global" {
			d.AddError("Invalid settings ID", "Use the singleton ID global.")
			return
		}
		out, e = m.api.GetSettings(ctx)
	}
	if owned && errors.Is(e, c.ErrAbsent) {
		s.RemoveResource(ctx)
		return
	}
	m.store(ctx, s, d, out, e, owned)
}
func (m *managed) Read(ctx context.Context, q resource.ReadRequest, r *resource.ReadResponse) {
	m.read(ctx, q.State, &r.State, &r.Diagnostics, true)
}
func (m *lookup) Read(ctx context.Context, q datasource.ReadRequest, r *datasource.ReadResponse) {
	m.read(ctx, q.Config, &r.State, &r.Diagnostics, false)
}
func (m *managed) Delete(ctx context.Context, q resource.DeleteRequest, r *resource.DeleteResponse) {
	if m.kind == "settings" {
		// Global scheduling and notification state survives Terraform destroy.
		return
	}
	id := idOf(ctx, q.State, &r.Diagnostics)
	if r.Diagnostics.HasError() {
		return
	}
	var rev int64
	r.Diagnostics.Append(q.State.GetAttribute(ctx, path.Root("revision"), &rev)...)
	if r.Diagnostics.HasError() {
		return
	}
	api := m.api
	var e error
	switch m.kind {
	case "account":
		_, e = api.DeleteAccount(ctx, id, rev)
	case "policy":
		_, e = api.DeletePolicy(ctx, id, rev)
	case "template":
		_, e = api.DeleteTemplate(ctx, id, rev)
	case "registration":
		_, e = api.DeleteRegistration(ctx, id, rev)
	}
	if e != nil && !errors.Is(e, c.ErrAbsent) {
		r.Diagnostics.AddError("Controller rejected deletion", e.Error())
	}
}
func (m *managed) ValidateConfig(ctx context.Context, q resource.ValidateConfigRequest, r *resource.ValidateConfigResponse) {
	str := func(k string) types.String {
		var s types.String
		r.Diagnostics.Append(q.Config.GetAttribute(ctx, path.Root(k), &s)...)
		return s
	}
	id := str("id")
	if !id.IsUnknown() && (strings.TrimSpace(id.ValueString()) == "" || strings.ContainsAny(id.ValueString(), "/?#")) {
		r.Diagnostics.AddError("Invalid id", "Supply an identifier without URL separators.")
	}
	switch m.kind {
	case "policy":
		var n types.Int64
		r.Diagnostics.Append(q.Config.GetAttribute(ctx, path.Root("limit_percent"), &n)...)
		mode := str("mode")
		if !n.IsUnknown() && (n.ValueInt64() < 1 || n.ValueInt64() > 100) || !mode.IsUnknown() && mode.ValueString() != "enforce" && mode.ValueString() != "monitor" && mode.ValueString() != "dry-run" {
			r.Diagnostics.AddError("Invalid policy", "Use monitor, dry-run or enforce and a limit of 1–100.")
		}
	case "registration":
		validateInventory(ctx, q.Config, &r.Diagnostics)
		linked, account := str("account_id"), str("account")
		var inputs types.Map
		r.Diagnostics.Append(q.Config.GetAttribute(ctx, path.Root("inputs"), &inputs)...)
		declared, _ := inputs.Elements()["account"].(types.String)
		if !inputs.IsUnknown() && !linked.IsUnknown() && !account.IsUnknown() && !declared.IsUnknown() {
			var scope string
			for _, value := range []types.String{linked, account, declared} {
				if name := value.ValueString(); name != "" {
					if scope != "" && scope != name {
						r.Diagnostics.AddError("Conflicting account scope", "account, account_id and inputs.account must identify the same account when specified together.")
						break
					}
					scope = name
				}
			}
			if scope == "" {
				r.Diagnostics.AddError("Account required", "Set account, account_id or inputs.account to identify the registration scope.")
			}
		}
		if linked.ValueString() != "" {
			monitor, control := str("monitor_ref"), str("control_ref")
			if monitor.ValueString() != "" || control.ValueString() != "" {
				r.Diagnostics.AddError("Inherited credentials", "Set credential references on the linked account.")
			}
		}
	}
}
