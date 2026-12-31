package main

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

type serviceResource struct {
	api *client.Client
}

type serviceState struct {
	ID             types.String `tfsdk:"id"`
	DefinitionJSON types.String `tfsdk:"definition_json"`
	Version        types.Int64  `tfsdk:"version"`
}

func (*serviceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service"
}

func (*serviceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a service definition in the controller registry.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"definition_json": schema.StringAttribute{
				Required:    true,
				Description: "Service definition, optionally using versioned component references. State preserves the authored source.",
			},
			"version": schema.Int64Attribute{
				Computed:    true,
				Description: "The version assigned by the controller.",
			},
		},
	}
}

func (s *serviceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	var ok bool
	s.api, ok = req.ProviderData.(*client.Client)
	if !ok || s.api == nil {
		resp.Diagnostics.AddError("Invalid controller", "Client configuration failed.")
	}
}

var validServiceID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,126}$").MatchString

func decodeServiceDefinition(raw string) (map[string]any, bool) {
	if !json.Valid([]byte(raw)) {
		return nil, false
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var definition map[string]any
	err := decoder.Decode(&definition)
	return definition, err == nil && definition != nil
}

func sameServiceDefinition(first, second string) bool {
	left, leftOK := decodeServiceDefinition(first)
	right, rightOK := decodeServiceDefinition(second)
	return leftOK && rightOK && reflect.DeepEqual(left, right)
}

func (*serviceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config serviceState
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !config.ID.IsNull() && !config.ID.IsUnknown() && !validServiceID(config.ID.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("id"), "Invalid service ID", "Start with a letter or digit and use at most 127 letters, digits, underscores, dots or hyphens.")
	}
	if !config.DefinitionJSON.IsNull() && !config.DefinitionJSON.IsUnknown() {
		if _, ok := decodeServiceDefinition(config.DefinitionJSON.ValueString()); !ok {
			resp.Diagnostics.AddAttributeError(path.Root("definition_json"), "Invalid service definition", "Supply a valid JSON object.")
		}
	}
}

func (*serviceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !validServiceID(req.ID) {
		resp.Diagnostics.AddError("Invalid service ID", "Start with a letter or digit and use at most 127 letters, digits, underscores, dots or hyphens.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (s *serviceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	s.write(ctx, req.Plan, 0, &resp.State, &resp.Diagnostics)
}

func (s *serviceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var version types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("version"), &version)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s.write(ctx, req.Plan, version.ValueInt64(), &resp.State, &resp.Diagnostics)
}

func (s *serviceResource) write(ctx context.Context, plan tfsdk.Plan, version int64, state *tfsdk.State, diags *diag.Diagnostics) {
	var planned serviceState
	diags.Append(plan.Get(ctx, &planned)...)
	if diags.HasError() {
		return
	}
	id := planned.ID.ValueString()
	definition := planned.DefinitionJSON.ValueString()
	stored, err := s.api.PutService(ctx, id, client.Service{
		Id:         id,
		Version:    version,
		Definition: json.RawMessage(definition),
	})
	if err != nil {
		diags.AddError("Controller service write failed", err.Error())
		return
	}
	if !validateServiceResponse(id, stored, diags) {
		return
	}
	if !sameServiceDefinition(definition, authoredDefinition(stored)) {
		diags.AddError("Controller changed the service definition", "The stored definition differs from definition_json.")
		return
	}
	planned.Version = types.Int64Value(stored.Version)
	diags.Append(state.Set(ctx, &planned)...)
}

func (s *serviceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var current serviceState
	resp.Diagnostics.Append(req.State.Get(ctx, &current)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := current.ID.ValueString()
	stored, err := s.api.GetService(ctx, id)
	if errors.Is(err, client.ErrAbsent) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Controller service read failed", err.Error())
		return
	}
	if !validateServiceResponse(id, stored, &resp.Diagnostics) {
		return
	}
	definition := authoredDefinition(stored)
	if !sameServiceDefinition(current.DefinitionJSON.ValueString(), definition) {
		current.DefinitionJSON = types.StringValue(definition)
	}
	current.Version = types.Int64Value(stored.Version)
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (s *serviceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var current serviceState
	resp.Diagnostics.Append(req.State.Get(ctx, &current)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := s.api.DeleteService(ctx, current.ID.ValueString(), current.Version.ValueInt64())
	if err != nil && !errors.Is(err, client.ErrAbsent) {
		resp.Diagnostics.AddError("Controller service deletion failed", err.Error())
	}
}

// Terraform owns the submitted source. The controller also returns the
// materialized definition for inventory and older clients.
func authoredDefinition(stored client.Service) string {
	if len(stored.SourceDefinition) > 0 {
		return string(stored.SourceDefinition)
	}
	return string(stored.Definition)
}

func validateServiceResponse(id string, stored client.Service, diags *diag.Diagnostics) bool {
	if stored.Owner != "terraform" {
		diags.AddError("Ownership conflict", "Transfer the service to Terraform ownership before importing it.")
		return false
	}
	if stored.Id != id || stored.Version < 1 {
		diags.AddError("Invalid controller service response", "The response must include the requested service ID and a positive version.")
		return false
	}
	for _, raw := range []string{string(stored.Definition), authoredDefinition(stored)} {
		definition, ok := decodeServiceDefinition(raw)
		definitionID, _ := definition["id"].(string)
		if !ok || definitionID != id {
			diags.AddError("Invalid controller service response", "The response must include the complete definition as a JSON object with the requested service ID.")
			return false
		}
	}
	return true
}
