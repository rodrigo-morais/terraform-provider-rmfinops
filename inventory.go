package main

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	c "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

// The controller assigns membership at runtime. Terraform owns the selection
// rules, never a snapshot of the members or permission to operate on them.
const inventoryTarget = "@inventory"

func inventoryTargetFor(protect types.Bool) string {
	if protect.IsNull() || protect.ValueBool() {
		return inventoryTarget
	}
	return ""
}

// Map the generated REST contract once for schema, plan and refresh.
func inventoryStrings(i *c.ResourceInventory) map[string]*string {
	return map[string]*string{
		"url": &i.Url, "rows": &i.Rows, "key": &i.Key,
		"pagination": &i.Pagination, "next": &i.Next, "parameter": &i.Parameter,
		"resource_pattern": &i.ResourcePattern,
		"location_url":     &i.LocationURL, "location_method": &i.LocationMethod,
		"locations": &i.Locations, "location_key": &i.LocationKey,
		"location_status": &i.LocationStatus, "included_statuses": &i.IncludedStatuses,
		"location_service": &i.LocationService, "location_region": &i.LocationRegion,
		"location_token": &i.LocationToken,
	}
}

var inventoryDescriptions = map[string]string{
	"url":               "HTTPS resource list URL. Use {region} for a location supplied by location_url.",
	"rows":              "Field path of the list of resources in a response page.",
	"key":               "Field path of the resource identifier within each row.",
	"pagination":        "Page traversal mode. Choose none, cursor or next-link.",
	"next":              "Response field path for the cursor or the next page URL.",
	"parameter":         "Query parameter for a cursor, omitted from the initial URL.",
	"resource_pattern":  "Measurement identity pattern with {target} and optionally {region}.",
	"location_url":      "HTTPS endpoint listing the locations to scan.",
	"location_method":   "GET or POST for location discovery.",
	"locations":         "Response field path for the location list.",
	"location_key":      "Identifier field in each location row.",
	"location_status":   "Optional status field in each location row.",
	"included_statuses": "Comma-separated location statuses to include.",
	"location_service":  "Service used to sign the location request.",
	"location_region":   "Signing region paired with location_service.",
	"location_token":    "Response field path of the next location page token. Never supply a secret.",
}

func inventorySchema() schema.SingleNestedAttribute {
	attrs := map[string]schema.Attribute{
		"protect_all": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
			Description: "Select all current and future members except explicit exceptions. Set false for observation only. The controller authorizes controls separately."},
		"basename": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			Description: "Use the last path segment of each returned identifier."},
		"exceptions": schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: listdefault.StaticValue(types.ListValueMust(types.StringType, nil)),
			Description: "Exact excluded identifiers, qualified as location|identifier for multi-location discovery. No wildcard matching."},
	}
	for name := range inventoryStrings(&c.ResourceInventory{}) {
		a := schema.StringAttribute{}
		switch name {
		case "url", "rows", "key":
			a.Required = true
		default:
			a.Optional, a.Computed = true, true
			def := ""
			if name == "pagination" {
				def = "none"
			}
			a.Default = stringdefault.StaticString(def)
		}
		a.Description = inventoryDescriptions[name]
		attrs[name] = a
	}
	return schema.SingleNestedAttribute{Optional: true, Attributes: attrs, Description: "Controller-managed automatic resource discovery. Omit to keep the existing single-target or monitoring scope."}
}

func inventoryTypes() map[string]attr.Type {
	out := map[string]attr.Type{}
	for k, a := range inventorySchema().Attributes {
		out[k] = a.GetType()
	}
	return out
}

func inventoryState(ctx context.Context, reg c.Registration, d *diag.Diagnostics) types.Object {
	typ := inventoryTypes()
	i := reg.Inventory
	if i == nil {
		if reg.ControlTarget == inventoryTarget {
			d.AddError("Invalid controller response", "Inventory scope requires an inventory configuration.")
		}
		return types.ObjectNull(typ)
	}
	if reg.ControlTarget != "" && reg.ControlTarget != inventoryTarget {
		d.AddError("Invalid controller response", "Inventory and single-resource scope cannot be combined.")
		return types.ObjectNull(typ)
	}
	values := map[string]attr.Value{
		"basename":    types.BoolValue(i.Basename),
		"protect_all": types.BoolValue(reg.ControlTarget == inventoryTarget),
	}
	for name, ptr := range inventoryStrings(i) {
		values[name] = types.StringValue(*ptr)
	}
	list, diags := types.ListValueFrom(ctx, types.StringType, append([]string{}, i.Exceptions...))
	d.Append(diags...)
	values["exceptions"] = list
	obj, diags := types.ObjectValue(typ, values)
	d.Append(diags...)
	return obj
}

func inventoryObject(ctx context.Context, src reader, d *diag.Diagnostics) types.Object {
	var obj types.Object
	d.Append(src.GetAttribute(ctx, path.Root("inventory"), &obj)...)
	return obj
}

// Terraform validates expressions before the plan has applied defaults. An
// unresolved value can be deferred here, but may never be sent as a default.
func decodeInventory(obj types.Object, d *diag.Diagnostics) (*c.ResourceInventory, string, bool) {
	if d.HasError() || obj.IsUnknown() {
		return nil, "", false
	}
	if obj.IsNull() {
		return nil, "", true
	}
	attrs := obj.Attributes()
	for _, v := range attrs {
		if v.IsUnknown() {
			return nil, "", false
		}
	}
	i := &c.ResourceInventory{Pagination: "none", Exceptions: []string{}}
	for name, ptr := range inventoryStrings(i) {
		v := attrs[name].(types.String)
		if !v.IsNull() {
			*ptr = v.ValueString()
		}
	}
	i.Basename = attrs["basename"].(types.Bool).ValueBool()
	protect := attrs["protect_all"].(types.Bool)
	for _, v := range attrs["exceptions"].(types.List).Elements() {
		if v.IsUnknown() {
			return nil, "", false
		}
		i.Exceptions = append(i.Exceptions, v.(types.String).ValueString())
	}
	if reason := inventoryIssue(i); reason != "" {
		d.AddAttributeError(path.Root("inventory"), "Invalid resource inventory", reason)
	}
	return i, inventoryTargetFor(protect), true
}

func validateInventory(ctx context.Context, config tfsdk.Config, d *diag.Diagnostics) {
	obj := inventoryObject(ctx, config, d)
	if d.HasError() {
		return
	}
	var target types.String
	var legacy types.Bool
	d.Append(config.GetAttribute(ctx, path.Root("restriction_target"), &target)...)
	d.Append(config.GetAttribute(ctx, path.Root("discovery"), &legacy)...)
	configured := !obj.IsUnknown() && !obj.IsNull()
	if configured && legacy.ValueBool() {
		d.AddAttributeError(path.Root("discovery"), "Conflicting discovery modes", "Omit the legacy discovery flag when using inventory.")
	}
	if (configured && !target.IsNull() && !target.IsUnknown()) || target.ValueString() == inventoryTarget {
		d.AddAttributeError(path.Root("restriction_target"), "Conflicting protection scope", "Omit restriction_target for inventory. Set protect_all within inventory to select scope.")
	}
	decodeInventory(obj, d)
}

// The controller treats controlTarget as an immutable part of the binding.
// Exceptions and pagination can change without replacing that binding.
func (m *managed) ModifyPlan(ctx context.Context, q resource.ModifyPlanRequest, r *resource.ModifyPlanResponse) {
	if m.kind != "registration" || q.Plan.Raw.IsNull() {
		return
	}
	obj := inventoryObject(ctx, q.Plan, &r.Diagnostics)
	if r.Diagnostics.HasError() || obj.IsUnknown() {
		return
	}
	var previous types.String
	if !q.State.Raw.IsNull() {
		r.Diagnostics.Append(q.State.GetAttribute(ctx, path.Root("restriction_target"), &previous)...)
	}
	if obj.IsNull() {
		if previous.ValueString() == inventoryTarget {
			r.RequiresReplace = append(r.RequiresReplace, path.Root("inventory"))
		}
		return
	}
	protect := obj.Attributes()["protect_all"].(types.Bool)
	if protect.IsUnknown() {
		return
	}
	target := inventoryTargetFor(protect)
	r.Diagnostics.Append(r.Plan.SetAttribute(ctx, path.Root("restriction_target"), types.StringValue(target))...)
	if !q.State.Raw.IsNull() && previous.ValueString() != target {
		r.RequiresReplace = append(r.RequiresReplace, path.Root("inventory"))
	}
}
