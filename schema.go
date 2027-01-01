package main

import (
	"context"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	ds "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	c "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

type managed struct {
	kind string
	api  *c.Client
}
type lookup struct{ managed }

var kinds = []string{"account", "template", "policy", "registration", "settings"}

func (*rmProvider) DataSources(context.Context) []func() datasource.DataSource {
	var list []func() datasource.DataSource
	for _, k := range kinds {
		list = append(list, func() datasource.DataSource { return &lookup{managed{kind: k}} })
	}
	list = append(list,
		func() datasource.DataSource { return &catalogLookup{} },
		func() datasource.DataSource { return &statusLookup{} },
	)
	return list
}
func (*rmProvider) Resources(context.Context) []func() resource.Resource {
	var list []func() resource.Resource
	for _, k := range kinds {
		list = append(list, func() resource.Resource { return &managed{kind: k} })
	}
	return append(list, func() resource.Resource { return &serviceResource{} })
}
func (m *managed) Metadata(_ context.Context, q resource.MetadataRequest, r *resource.MetadataResponse) {
	r.TypeName = q.ProviderTypeName + "_" + m.kind
}
func (m *lookup) Metadata(_ context.Context, q datasource.MetadataRequest, r *datasource.MetadataResponse) {
	r.TypeName = q.ProviderTypeName + "_" + m.kind
}
func (m *managed) Configure(_ context.Context, q resource.ConfigureRequest, r *resource.ConfigureResponse) {
	if q.ProviderData != nil {
		var ok bool
		m.api, ok = q.ProviderData.(*c.Client)
		if !ok {
			r.Diagnostics.AddError("Invalid controller", "Client configuration failed.")
		}
	}
}
func (m *lookup) Configure(_ context.Context, q datasource.ConfigureRequest, r *datasource.ConfigureResponse) {
	if q.ProviderData != nil {
		var ok bool
		m.api, ok = q.ProviderData.(*c.Client)
		if !ok {
			r.Diagnostics.AddError("Invalid controller", "Client configuration failed.")
		}
	}
}

// Each field declares the REST wire name and the Terraform plan behavior.
// No provider-specific resource types or service enums are needed.
type field struct{ wire, mode string }

func fields(kind string) map[string]field {
	f := map[string]field{"id": {"id", "fixed"}, "owner": {"owner", "output"}, "revision": {"version", "numberOutput"}}
	switch kind {
	case "account":
		f["cloud_provider"] = field{"provider", "fixed"}
		for k, v := range map[string]string{"project": "project", "label": "label", "monitor_ref": "monitorRef", "control_ref": "controlRef"} {
			f[k] = field{v, "optional"}
		}
	case "policy":
		f["mode"] = field{"mode", "required"}
		f["limit_percent"] = field{"limit", "number"}
		f["fail_closed"] = field{"failClosed", "bool"}
		f["manual_recovery"] = field{"manualRecovery", "flag"}
		f["require_full_coverage"] = field{"requireFullCoverage", "flag"}
	case "registration":
		f["template_id"] = field{"templateId", "fixed"}
		f["discovery"] = field{"discovery", "flag"}
		f["inventory"] = field{"inventory", "inventory"}
		f["inputs"] = field{"inputs", "inputValues"}
		f["account"] = field{"account", "inheritedFixed"}
		f["account_id"] = field{"accountId", "optionalFixed"}
		f["restriction_target"] = field{"controlTarget", "inheritedFixed"}
		for k, v := range map[string]string{"monitor_ref": "monitorRef", "control_ref": "controlRef"} {
			f[k] = field{v, "inherited"}
		}
		for k, v := range map[string]string{"scope": "scope", "cloud_provider": "provider", "service": "service"} {
			f[k] = field{v, "output"}
		}
		f["label"] = field{"label", "optional"}
		f["eligibility_until"] = field{"eligibilityUntil", "optional"}
		f["offer_kind"] = field{"offerKind", "optional"}
		f["offer_evidence"] = field{"offerEvidence", "optional"}
	case "template":
		f["metrics"] = field{"metrics", "metrics"}
		f["inputs"] = field{"inputs", "inputDefinitions"}
		f["credential_mode"] = field{"credentialMode", "output"}
		f["evidence_kinds"] = field{"evidenceKinds", "optionalStrings"}
		for name, wire := range map[string]string{"availability": "availability", "offer_terms": "offerTerms", "measurement": "measure", "decision": "decision", "recovery": "recovery"} {
			f[name] = field{wire, "output"}
		}
		for k, v := range map[string]string{"cloud_provider": "provider", "service": "service", "scope": "scope"} {
			f[k] = field{v, "fixed"}
		}
		for _, k := range []string{"name", "period", "connector", "auth", "expires"} {
			f[k] = field{k, "required"}
		}
		for k, v := range map[string]string{"resource_type": "resourceType", "notice": "notice", "source": "source", "read_path": "readPath", "observed_path": "observedPath", "stop_path": "stopPath", "resume_path": "resumePath", "inspect_path": "inspectPath", "state_path": "statePath", "blocked_value": "blockedValue", "active_value": "activeValue", "action_method": "actionMethod", "action": "action", "target": "target", "control_notice": "controlNotice", "verified": "verified", "regions": "regions", "next_path": "nextPath", "items_path": "itemsPath", "reset_path": "resetPath", "method": "method", "body": "body"} {
			f[k] = field{v, "optional"}
		}
	case "settings":
		for key, wire := range map[string]string{
			"heartbeat_minutes": "heartbeatMinutes", "detail_days": "detailDays", "daily_months": "dailyMonths",
			"monthly_months": "monthlyMonths", "action_months": "actionMonths", "notification_days": "notificationDays",
			"audit_months": "auditMonths", "stale_minutes": "staleMinutes", "normal_minutes": "normalMinutes",
			"from55_minutes": "from55Minutes", "from65_minutes": "from65Minutes", "from70_minutes": "from70Minutes",
			"retries": "retries", "retry_minutes": "retryMinutes", "session_minutes": "sessionMinutes",
			"discovery_minutes": "discoveryMinutes", "repeat_minutes": "repeatMinutes", "propagation_seconds": "propagationSeconds",
		} {
			f[key] = field{wire, "number"}
		}
		f["heartbeat_ref"] = field{"heartbeatRef", "optional"}
		f["separate_credentials"] = field{"separateCredentials", "bool"}
		for _, k := range []string{"webhooks", "smtp", "escalation"} {
			f[k] = field{k, "strings"}
		}
	}
	return f
}

var metricKeys = []string{"id", "label", "unit", "query"}

func (m *managed) Schema(_ context.Context, _ resource.SchemaRequest, r *resource.SchemaResponse) {
	r.Schema = m.resourceSchema(fields(m.kind))
	if m.kind == "policy" || m.kind == "template" {
		r.Schema.Version = 1
	}
	if m.kind == "registration" {
		r.Schema.Version = 4
	}
}

func (m *managed) resourceSchema(metadata map[string]field) schema.Schema {
	a := map[string]schema.Attribute{}
	for k, v := range metadata {
		switch v.mode {
		case "inventory":
			a[k] = inventorySchema()
		case "strings":
			a[k] = schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: listdefault.StaticValue(types.ListValueMust(types.StringType, nil))}
		case "optionalStrings":
			a[k] = schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType}
		case "inputValues":
			a[k] = schema.MapAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Description: "Values keyed by the service's input declarations. Supply references for credentials. The catalog exposes eligible linked-account defaults through account_binding. Encode objects and arrays as JSON and legacy lists as comma-separated strings.",
				Default:     mapdefault.StaticValue(types.MapValueMust(types.StringType, nil)),
			}
		case "inputDefinitions":
			a[k] = resourceInputDefinitions()
		case "metrics":
			attrs := map[string]schema.Attribute{"allowance": schema.Int64Attribute{Required: true}}
			for _, key := range metricKeys {
				attrs[key] = schema.StringAttribute{Required: true}
			}
			a[k] = schema.ListNestedAttribute{Required: true, NestedObject: schema.NestedAttributeObject{Attributes: attrs}}
		case "number", "numberOutput":
			a[k] = schema.Int64Attribute{Computed: v.mode == "numberOutput", Required: v.mode == "number"}
		case "bool":
			a[k] = schema.BoolAttribute{Required: true}
		case "flag":
			flag := schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)}
			if k == "discovery" {
				flag.Description = "Legacy discovery flag. Use inventory for automatic discovery on registry services."
			}
			a[k] = flag
		default:
			x := schema.StringAttribute{Required: v.mode == "fixed" || v.mode == "required"}
			if !x.Required {
				x.Computed = true
				x.Optional = v.mode != "output"
				if x.Optional && v.mode != "inherited" && v.mode != "inheritedFixed" {
					x.Default = stringdefault.StaticString("")
				}
			}
			if v.mode == "fixed" || v.mode == "optionalFixed" {
				x.PlanModifiers = []planmodifier.String{stringplanmodifier.RequiresReplace()}
			}
			if v.mode == "inheritedFixed" {
				x.PlanModifiers = []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured()}
			}
			if m.kind == "registration" && k == "account" {
				x.Description = "Account scope for a standalone registration. The controller also derives it from account_id or inputs.account."
			}
			if m.kind == "registration" && k == "restriction_target" {
				x.Description = "Resource identity for a potential restriction. Control requires independent authorization in the controller."
			}
			a[k] = x
		}
	}
	return schema.Schema{Attributes: a, Description: "Manages controller " + m.kind + " configuration. Runtime holds remain under controller authority."}
}
func (m *lookup) Schema(_ context.Context, _ datasource.SchemaRequest, r *datasource.SchemaResponse) {
	a := map[string]ds.Attribute{}
	for k, v := range fields(m.kind) {
		switch v.mode {
		case "inventory":
			a[k] = ds.ObjectAttribute{Computed: true, AttributeTypes: inventoryTypes()}
		case "strings", "optionalStrings":
			a[k] = ds.ListAttribute{Computed: true, ElementType: types.StringType}
		case "inputValues":
			a[k] = ds.MapAttribute{Computed: true, ElementType: types.StringType}
		case "inputDefinitions":
			a[k] = readOnlyInputDefinitions()
		case "metrics":
			attrs := map[string]ds.Attribute{"allowance": ds.Int64Attribute{Computed: true}}
			for _, key := range metricKeys {
				attrs[key] = ds.StringAttribute{Computed: true}
			}
			a[k] = ds.ListNestedAttribute{Computed: true, NestedObject: ds.NestedAttributeObject{Attributes: attrs}}
		case "number", "numberOutput":
			a[k] = ds.Int64Attribute{Computed: true}
		case "bool", "flag":
			a[k] = ds.BoolAttribute{Computed: true}
		default:
			a[k] = ds.StringAttribute{Required: k == "id", Computed: k != "id"}
		}
	}
	r.Schema = ds.Schema{Attributes: a, Description: "Read a controller " + m.kind + " without transferring configuration ownership."}
}
