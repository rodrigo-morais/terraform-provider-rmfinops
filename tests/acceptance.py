"""Pair local Terraform and controller binaries in an offline demo container."""
import datetime
from decimal import Decimal
import http.cookiejar
import json
import os
from pathlib import Path
import platform
import re
import runpy
import secrets
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

root = Path(__file__).resolve().parents[1]
example = root / "examples/local"
with tempfile.TemporaryDirectory() as work:
    folder = Path(work)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    origin = f"http://127.0.0.1:{port}"
    expiry = datetime.datetime.now(datetime.timezone.utc).date() + datetime.timedelta(days=7)
    env = {
        "PATH": os.environ["PATH"],
        "HOME": work,
        "CHECKPOINT_DISABLE": "1",
        "RM_BIND": f"127.0.0.1:{port}",
        "RM_ORIGIN": origin,
        "RM_FINOPS_CONTROLLER_URL": origin,
        "TF_VAR_eligibility_until": expiry.isoformat(),
    }
    mirror = folder / "mirror/registry.terraform.io/rodrigo-morais/rmfinops"
    if archive := os.environ.get("PROVIDER_ARCHIVE"):
        mirror.mkdir(parents=True)
        shutil.copy(archive, mirror)
    else:
        binary = os.environ["PROVIDER_BIN"]
        version = subprocess.check_output([binary, "--version"], text=True).split()[1]
        arch = {"aarch64": "arm64", "x86_64": "amd64"}[platform.machine()]
        unpacked = mirror / version / ("linux_" + arch)
        unpacked.mkdir(parents=True)
        shutil.copy(binary, unpacked / ("terraform-provider-rmfinops_v" + version))
    conf = folder / ".terraformrc"
    conf.write_text(f'provider_installation {{\n  filesystem_mirror {{\n    path = "{folder / "mirror"}"\n  }}\n}}\n')
    env["TF_CLI_CONFIG_FILE"] = str(conf)
    for name in ("main.tf", "service.json"):
        shutil.copy(example / name, folder)
    state_file = folder / "terraform.tfstate"
    service_file = folder / "service.json"
    def renamed(text):
        return text.replace("monitorCredential", "billingReader").replace("controlCredential", "accessManager")
    service_file.write_text(renamed(service_file.read_text()))
    proc = subprocess.Popen([os.environ["CONTROLLER_BIN"], "demo"], cwd=work, env=env)
    try:
        opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar())
        )

        def call(path, body=None, method=None, status=200, token=None):
            headers = {"Content-Type": "application/json", "X-CSRF-Token": csrf}
            if token:
                headers.update(Authorization="Bearer " + token)
                headers["X-RM-Owner"] = "terraform"
            req = urllib.request.Request(
                origin + "/api/v1/" + path,
                None if body is None else json.dumps(body).encode(),
                headers,
                method=method,
            )
            try:
                with opener.open(req, timeout=15) as result:
                    assert status == result.status, (path, result.status, status)
                    return json.load(result)
            except urllib.error.HTTPError as error:
                assert status == error.code, (path, error.code, error.read().decode())

        def terraform(*args, expected=0):
            p = subprocess.run(
                ["terraform", *args, "-no-color"],
                env=env, cwd=work, capture_output=True, text=True,
            )
            assert p.returncode == expected, (args, p.returncode, p.stderr[-3000:], p.stdout[-1200:])
            return p

        def apply():
            terraform("apply", "-input=false", "-auto-approve")

        def clean():
            terraform("plan", "-input=false", "-detailed-exitcode")

        def saved():
            return json.loads(state_file.read_text())

        def get_state(kind, name, mode="managed"):
            entry = next(r for r in saved()["resources"] if (r["type"], r["name"], r["mode"]) == (kind, name, mode))
            return entry["instances"][0]["attributes"]

        def status(id):
            return call("status/" + id)

        def simulate(used, problem=""):
            call("simulate", dict(registrationId="custom", readings=[dict(id="writes", used=used)], problem=problem))

        def act(command):
            body = dict(command=command, ids=["custom"])
            body["confirm"] = call("preview", body)["confirmation"]
            assert call("actions", body)["ok"]

        csrf = ""
        for _ in range(100):
            try:
                if call("session")["setup"]:
                    break
            except OSError:
                time.sleep(0.1)
        else:
            raise RuntimeError("The controller did not enter setup mode")
        ident = call(
            "setup",
            dict(id="tester", password=secrets.token_urlsafe(24), code=(folder / "controller.db.setup").read_text()),
        )
        csrf = ident["csrf"]
        token = call("tokens", dict(user=dict(id="terraform", role="admin", scope="global"), days=1, terraform=True))["token"]
        env["RM_FINOPS_CONTROLLER_API_TOKEN"] = token
        settings = call("settings")
        call("ownership", dict(kind="settings", id="global", owner="terraform"))
        setting_attrs = [
            f"  {re.sub(r'([A-Z])', lambda m: '_' + m[0].lower(), key)} = {json.dumps(value)}"
            for key, value in settings.items()
            if key not in {"version", "owner"}
        ]
        (folder / "settings.tf").write_text(
            'resource "rmfinops_settings" "shared" {\n  id = "global"\n' + "\n".join(setting_attrs) + "\n}\n"
        )
        (folder / "catalog-parity.tf").write_text(
            'data "rmfinops_catalog" "all" {\n  depends_on = [rmfinops_service.example]\n}\n'
            + "\n".join(
                f'data "rmfinops_catalog" "parity_{provider}" {{\n  cloud_provider = "{provider}"\n}}'
                for provider in ("gcp", "aws", "azure", "cloudflare")
            )
        )
        terraform("fmt")
        terraform("init", "-input=false")
        terraform("validate")
        apply()
        clean()
        terraform("fmt", "-check")
        assert token not in state_file.read_text()
        assert call("registrations/queue")["owner"] == "terraform"
        assert call("settings")["owner"] == "terraform"
        print("PASS · seeded service enrollment, Terraform settings ownership and empty plan")

        registry = call("services")["services"]
        records = {row["id"]: call("services/" + row["id"]) for row in registry}
        details = {key: record["definition"] for key, record in records.items()}
        all_rows = get_state("rmfinops_catalog", "all", "data")["services"]
        assert len(registry) == len(details) == len(all_rows) == 344
        assert {row["id"] for row in all_rows} == details.keys()
        filters = {"parity_" + name: name for name in ("gcp", "aws", "azure", "cloudflare")}
        filters["cloudflare"] = "cloudflare"
        for name, provider in filters.items():
            actual = get_state("rmfinops_catalog", name, "data")["services"]
            assert {row["id"] for row in actual} == {id for id, row in details.items() if row["provider"] == provider}
        for row in all_rows:
            definition = details[row["id"]]
            eligibility, measurement, execution = (definition[key] for key in ("eligibility", "measurement", "execution"))
            assert execution == {"version": 2}
            execution = records[row["id"]]["effectiveExecution"]
            assert "conditions" not in eligibility and ("guards" not in eligibility or eligibility["guards"]["accept"]), row["id"]
            assert "failure" not in eligibility.get("guards", {}), row["id"]
            assert "scope" not in eligibility.get("guards", {}).get("accept", {}), row["id"]
            scope = measurement["scope"]
            assert scope["fields"] and len(set(scope["fields"])) == len(scope["fields"]), row["id"]
            for field in scope["fields"]:
                declared_input = row["inputs"][field]
                assert declared_input["required"] and declared_input["type"] in ("text", "enum"), (row["id"], field)
            assert row["name"] == definition["name"] and row["cloud_provider"] == definition["provider"]
            assert (row["source"], row["offer_terms"], row["measure"], row["scope"]) == (
                eligibility.get("source", definition["freeLimitReview"]["source"]), eligibility["terms"], measurement["style"], scope.get("kind", "")
            )
            assert (row["usage"], row["action"], row["decision"]) == (
                execution["usage"], execution["action"], execution["outcome"]
            )
            assert row["notice"] == definition.get("onIncompleteEvidence", {}).get("reason", "")
            assert "onUnknown" not in execution
            for note in (definition.get("onIncompleteEvidence"), definition.get("evidenceGap"), measurement.get("onMissingEvidence")):
                if note is not None:
                    assert note["reason"] and note["requiredEvidence"]
                    assert {"automaticEnrollment", "usage", "percentage", "alert"}.isdisjoint(note), row["id"]
            assert row["control_notice"] == definition["control"]["reason"]
            assert row["recovery"] == execution["recovery"].get("restore", "")
            assert row["credential_mode"] == definition.get("credentialMode", "")
            assert row["evidence_kinds"] == definition.get("evidenceKinds", [])
            assert row["inputs"].keys() == definition["inputs"].keys()
            for key, declared in definition["inputs"].items():
                actual = row["inputs"][key]
                if declared["type"] == "credential-ref":
                    assert actual["account_binding"] in {"monitor", "control", "explicit"}, (row["id"], key)
                    assert actual["account_binding"] == records[row["id"]]["credentialBindings"][key]
                else:
                    assert not actual["account_binding"]
                for attr in ("type", "label", "description", "pattern"):
                    assert actual[attr] == declared.get(attr, ""), (row["id"], key, attr)
                assert actual["required"] == declared.get("required", False)
                for tf_key, wire_key in (("values", "values"), ("allowed_values", "allowedValues"), ("disallowed_values", "disallowedValues")):
                    assert actual[tf_key] == declared.get(wire_key, [])
            assert len(row["meters"]) == len(measurement["meters"])
            reviewed = {limit["id"]: limit for limit in definition["freeLimitReview"]["limits"]}
            for meter, declared in zip(row["meters"], measurement["meters"]):
                for attr in ("id", "label"):
                    assert meter[attr] == declared.get(attr, ""), (row["id"], meter, declared)
                allowance = declared.get("allowance") or {}
                terms = reviewed[allowance["limitId"]] if "limitId" in allowance else declared
                assert (meter["unit"], meter["period"]) == (terms["unit"], terms["period"])
                if "limitId" in allowance and "kind" not in allowance:
                    allowance = reviewed[allowance["limitId"]]
                    assert "unit" not in declared and "period" not in declared
                assert meter["allowance_kind"] == allowance.get("kind", "")
                if allowance.get("kind") == "fixed":
                    exact = Decimal(str(allowance["value"]))
                    assert Decimal(meter["allowance_exact"]) == exact
                    assert meter["allowance"] == (int(exact) if exact == int(exact) and exact <= (2**63 - 1) else None)
                else:
                    assert meter["allowance"] is None and meter["allowance_exact"] is None
        print("PASS · all 343 seeded entries and a user-defined service match registry metadata and provider filters")

        check_inventory = runpy.run_path(str(root / "tests/inventory.py"))["check_inventory"]
        check_inventory(env, details)

        id = "fixture.user-allocation"

        def service(expected_definition, previous_version=0):
            api = call("services/" + id)
            actual = get_state("rmfinops_service", "example")
            assert api["owner"] == "terraform" and api["id"] == actual["id"] == id
            assert api["sourceDefinition"] == json.loads(actual["definition_json"]) == expected_definition
            assert api["definition"]["measurement"]["reset"]["sourceField"] == "period"
            assert api["version"] == actual["version"] and api["version"] > previous_version
            return api["version"]

        original_definition = service_file.read_text()
        initial = service(json.loads(original_definition))
        changed = json.loads(original_definition)
        limit = changed["freeLimitReview"]["limits"][0]
        assert "source" not in limit
        assert changed["measurement"]["meters"][0]["allowance"] == {"limitId": limit["id"]}
        changed["name"] += " revised"
        limit["value"] = 121
        service_file.write_text(json.dumps(changed))
        apply()
        revised = service(changed, initial)
        service_file.write_text(original_definition)
        apply()
        service(json.loads(original_definition), revised)
        terraform("state", "rm", "rmfinops_service.example")
        terraform("import", "-input=false", "rmfinops_service.example", id)
        clean()
        print("PASS · generic service creation, exact definition parity, revisioned edit, rollback and import")

        draft = dict(
            id="custom", templateId=id, account="workspace-account", controlTarget="workspace", label="Workspace writes",
            eligibilityUntil=expiry.isoformat(), offerKind="recurring", offerEvidence="https://fixture.example/free-plan",
            inputs=dict(workspace="workspace", billingReader="env:CLOUD_DEMO_READ", accessManager="env:CLOUD_DEMO_WRITE"),
            version=0,
        )
        preview = call("preview-registration", draft, token=token)
        assert preview["fingerprint"]
        call("status/custom", status=404)
        (folder / "custom.tf").write_text(renamed((example / "custom.tf").read_text()))
        apply()
        clean()
        assert call("registrations/custom")["owner"] == "terraform"
        assert get_state("rmfinops_registration", "custom")["inputs"] == draft["inputs"]
        assert call("registrations/custom")["monitorRef"] == draft["inputs"]["billingReader"]
        assert call("registrations/custom")["controlRef"] == draft["inputs"]["accessManager"]
        assert call("registration-evidence/custom")["fingerprint"] == preview["fingerprint"]
        report = get_state("rmfinops_registration_status", "custom", "data")
        assert report["mode"] == "dry-run" and report["evidence"] == "measured"
        assert report["meters"][0]["used_exact"] == "0"
        call("control-options/custom", status=403, token=token)
        assert not status("custom")["controlReady"]
        simulate(1)
        apply()
        report = get_state("rmfinops_registration_status", "custom", "data")
        exact_status = status("custom")
        assert report["usage_percent_exact"] == exact_status["usagePercent"] == "5/6"
        assert report["usage_percent"] is None
        assert report["meters"][0]["used_exact"] == exact_status["meters"][0]["used"] == "1"
        assert report["meters"][0]["allowance_exact"] == exact_status["meters"][0]["allowance"] == "120"
        assert "bindingFingerprint" not in exact_status and "monitorRef" not in exact_status
        print("PASS · Terraform reads exact scoped status and cannot access control authorization")

        previous = saved()
        old_registrations = [r for r in previous["resources"]
                             if r["type"] == "rmfinops_registration" and r["mode"] == "managed"]
        assert len(old_registrations) >= 2
        for registration in old_registrations:
            item = registration["instances"][0]
            assert item["schema_version"] == 4 and item["attributes"].pop("inventory") is None
            item["schema_version"] = 3
        state_file.write_text(json.dumps(previous))
        clean()
        print("PASS · schema-3 registrations upgrade without enabling discovery or changing scope")

        previous = saved()
        old_policy = next(r for r in previous["resources"] if r["type"] == "rmfinops_policy")["instances"][0]
        old_policy["schema_version"] = 0
        old_policy["attributes"] = {
            k: v for k, v in old_policy["attributes"].items() if k in {"id", "mode", "fail_closed", "limit_percent"}
        }
        old_registration = next(
            r for r in previous["resources"] if r["type"] == "rmfinops_registration" and r["name"] == "queue"
        )["instances"][0]
        old_registration["schema_version"] = 0
        old_registration["attributes"] = {
            k: v for k, v in old_registration["attributes"].items() if k in {"id", "label"}
        }
        old_registration["attributes"].update(account="old", project="lab", bucket="assets", token_id="synthetic")
        state_file.write_text(json.dumps(previous))
        clean()
        print("PASS · existing schema-0 registrations and policies refresh into current state")

        main = folder / "main.tf"
        source = main.read_text()
        enforce = source.replace('mode          = "dry-run"', 'mode          = "enforce"')
        assert enforce != source
        main.write_text(enforce)
        apply()
        simulate(1)
        act("suspend")
        custom = folder / "custom.tf"
        original = custom.read_text()
        renamed = original.replace("Workspace writes", "Workspace traffic")
        assert renamed != original
        custom.write_text(renamed)
        edit = terraform("apply", "-input=false", "-auto-approve", expected=1)
        assert "controller refused request (409)" in edit.stderr
        assert status("custom")["blocked"] and "manual" in status("custom")["holds"]
        custom.write_text(original)
        blocked = terraform(
            "destroy", "-target=rmfinops_registration.custom", "-input=false", "-auto-approve", expected=1
        )
        assert "controller refused request (409)" in blocked.stderr
        assert get_state("rmfinops_registration", "custom")["id"] == "custom"
        apply()
        report = get_state("rmfinops_registration_status", "custom", "data")
        assert report["mode"] == "enforce" and report["verified"] and report["blocked"]
        assert "manual" in report["holds"] and report["protection"] == "verified-restriction"
        clean()
        terraform("state", "rm", "rmfinops_registration.custom")
        terraform("import", "-input=false", "rmfinops_registration.custom", "custom")
        clean()
        call("ownership", dict(kind="registrations", id="custom", owner="app"))
        conflict = terraform("plan", "-input=false", expected=1)
        assert "Ownership conflict" in conflict.stderr and status("custom")["blocked"]
        call("ownership", dict(kind="registrations", id="custom", owner="terraform"))
        clean()
        simulate(0, "reset")
        act("activate")
        assert not status("custom")["blocked"] and "manual" not in status("custom")["holds"]
        custom.write_text(renamed)
        apply()
        assert call("registrations/custom")["label"] == "Workspace traffic"
        clean()
        terraform("destroy", "-input=false", "-auto-approve")
        assert not call("overview")["registrations"]
        call("services/" + id, status=404)
        assert len(call("services")["services"]) == 343
        assert call("settings")["normalMinutes"] == settings["normalMinutes"]
        print("PASS · hold blocks Terraform edits and removal, ownership and import are revisioned, explicit release permits teardown")
    finally:
        proc.terminate()
        proc.wait(timeout=15)
