// Compiled only in a disposable copy of the paired controller's build stage.
// The real REST server owns binding, enrollment, revisions and status. Only
// persistence and the cloud observation are replaced by test fixtures.
package server

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rodrigo-morais/rm-finops-controller/internal/app"
	c "github.com/rodrigo-morais/rm-finops-controller/internal/domain"
)

type terraformInventoryStore struct{ s *app.State }

func (a *terraformInventoryStore) Load() (*app.State, error) { return a.s, nil }
func (a *terraformInventoryStore) Save(s *app.State) error   { a.s = s; return nil }

func TestActiveInventoryPair(t *testing.T) {
	st := app.New(false, "")
	raw, e := os.ReadFile("../engineacceptance/testdata/authored.json")
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	st.Templates["northwind.example-events"] = c.Template{Id: "northwind.example-events", Provider: "northwind", Version: 1, Definition: string(raw)}
	st.Tokens["pair"] = app.Token{Info: c.Access{Id: "pair", User: c.User{Id: "pair", Role: "admin", Scope: "global"}, Expires: now.Add(time.Hour).Unix(), Terraform: true}, Digest: app.Hash("pair.local")}
	server := &Server{Engine: app.Engine{Store: &terraformInventoryStore{st}, Now: func() time.Time { return now }, CollectRegistered: func(_ context.Context, tpl c.Template, r c.Registration, _ time.Time) (app.RegisteredObservation, error) {
		if r.Inventory == nil || !r.Inventory.Valid() || r.Inventory.LocationToken != "marker" {
			t.Error("wrong wire payload")
		}
		return app.RegisteredObservation{EmptyInventory: true}, nil
	}}}
	ts := httptest.NewServer(server)
	defer ts.Close()
	tmp := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(tmp, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	info, err := exec.Command("/provider", "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	version := strings.TrimPrefix(strings.TrimSpace(string(info)), "terraform-provider-rmfinops ")
	mirror := tmp + "/mirror"
	bin := mirror + "/registry.terraform.io/rodrigo-morais/rmfinops/" + version + "/linux_" + runtime.GOARCH
	if e := os.MkdirAll(bin, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("/provider", filepath.Join(bin, "terraform-provider-rmfinops_v"+version)); e != nil {
		t.Fatal(e)
	}
	write(".terraformrc", "provider_installation {\n filesystem_mirror {\npath = \""+mirror+"\"\n}\n}\n")
	fixture, err := os.ReadFile("testdata/inventory.tf")
	if err != nil {
		t.Fatal(err)
	}
	code := string(fixture)
	tf := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "/usr/local/bin/terraform", append(args, "-no-color")...)
		cmd.Dir = tmp
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + tmp, "CHECKPOINT_DISABLE=1", "TF_CLI_CONFIG_FILE=" + tmp + "/.terraformrc", "RM_FINOPS_CONTROLLER_URL=" + ts.URL, "RM_FINOPS_CONTROLLER_API_TOKEN=pair.local"}
		if data, err := cmd.CombinedOutput(); err != nil {
			if len(data) > 1000 {
				data = data[len(data)-1000:]
			}
			t.Fatalf("%v %v %s", args, err, data)
		}
	}
	write("main.tf", code)
	tf("init", "-input=false")
	tf("apply", "-auto-approve")
	tf("plan", "-detailed-exitcode")
	if it := st.Entries["shared"]; it == nil || it.Registered == nil || !it.Registered.WaitingForInventory || it.Status.ControlReady || it.Config.ControlTarget != c.InventoryTarget || it.Config.Inventory.Includes("eu|second") || !it.Config.Inventory.Includes("eu|new") {
		t.Fatal("protection scope")
	}
	// Import must preserve remote ownership, the watch and all selectors.
	tf("state", "rm", "rmfinops_registration.test")
	tf("import", "rmfinops_registration.test", "shared")
	tf("plan", "-detailed-exitcode")
	// An exception edit keeps the binding, but changing protection to
	// observation must replace the registration.
	code = strings.Replace(code, "[\"eu|second\"]", "[]", 1)
	write("main.tf", code)
	tf("apply", "-auto-approve")
	if it := st.Entries["shared"]; it == nil || it.Config.Version != 2 || !it.Config.Inventory.Includes("eu|second") {
		t.Fatal("exceptions")
	}
	tf("plan", "-detailed-exitcode")
	code = strings.Replace(code, "exceptions = []", "protect_all = false", 1)
	write("main.tf", code)
	tf("apply", "-auto-approve")
	if it := st.Entries["shared"]; it == nil || it.Config.Version != 1 || it.Config.ControlTarget != "" || it.Config.Inventory == nil {
		t.Fatal("monitor scope")
	}
	tf("plan", "-detailed-exitcode")
	tf("destroy", "-auto-approve")
	if len(st.Entries) != 0 {
		t.Fatal("destroy")
	}
}
