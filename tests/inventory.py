"""Offline Terraform CLI contract tests. The controller's demo mode rejects inventory."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import subprocess
import tempfile
import threading
from urllib.parse import unquote


def check_inventory(env, services):
    saved = {}
    observed = dict(inventoryComplete=True, inventoryChecked=1234,
                    inventoryTargets=["eu|first", "eu|second"], inventoryExempt=["eu|second"])

    class Fixture(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def respond(self, obj, code=200):
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps(obj).encode())

        def handle_request(self):
            assert self.headers["Authorization"] == "Bearer offline"
            assert self.headers["X-RM-Owner"] == "terraform"
            prefix, kind, key = self.path.rsplit("/", 2)
            key = unquote(key)
            assert prefix == "/api/v1"
            item = saved.get(key)
            if self.command == "GET" and not item:
                return self.respond({}, 404)
            if kind == "status" and self.command == "GET":
                return self.respond(dict(id=key, templateId=item["templateId"], **observed))
            assert kind == "registrations"
            if self.command == "PUT":
                fields = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                assert fields["id"] == key
                assert not fields["discovery"]
                assert fields["version"] == (item["version"] if item else 0)
                assert not item or fields["controlTarget"] == item["controlTarget"]
                fields["owner"] = "terraform"
                fields["version"] += 1
                saved[key] = fields
            if self.command == "DELETE":
                assert self.headers["If-Match"] == '"%d"' % item["version"]
                del saved[key]
                return self.respond({})
            return self.respond(saved[key])

        do_PUT = do_GET = do_DELETE = handle_request

    class LocalServer(ThreadingHTTPServer):
        request_queue_size = 50

    with LocalServer(("127.0.0.1", 0), Fixture) as server, tempfile.TemporaryDirectory() as work:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        offline = dict(env, RM_FINOPS_CONTROLLER_URL=f"http://127.0.0.1:{server.server_port}",
                       RM_FINOPS_CONTROLLER_API_TOKEN="offline")
        folder = Path(work)

        def tf(*args, expected=0):
            p = subprocess.run(["terraform", *args, "-no-color"], env=offline,
                               cwd=folder, capture_output=True, text=True, timeout=180)
            assert p.returncode == expected, (args, p.returncode, p.stderr[-1800:], p.stdout[-800:])
            return p.stdout

        def apply():
            tf("apply", "-input=false", "-auto-approve")

        def state(kind, mode):
            resources = json.loads((folder / "terraform.tfstate").read_text())["resources"]
            return next(r for r in resources if r["type"] == kind and r["mode"] == mode)["instances"][0]["attributes"]

        def write(body):
            (folder / "main.tf").write_text(body)

        template = (Path(__file__).parent / "testdata/inventory.tf").read_text()
        header = template.split('resource "rmfinops_registration"', 1)[0]
        try:
            write(template)
            tf("init", "-input=false")
            tf("validate")
            apply()
            expected = dict(url="https://{region}.example.invalid/resources", rows="items",
                            key="metadata.name", pagination="cursor", next="paging.next", parameter="after",
                            resourcePattern="{region}/{target}", basename=True, exceptions=["eu|second"],
                            locationURL="https://example.invalid/locations", locationMethod="POST",
                            locations="regions", locationKey="code", locationStatus="status",
                            includedStatuses="active,enabled", locationService="directory",
                            locationRegion="global", locationToken="marker")
            assert saved["shared"]["inventory"] == expected
            assert saved["shared"]["controlTarget"] == "@inventory"
            managed = state("rmfinops_registration", "managed")
            assert managed["inventory"]["protect_all"] is True
            assert state("rmfinops_registration", "data")["inventory"] == managed["inventory"]
            status = state("rmfinops_registration_status", "data")
            assert status["inventory_complete"] and status["inventory_checked"] == 1234
            assert status["inventory_targets"] == observed["inventoryTargets"]
            assert status["inventory_exempt"] == observed["inventoryExempt"]
            tf("plan", "-detailed-exitcode")
            tf("state", "rm", "rmfinops_registration.test")
            saved["shared"]["owner"] = "app"
            tf("import", "rmfinops_registration.test", "shared", expected=1)
            saved["shared"]["owner"] = "terraform"
            tf("import", "rmfinops_registration.test", "shared")
            tf("plan", "-detailed-exitcode")
            saved["shared"]["inventory"]["exceptions"] = ["eu|first"]
            saved["shared"]["version"] += 1
            tf("plan", "-detailed-exitcode", expected=2)
            apply()
            assert saved["shared"]["inventory"] == expected and saved["shared"]["version"] == 3
            observed.update(inventoryComplete=False, inventoryChecked=0, inventoryExempt=[],
                            inventoryTargets=["eu|first", "eu|second", "eu|new"],
                            warnings=["Inventory overdue"])
            write(template.replace('["eu|second"]', '[]'))
            apply()
            assert saved["shared"]["inventory"]["exceptions"] == [] and saved["shared"]["version"] == 4
            status = state("rmfinops_registration_status", "data")
            assert not status["inventory_complete"] and status["inventory_checked"] is None
            assert status["inventory_targets"] == observed["inventoryTargets"] and not status["inventory_exempt"]
            assert status["warnings"] == observed["warnings"]
            observed.update(inventoryComplete=True, inventoryChecked=1500, warnings=[],
                            inventoryTargets=["eu|first", "eu|second", "eu|new", "us|another"])
            tf("plan", "-detailed-exitcode")
            assert saved["shared"]["version"] == 4
            write(template.replace('["eu|second"]', '["*"]'))
            tf("validate", expected=1)
            write(template.replace('exceptions = ["eu|second"]', 'protect_all = false'))
            assert "must be replaced" in tf("plan", "-detailed-exitcode", expected=2)
            apply()
            assert saved["shared"]["controlTarget"] == ""
            tf("plan", "-detailed-exitcode")
            write(template)
            assert "must be replaced" in tf("plan", "-detailed-exitcode", expected=2)
            apply()
            assert saved["shared"]["controlTarget"] == "@inventory"
            # Removing the inventory must clear its reserved scope as well.
            prefix, inventory = template.split("  inventory = {", 1)
            suffix = inventory[inventory.index("\n}"):]
            write(prefix + suffix)
            assert "must be replaced" in tf("plan", "-detailed-exitcode", expected=2)
            apply()
            assert "inventory" not in saved["shared"] and saved["shared"]["controlTarget"] == ""
            tf("plan", "-detailed-exitcode")
            single = prefix + '  restriction_target = "writer"' + suffix
            write(single.replace('"writer"', '"@inventory"'))
            tf("validate", expected=1)
            write(single)
            apply()
            assert saved["shared"]["controlTarget"] == "writer"
            write(template)
            assert "must be replaced" in tf("plan", "-detailed-exitcode", expected=2)
            apply()
            assert saved["shared"]["controlTarget"] == "@inventory"
            tf("destroy", "-auto-approve")
            assert not saved
            print("PASS · inventory import, exact exceptions, revision, drift, status, scope replacement and destroy")

            # Real catalog IDs, synthetic endpoints. Test the provider contract
            # independently of individual accounts' authorization or evidence.
            ids = {f"r{i}": name for i, name in enumerate(sorted(services))}
            write(header + '''
resource "rmfinops_registration" "all" {
  for_each = %s
  id = each.key
  template_id = each.value
  account = "tenant"
  inventory = {
    url = "https://example.invalid/resources"
    rows = "items"
    key = "id"
  }
}
''' % json.dumps(ids))
            apply()
            assert {k: v["templateId"] for k, v in saved.items()} == ids
            for item in saved.values():
                assert item["controlTarget"] == "@inventory"
                assert item["inventory"] == dict(url="https://example.invalid/resources", rows="items", key="id",
                                                 pagination="none", next="", parameter="", resourcePattern="",
                                                 basename=False, exceptions=[])
            tf("plan", "-detailed-exitcode")
            print(f"PASS · same inventory payload and empty second plan for {len(saved)} catalog IDs")
        finally:
            server.shutdown()
            thread.join()
