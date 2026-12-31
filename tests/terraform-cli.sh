#!/bin/sh
# Run only in the throwaway Go build stage. Go verifies public modules via sumdb.
set -eu
export GOTOOLCHAIN=local GOTELEMETRY=off CGO_ENABLED=0 GOPROXY=https://proxy.golang.org
cd /tmp
go mod download github.com/hashicorp/terraform@v1.17.3
cp -r /go/pkg/mod/github.com/hashicorp/terraform@v1.17.3 /tmp/tfsrc; cd /tmp/tfsrc; chmod -R u+w .
python3 - <<'PY'
import os,json,subprocess,shutil,re
for module,path in re.findall(r"^replace (github.com/hashicorp/terraform/\S+) => (\./\S+)",open('go.mod').read(),re.M):
 d=json.loads(subprocess.run(['go','mod','download','-json',module+'@ae1d170d0a48'],cwd='/tmp',capture_output=True).stdout)
 if 'Dir' not in d: raise Exception(str(d)[:380])
 shutil.copytree(d['Dir'],path,dirs_exist_ok=True)
PY
(go get golang.org/x/net@v0.65.0 golang.org/x/crypto@v0.62.0 golang.org/x/text@v0.45.0 google.golang.org/grpc@v1.86.0 && go mod verify && go build -p 4 -o /tmp/patched-cli . && /go/bin/govulncheck -mode binary /tmp/patched-cli) >/tmp/rebuild.log 2>&1 || { tail -10 /tmp/rebuild.log;exit 1; }; tail -3 /tmp/rebuild.log
