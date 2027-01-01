# syntax=docker/dockerfile:1
FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS tf
ENV GOTOOLCHAIN=local GOTELEMETRY=off GOPROXY=https://proxy.golang.org
RUN go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
COPY terraform-cli.sh /tmp/terraform-cli.sh
RUN sh /tmp/terraform-cli.sh

# Only this target uses the controller's Go build stage. Its in-memory
# test server can exercise inventory, which is disabled in demo mode.
FROM controller AS inventory-pair
COPY --from=tf /tmp/patched-cli /usr/local/bin/terraform
COPY --from=provider /terraform-provider-rmfinops /provider
COPY testdata/terraform_inventory_pair_test.go internal/server/
COPY testdata/inventory.tf internal/server/testdata/
RUN --network=none set -eu; \
    terraform fmt -check internal/server/testdata/inventory.tf; \
    test -z "$(gofmt -l internal/server/terraform_inventory_pair_test.go)"; \
    go test -count=1 -timeout=90s -run '^TestActiveInventoryPair$' -v ./internal/server > /tmp/inventory.log || { cat /tmp/inventory.log; exit 1; }; \
    grep '^--- PASS: TestActiveInventoryPair ' /tmp/inventory.log

FROM provider-checks AS protocol
COPY --from=controller /rmfinops /controller
COPY --from=examples /local/service.json examples/local/service.json
RUN --network=none set -eu; \
    CONTROLLER_BIN=/controller go test -count=1 -tags paired_acceptance -run '^TestPairedTerraformProtocol$' -v . > /tmp/paired-protocol.log || { cat /tmp/paired-protocol.log; exit 1; }; \
    cat /tmp/paired-protocol.log; \
    grep -q '^--- PASS: TestPairedTerraformProtocol ' /tmp/paired-protocol.log

FROM python:3.12-slim@sha256:5e2bdb1b0d542d5039cffb8181c65930093949194a65c365dfb1b0fe13a4fa5b AS harness
WORKDIR /src
COPY --from=tf /tmp/patched-cli /usr/local/bin/terraform
COPY --from=provider /terraform-provider-rmfinops /provider
COPY --from=controller /rmfinops /controller
COPY --from=examples /local/main.tf /local/custom.tf /local/service.json examples/local/
COPY --from=protocol /tmp/paired-protocol.log /tmp/paired-protocol.log
COPY acceptance.py inventory.py tests/
COPY testdata/inventory.tf tests/testdata/
ENV PROVIDER_BIN=/provider CONTROLLER_BIN=/controller

FROM harness AS packed
COPY --from=packages /*_linux_amd64.zip /candidate/
RUN --network=none set -eu; set -- /candidate/*_linux_amd64.zip; test "$#" -eq 1; \
    PROVIDER_ARCHIVE="$1" python -I tests/acceptance.py

FROM harness AS unpacked
RUN --network=none python -I tests/acceptance.py
