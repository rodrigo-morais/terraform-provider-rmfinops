package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestExampleInheritsControllerEligibility(t *testing.T) {
	data, err := os.ReadFile("examples/local/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var service struct {
		Eligibility struct {
			Guards struct{ Accept map[string]json.RawMessage }
		}
		Execution struct{ Require, Numeric []string }
	}
	if err := json.Unmarshal(data, &service); err != nil {
		t.Fatal(err)
	}
	if a := service.Eligibility.Guards.Accept; len(a) != 1 || a["plan"] == nil {
		t.Fatalf("expected just the plan comparison, found %d rules", len(a))
	}
	for _, name := range append(service.Execution.Require, service.Execution.Numeric...) {
		if name == "no-overlap" || name == "complete-window" {
			t.Fatalf("controller owns %s", name)
		}
	}
}

func TestExampleDelegatesRequestAndControlPolicy(t *testing.T) {
	raw, err := os.ReadFile("examples/local/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err = json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if ex := d["execution"].(map[string]any); len(ex) != 1 || ex["version"] != float64(2) {
		t.Fatal("example still embeds controller execution rules")
	}
	var visit func(any)
	visit = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				visit(e)
			}
		case map[string]any:
			for name, e := range x {
				switch name {
				case "conditions", "observationPolicy", "requiresEvidence", "owned-hold", "manual-hold", "conflicting-hold":
					t.Errorf("repeated controller field %s", name)
				}
				visit(e)
			}
		}
	}
	visit(d)
}

func TestExampleReferencesSharedTransportAndMeterFields(t *testing.T) {
	raw, err := os.ReadFile("examples/local/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	c := d["control"].(map[string]any)
	common, _ := c["sharedRequest"].(map[string]any)
	if common["endpoint"] == nil || common["credentialRef"] == nil {
		t.Fatal("no shared binding")
	}
	for _, key := range []string{"inspect", "restrict", "verify", "restore"} {
		op := c[key].(map[string]any)
		if op["endpoint"] != nil || op["credentialRef"] != nil || op["id"] == key {
			t.Fatal("repeated binding", key)
		}
	}
	meter := d["measurement"].(map[string]any)["meters"].([]any)[0].(map[string]any)
	if meter["sourceField"] != "writes" || meter["sourceSelector"] != nil || meter["unit"] != nil || meter["period"] != nil {
		t.Fatal("repeated meter metadata")
	}
}

func TestExampleLeavesGroupingToThePipeline(t *testing.T) {
	raw, err := os.ReadFile("examples/local/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct{ Measurement map[string]json.RawMessage }
	if err = json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Measurement["aggregation"]; ok {
		t.Fatal("scope and period already partition the meter")
	}
	var meters []struct{ Pipeline []struct{ Op string } }
	if err = json.Unmarshal(d.Measurement["meters"], &meters); err != nil || len(meters) != 1 || len(meters[0].Pipeline) != 1 || meters[0].Pipeline[0].Op != "sum" {
		t.Fatal("preserve the workspace write sum")
	}
}

func TestExampleNamesOnlyItsRestoreCondition(t *testing.T) {
	raw, err := os.ReadFile("examples/local/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Control struct {
			Restore struct {
				ReleaseOn []string
				Guards    map[string]any
			}
		}
	}
	if err = json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	op := d.Control.Restore
	if len(op.ReleaseOn) != 1 || op.ReleaseOn[0] != "renewal-confirmed" || op.Guards != nil {
		t.Fatal("restore requires a confirmed renewal and controller safeguards")
	}
}

func TestExampleUsesReusableComponents(t *testing.T) {
	raw, err := os.ReadFile("examples/local/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err = json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if d["composition"] != float64(1) {
		t.Fatal("example still inlines every operation")
	}
	for _, key := range []string{"inputs", "measurement", "control"} {
		section, _ := json.Marshal(d[key])
		if !strings.Contains(string(section), `"$use"`) {
			t.Errorf("%s still verbose", key)
		}
	}
}

// The paired test checks expanded semantics against the real controller;
// provider unit tests must not carry a second copy of its component library.
func checkEffectiveExample(t *testing.T, raw json.RawMessage) {
	t.Helper()
	var err error

	{
		var d struct {
			Measurement struct {
				Requests []struct {
					Guards struct{ Accept struct{ Evidence []string } }
				}
			}
		}
		if err = json.Unmarshal(raw, &d); err != nil {
			t.Fatal(err)
		}
		got := d.Measurement.Requests[0].Guards.Accept.Evidence
		if len(got) != 2 || got[0] != "no-duplicate-rows" || got[1] != "no-truncation" {
			t.Fatalf("missing evidence requirements: %v", got)
		}
	}

	{
		var d struct {
			Measurement struct{ Scope, Reset, Freshness map[string]any }
		}
		var registration map[string]json.RawMessage
		if err = json.Unmarshal(raw, &registration); err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(registration["measurement"], &d.Measurement); err != nil {
			t.Fatal(err)
		}
		m := d.Measurement
		if m.Scope["kind"] != nil || len(m.Scope["fields"].([]any)) != 1 || m.Scope["fields"].([]any)[0] != "workspace" {
			t.Fatal("declare workspace once as scope")
		}
		if m.Reset["kind"] != nil || m.Reset["sourceRequest"] != nil || m.Reset["sourceField"] != "period" || m.Freshness["observedRequest"] != nil || m.Freshness["observedField"] != "observed" || m.Freshness["maxAgeSeconds"] != float64(300) {
			t.Fatal("keep evidence bindings, inherit the single source and calendar")
		}
		var c struct {
			Inspect, Verify struct{ SelectorRefs map[string]string }
		}
		if err = json.Unmarshal(registration["control"], &c); err != nil {
			t.Fatal(err)
		}
		if c.Inspect.SelectorRefs["priorState"] != "state" || c.Verify.SelectorRefs["restricted"] != "inspect.state" {
			t.Fatal("duplicate response paths")
		}
	}

}
func TestSourceKeepsCounterAndGateBindings(t *testing.T) {
	b, err := os.ReadFile("examples/local/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err = json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	m := d["measurement"].(map[string]any)
	if m["$use"] != "counter.clock" || m["requests"].([]any)[0].(map[string]any)["$use"] != "read.paged" {
		t.Fatal("missing clock or pagination checks")
	}
	for _, phase := range []string{"inspect", "verify", "restrict", "restore"} {
		if d["control"].(map[string]any)[phase].(map[string]any)["$use"] != "gate."+phase {
			t.Fatal(phase)
		}
	}
}
