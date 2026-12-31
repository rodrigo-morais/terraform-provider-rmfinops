package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type catalogLookup struct{ lookup }

type catalogMeter struct {
	ID             string       `tfsdk:"id"`
	Label          string       `tfsdk:"label"`
	Unit           string       `tfsdk:"unit"`
	Period         string       `tfsdk:"period"`
	AllowanceKind  string       `tfsdk:"allowance_kind"`
	Allowance      types.Int64  `tfsdk:"allowance"`
	AllowanceExact types.String `tfsdk:"allowance_exact"`
}

type catalogItem struct {
	ID             string                  `tfsdk:"id"`
	Name           string                  `tfsdk:"name"`
	Provider       string                  `tfsdk:"cloud_provider"`
	Availability   string                  `tfsdk:"availability"`
	Usage          string                  `tfsdk:"usage"`
	Source         string                  `tfsdk:"source"`
	Offer          string                  `tfsdk:"offer_terms"`
	Measure        string                  `tfsdk:"measure"`
	Decision       string                  `tfsdk:"decision"`
	Recovery       string                  `tfsdk:"recovery"`
	Notice         string                  `tfsdk:"notice"`
	ControlNotice  string                  `tfsdk:"control_notice"`
	Scope          string                  `tfsdk:"scope"`
	Period         string                  `tfsdk:"period"`
	Action         string                  `tfsdk:"action"`
	Target         string                  `tfsdk:"target"`
	ReviewBy       string                  `tfsdk:"review_by"`
	Meters         []catalogMeter          `tfsdk:"meters"`
	Inputs         map[string]catalogInput `tfsdk:"inputs"`
	CredentialMode string                  `tfsdk:"credential_mode"`
	EvidenceKinds  []string                `tfsdk:"evidence_kinds"`
}

type reviewedLimit struct {
	ID     string      `json:"id"`
	Kind   string      `json:"kind"`
	Unit   string      `json:"unit"`
	Period string      `json:"period"`
	Value  json.Number `json:"value"`
}

type registryDefinition struct {
	ID             string                  `json:"id"`
	Name           string                  `json:"name"`
	Provider       string                  `json:"provider"`
	CredentialMode string                  `json:"credentialMode"`
	EvidenceKinds  []string                `json:"evidenceKinds"`
	Inputs         map[string]catalogInput `json:"inputs"`
	Eligibility    struct {
		Source string `json:"source"`
		Terms  string `json:"terms"`
	} `json:"eligibility"`
	Measurement struct {
		Style string `json:"style"`
		Scope struct {
			Kind string `json:"kind"`
		} `json:"scope"`
		Meters []struct {
			ID        string `json:"id"`
			Label     string `json:"label"`
			Unit      string `json:"unit"`
			Period    string `json:"period"`
			Allowance struct {
				LimitID string      `json:"limitId"`
				Kind    string      `json:"kind"`
				Value   json.Number `json:"value"`
			} `json:"allowance"`
		} `json:"meters"`
	} `json:"measurement"`
	Execution struct {
		Version  int    `json:"version"`
		Usage    string `json:"usage"`
		Action   string `json:"action"`
		Outcome  string `json:"outcome"`
		Recovery struct {
			Restore string `json:"restore"`
		} `json:"recovery"`
	} `json:"execution"`
	Control struct {
		Reason string `json:"reason"`
		Target string `json:"target"`
	} `json:"control"`
	OnIncompleteEvidence struct {
		Reason string `json:"reason"`
	} `json:"onIncompleteEvidence"`
	FreeLimitReview struct {
		ReviewBy string          `json:"reviewBy"`
		Source   string          `json:"source"`
		Limits   []reviewedLimit `json:"limits"`
	} `json:"freeLimitReview"`
}

type catalogState struct {
	Provider types.String  `tfsdk:"cloud_provider"`
	Services []catalogItem `tfsdk:"services"`
}

func (*catalogLookup) Metadata(_ context.Context, q datasource.MetadataRequest, r *datasource.MetadataResponse) {
	r.TypeName = q.ProviderTypeName + "_catalog"
}

func (*catalogLookup) Schema(_ context.Context, _ datasource.SchemaRequest, r *datasource.SchemaResponse) {
	fields := map[string]schema.Attribute{}
	for _, k := range []string{"id", "name", "cloud_provider", "availability", "usage", "source", "offer_terms",
		"measure", "decision", "recovery", "notice", "control_notice", "scope", "period", "action", "target", "review_by"} {
		fields[k] = schema.StringAttribute{Computed: true}
	}
	fields["meters"] = schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true}, "label": schema.StringAttribute{Computed: true},
		"unit": schema.StringAttribute{Computed: true}, "allowance": schema.Int64Attribute{Computed: true},
		"period": schema.StringAttribute{Computed: true}, "allowance_kind": schema.StringAttribute{Computed: true},
		"allowance_exact": schema.StringAttribute{Computed: true},
	}}}
	fields["inputs"] = catalogInputDefinitions()
	fields["credential_mode"] = schema.StringAttribute{Computed: true}
	fields["evidence_kinds"] = schema.ListAttribute{Computed: true, ElementType: types.StringType}
	r.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"cloud_provider": schema.StringAttribute{Optional: true},
		"services":       schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: fields}},
	}}
}

func (m *catalogLookup) Read(ctx context.Context, q datasource.ReadRequest, r *datasource.ReadResponse) {
	var out catalogState
	r.Diagnostics.Append(q.Config.Get(ctx, &out)...)
	if r.Diagnostics.HasError() {
		return
	}
	catalog, err := m.api.ListServices(ctx)
	if err != nil {
		r.Diagnostics.AddError("Cannot read service catalog", err.Error())
		return
	}
	out.Services = []catalogItem{}
	for _, t := range catalog.Services {
		if provider := out.Provider.ValueString(); provider != "" && !strings.EqualFold(provider, t.Provider) {
			continue
		}
		service, err := m.api.GetService(ctx, t.Id)
		if err != nil {
			r.Diagnostics.AddError("Cannot read service definition", t.Id+": "+err.Error())
			return
		}
		var definition registryDefinition
		if err := json.Unmarshal(service.Definition, &definition); err != nil || service.Id != t.Id || definition.ID != service.Id {
			r.Diagnostics.AddError("Invalid service definition", "The controller returned an invalid definition for "+t.Id+".")
			return
		}
		if provider := out.Provider.ValueString(); provider == "" || strings.EqualFold(provider, definition.Provider) {
			if definition.Execution.Version == 2 && len(service.EffectiveExecution) == 0 {
				r.Diagnostics.AddError("Missing execution metadata", t.Id+": controller did not return effectiveExecution")
				return
			}
			if len(service.EffectiveExecution) > 0 {
				version := definition.Execution.Version
				if err := json.Unmarshal(service.EffectiveExecution, &definition.Execution); err != nil {
					r.Diagnostics.AddError("Invalid execution metadata", t.Id+": "+err.Error())
					return
				}
				definition.Execution.Version = version
			}
			item, err := definition.catalogItem()
			if err != nil {
				r.Diagnostics.AddError("Invalid service allowance", t.Id+": "+err.Error())
				return
			}
			// Only the controller classifies inputs. Neither the service JSON
			// nor the spelling of an input is trusted as an account binding.
			for key, input := range item.Inputs {
				input.AccountBinding = ""
				if input.Type == "credential-ref" {
					input.AccountBinding = "explicit"
					if role := service.CredentialBindings[key]; role == "monitor" || role == "control" {
						input.AccountBinding = role
					}
				}
				item.Inputs[key] = input
			}
			out.Services = append(out.Services, item)
		}
	}
	r.Diagnostics.Append(r.State.Set(ctx, &out)...)
}

func (d registryDefinition) catalogItem() (catalogItem, error) {
	item := catalogItem{
		ID: d.ID, Name: d.Name, Provider: d.Provider, Usage: d.Execution.Usage,
		Source: d.Eligibility.Source, Offer: d.Eligibility.Terms, Measure: d.Measurement.Style,
		Decision: d.Execution.Outcome, Recovery: d.Execution.Recovery.Restore,
		Notice: d.OnIncompleteEvidence.Reason, ControlNotice: d.Control.Reason,
		Scope: d.Measurement.Scope.Kind, Action: d.Execution.Action, Target: d.Control.Target,
		ReviewBy: d.FreeLimitReview.ReviewBy, Meters: []catalogMeter{},
		Inputs: make(map[string]catalogInput, len(d.Inputs)), CredentialMode: d.CredentialMode,
		EvidenceKinds: append([]string{}, d.EvidenceKinds...),
	}
	if item.Source == "" {
		item.Source = d.FreeLimitReview.Source
	}
	limits := make(map[string]reviewedLimit, len(d.FreeLimitReview.Limits))
	for _, l := range d.FreeLimitReview.Limits {
		if _, duplicate := limits[l.ID]; duplicate || l.ID == "" {
			return catalogItem{}, fmt.Errorf("empty or duplicate limit %q", l.ID)
		}
		limits[l.ID] = l
	}
	switch d.Execution.Usage {
	case "eligibility":
		item.Availability = "eligibility-only"
	case "measured":
		item.Availability = "monitor"
		if d.Execution.Action == "restrict-approved-paths" {
			item.Availability = "control"
		}
	default:
		item.Availability = "documented"
	}
	for key, input := range d.Inputs {
		input.Values = append([]string{}, input.Values...)
		input.AllowedValues = append([]string{}, input.AllowedValues...)
		input.DisallowedValues = append([]string{}, input.DisallowedValues...)
		item.Inputs[key] = input
	}
	for i, m := range d.Measurement.Meters {
		if id := m.Allowance.LimitID; id != "" {
			limit, ok := limits[id]
			if d.Execution.Version == 2 && m.Unit == "" && m.Period == "" {
				m.Unit, m.Period = limit.Unit, limit.Period
			}
			if !ok || limit.Kind != "fixed" || limit.Value == "" || limit.Period != m.Period || limit.Unit != m.Unit ||
				m.Allowance.Value != "" || (m.Allowance.Kind != "" && m.Allowance.Kind != "dynamic") {
				return catalogItem{}, fmt.Errorf("meter %q has an invalid limit reference %q", m.ID, id)
			}
			// A cap on a dynamic entitlement is not a measured entitlement.
			if m.Allowance.Kind == "" {
				m.Allowance.Kind, m.Allowance.Value = limit.Kind, limit.Value
			}
		}
		meter := catalogMeter{ID: m.ID, Label: m.Label, Unit: m.Unit, Period: m.Period, AllowanceKind: m.Allowance.Kind}
		if m.Allowance.Kind == "fixed" {
			meter.Allowance = exactInteger(m.Allowance.Value.String())
			meter.AllowanceExact = exactString(m.Allowance.Value.String())
		}
		if i == 0 {
			item.Period = m.Period
		} else if m.Period != item.Period {
			item.Period = ""
		}
		item.Meters = append(item.Meters, meter)
	}
	return item, nil
}
