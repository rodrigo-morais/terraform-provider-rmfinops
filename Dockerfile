FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS base
ENV GOPROXY=https://proxy.golang.org GOTOOLCHAIN=local GOTELEMETRY=off
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY *.go legacy-registration-template.json ./
COPY client/ client/
RUN --network=none CGO_ENABLED=0 go build -trimpath -o /out/terraform-provider-rmfinops .
FROM base AS checks
COPY examples/local/service.json examples/local/service.json
RUN --network=none test -z "$(gofmt -l *.go client)" && go vet ./... && go test -race ./... \
    && go test -run='^$' -fuzz='^FuzzRegistrationInputRoundTrip$' -fuzztime=3s .
RUN go install golang.org/x/vuln/cmd/govulncheck@v1.11.0 && govulncheck ./...
FROM scratch
COPY --from=base /out/terraform-provider-rmfinops /terraform-provider-rmfinops
USER 65532:65532
ENTRYPOINT ["/terraform-provider-rmfinops"]
