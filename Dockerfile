# syntax=docker/dockerfile:1

# Build stage. Cross-compile for the target platform so multi-arch builds do
# not need QEMU. The UI and config are embedded into the binary with go:embed.
FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS build
WORKDIR /src
ARG TARGETOS
ARG TARGETARCH

COPY go.mod ./
COPY . .

RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-$(go env GOARCH)} \
    go build -trimpath -ldflags="-s -w" -o /out/ch-filing-portal .

# Runtime stage. Distroless static includes CA certificates for the Companies
# House gateway. Only the compiled binary is copied: the web assets and config
# are already embedded, so no source, test, or secret files reach this stage.
FROM gcr.io/distroless/static:nonroot

COPY --from=build --chown=65532:65532 /out/ch-filing-portal /ch-filing-portal

ENV CH_PORTAL_ADDR=:8080

USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/ch-filing-portal"]
