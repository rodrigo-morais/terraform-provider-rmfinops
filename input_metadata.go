package main

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rs "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type inputDefinition struct {
	Label              string `tfsdk:"label" json:"label"`
	Type               string `tfsdk:"type" json:"type"`
	Hint               string `tfsdk:"hint" json:"hint,omitempty"`
	Placeholder        string `tfsdk:"placeholder" json:"placeholder,omitempty"`
	DemoDefault        string `tfsdk:"demo_default" json:"demoDefault,omitempty"`
	DiscoveryValue     string `tfsdk:"discovery_value" json:"discoveryValue,omitempty"`
	Required           bool   `tfsdk:"required" json:"required,omitempty"`
	RequiredForControl bool   `tfsdk:"required_for_control" json:"requiredForControl,omitempty"`
	Immutable          bool   `tfsdk:"immutable" json:"immutable,omitempty"`
}

var inputTextFields = []string{"hint", "placeholder", "demo_default", "discovery_value"}
var inputFlagFields = []string{"required", "required_for_control", "immutable"}

func resourceInputDefinitions() rs.MapNestedAttribute {
	fields := map[string]rs.Attribute{
		"label": rs.StringAttribute{Required: true}, "type": rs.StringAttribute{Required: true},
	}
	for _, key := range inputTextFields {
		fields[key] = rs.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")}
	}
	for _, key := range inputFlagFields {
		fields[key] = rs.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)}
	}
	return rs.MapNestedAttribute{
		Optional: true, Computed: true,
		Description:  "Input declarations keyed by the names used in registration inputs and request placeholders.",
		NestedObject: rs.NestedAttributeObject{Attributes: fields},
	}
}

func readOnlyInputDefinitions() schema.MapNestedAttribute {
	fields := map[string]schema.Attribute{
		"label": schema.StringAttribute{Computed: true}, "type": schema.StringAttribute{Computed: true},
	}
	for _, key := range inputTextFields {
		fields[key] = schema.StringAttribute{Computed: true}
	}
	for _, key := range inputFlagFields {
		fields[key] = schema.BoolAttribute{Computed: true}
	}
	return schema.MapNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: fields}}
}

type catalogInput struct {
	inputDefinition
	AccountBinding   string   `tfsdk:"account_binding" json:"accountBinding"`
	Description      string   `tfsdk:"description" json:"description"`
	Pattern          string   `tfsdk:"pattern" json:"pattern"`
	Values           []string `tfsdk:"values" json:"values"`
	AllowedValues    []string `tfsdk:"allowed_values" json:"allowedValues"`
	DisallowedValues []string `tfsdk:"disallowed_values" json:"disallowedValues"`
}

func catalogInputDefinitions() schema.MapNestedAttribute {
	definition := readOnlyInputDefinitions()
	definition.NestedObject.Attributes["account_binding"] = schema.StringAttribute{
		Computed:    true,
		Description: "Account reference available to this input (monitor or control), explicit for a separate credential, or empty for other fields.",
	}
	for _, key := range []string{"description", "pattern"} {
		definition.NestedObject.Attributes[key] = schema.StringAttribute{Computed: true}
	}
	for _, key := range []string{"values", "allowed_values", "disallowed_values"} {
		definition.NestedObject.Attributes[key] = schema.ListAttribute{Computed: true, ElementType: types.StringType}
	}
	return definition
}
