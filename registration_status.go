package main

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	wire "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

type statusLookup struct{ lookup }

type observedMeter struct {
	ID             string       `tfsdk:"id"`
	Label          string       `tfsdk:"label"`
	Unit           string       `tfsdk:"unit"`
	Period         string       `tfsdk:"period"`
	Used           types.Int64  `tfsdk:"used"`
	Allowance      types.Int64  `tfsdk:"allowance"`
	Remaining      types.Int64  `tfsdk:"remaining"`
	Forecast       types.Int64  `tfsdk:"forecast"`
	Committed      types.Int64  `tfsdk:"committed"`
	MeasuredAt     types.Int64  `tfsdk:"measured_at"`
	UsedExact      types.String `tfsdk:"used_exact"`
	AllowanceExact types.String `tfsdk:"allowance_exact"`
	RemainingExact types.String `tfsdk:"remaining_exact"`
	ForecastExact  types.String `tfsdk:"forecast_exact"`
	CommittedExact types.String `tfsdk:"committed_exact"`
}

type registrationStatus struct {
	InventoryTargets  []string    `tfsdk:"inventory_targets"`
	InventoryExempt   []string    `tfsdk:"inventory_exempt"`
	InventoryChecked  types.Int64 `tfsdk:"inventory_checked"`
	InventoryComplete bool        `tfsdk:"inventory_complete"`

	ID              types.String    `tfsdk:"id"`
	TemplateID      string          `tfsdk:"template_id"`
	Availability    string          `tfsdk:"availability"`
	Scope           string          `tfsdk:"scope"`
	Mode            string          `tfsdk:"mode"`
	Eligibility     string          `tfsdk:"eligibility"`
	Coverage        string          `tfsdk:"coverage"`
	CoverageState   string          `tfsdk:"coverage_state"`
	Protection      string          `tfsdk:"protection"`
	Reason          string          `tfsdk:"reason"`
	Period          string          `tfsdk:"period"`
	Evidence        string          `tfsdk:"evidence"`
	Stale           bool            `tfsdk:"stale"`
	Blocked         bool            `tfsdk:"blocked"`
	Verified        bool            `tfsdk:"verified"`
	ResetConfirmed  bool            `tfsdk:"reset_confirmed"`
	ControlReady    bool            `tfsdk:"control_ready"`
	Incident        bool            `tfsdk:"incident"`
	CutoffPercent   types.Int64     `tfsdk:"cutoff_percent"`
	UsagePercent    types.Int64     `tfsdk:"usage_percent"`
	ForecastPercent types.Int64     `tfsdk:"forecast_percent"`
	UsageExact      types.String    `tfsdk:"usage_percent_exact"`
	ForecastExact   types.String    `tfsdk:"forecast_percent_exact"`
	EvidenceAt      types.Int64     `tfsdk:"evidence_at"`
	NextCheck       types.Int64     `tfsdk:"next_check"`
	Holds           []string        `tfsdk:"holds"`
	Warnings        []string        `tfsdk:"warnings"`
	Meters          []observedMeter `tfsdk:"meters"`
}

func (*statusLookup) Metadata(_ context.Context, q datasource.MetadataRequest, r *datasource.MetadataResponse) {
	r.TypeName = q.ProviderTypeName + "_registration_status"
}

func (*statusLookup) Schema(_ context.Context, _ datasource.SchemaRequest, r *datasource.SchemaResponse) {
	fields := map[string]schema.Attribute{"id": schema.StringAttribute{Required: true}}
	for _, k := range []string{"template_id", "availability", "scope", "mode", "eligibility", "coverage", "coverage_state", "protection", "reason", "period", "evidence", "usage_percent_exact", "forecast_percent_exact"} {
		fields[k] = schema.StringAttribute{Computed: true}
	}
	for _, k := range []string{"stale", "blocked", "verified", "reset_confirmed", "control_ready", "incident", "inventory_complete"} {
		fields[k] = schema.BoolAttribute{Computed: true}
	}
	for _, k := range []string{"cutoff_percent", "usage_percent", "forecast_percent", "evidence_at", "next_check", "inventory_checked"} {
		fields[k] = schema.Int64Attribute{Computed: true}
	}
	for _, k := range []string{"holds", "warnings", "inventory_targets", "inventory_exempt"} {
		fields[k] = schema.ListAttribute{Computed: true, ElementType: types.StringType}
	}
	meterFields := map[string]schema.Attribute{}
	for _, k := range []string{"id", "label", "unit", "period", "used_exact", "allowance_exact", "remaining_exact", "forecast_exact", "committed_exact"} {
		meterFields[k] = schema.StringAttribute{Computed: true}
	}
	for _, k := range []string{"used", "allowance", "remaining", "forecast", "committed", "measured_at"} {
		meterFields[k] = schema.Int64Attribute{Computed: true}
	}
	fields["meters"] = schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: meterFields}}
	r.Schema = schema.Schema{Description: "Read a registration’s observed FinOps state without changing the registration or any cloud controls.", Attributes: fields}
}

func (m *statusLookup) Read(ctx context.Context, q datasource.ReadRequest, r *datasource.ReadResponse) {
	var id types.String
	r.Diagnostics.Append(q.Config.GetAttribute(ctx, path.Root("id"), &id)...)
	if r.Diagnostics.HasError() {
		return
	}
	if !validServiceID(id.ValueString()) {
		r.Diagnostics.AddAttributeError(path.Root("id"), "Invalid registration ID", "Supply the registered workload ID.")
		return
	}
	status, err := m.api.GetStatus(ctx, id.ValueString())
	if errors.Is(err, wire.ErrAbsent) {
		r.Diagnostics.AddError("Registration status unavailable", fmt.Sprintf("Registration %q is absent or outside the token scope.", id.ValueString()))
		return
	}
	if err != nil {
		r.Diagnostics.AddError("Cannot read registration status", err.Error())
		return
	}
	if status.Id != id.ValueString() {
		r.Diagnostics.AddError("Invalid registration status", "The controller returned a different registration ID.")
		return
	}
	out := readRegistrationStatus(status)
	r.Diagnostics.Append(r.State.Set(ctx, &out)...)
}

func readRegistrationStatus(s wire.RegistrationStatus) registrationStatus {
	out := registrationStatus{
		InventoryTargets: append([]string{}, s.InventoryTargets...), InventoryExempt: append([]string{}, s.InventoryExempt...),
		InventoryChecked: nonzeroInt(s.InventoryChecked), InventoryComplete: s.InventoryComplete,
		ID: types.StringValue(s.Id), TemplateID: s.TemplateId, Scope: s.Scope, Mode: s.Mode,
		Availability: s.Availability, Eligibility: s.Eligibility, Coverage: s.Coverage, CoverageState: s.CoverageState,
		Protection: s.Protection, Reason: s.Reason, Stale: s.Stale, Blocked: s.Blocked,
		Verified: s.Verified, ResetConfirmed: s.ResetConfirmed, ControlReady: s.ControlReady, Incident: s.Incident,
		Holds: append([]string{}, s.Holds...), Warnings: append([]string{}, s.Warnings...), Meters: []observedMeter{},
		Period: s.Period, Evidence: s.Evidence, EvidenceAt: nonzeroInt(s.EvidenceAt), NextCheck: nonzeroInt(s.NextCheck),
		CutoffPercent: nonzeroInt(s.CutoffPercent),
		UsagePercent:  exactInteger(s.UsagePercent), UsageExact: exactString(s.UsagePercent),
		ForecastPercent: exactInteger(s.ForecastPercent), ForecastExact: exactString(s.ForecastPercent),
	}
	for _, meter := range s.Meters {
		out.Meters = append(out.Meters, observedMeter{
			ID: meter.Id, Label: meter.Label, Unit: meter.Unit, Period: meter.Period, MeasuredAt: nonzeroInt(meter.MeasuredAt),
			Used: exactInteger(meter.Used), UsedExact: exactString(meter.Used),
			Allowance: exactInteger(meter.Allowance), AllowanceExact: exactString(meter.Allowance),
			Remaining: exactInteger(meter.Remaining), RemainingExact: exactString(meter.Remaining),
			Forecast: exactInteger(meter.Forecast), ForecastExact: exactString(meter.Forecast),
			Committed: exactInteger(meter.Committed), CommittedExact: exactString(meter.Committed),
		})
	}
	return out
}

func nonzeroInt(value int64) types.Int64 {
	if value == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(value)
}

func exactString(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}

func exactInteger(value string) types.Int64 {
	number, ok := new(big.Rat).SetString(value)
	if !ok || !number.IsInt() || !number.Num().IsInt64() {
		return types.Int64Null()
	}
	return types.Int64Value(number.Num().Int64())
}
