# syntax=docker/dockerfile:1

# Build stage: compile a static binary that embeds the UI and default config.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/ch-filing-portal .

# Create the writable audit directory with the distroless nonroot UID/GID.
FROM alpine:3.22 AS dirs
RUN mkdir -p /var/lib/ch-filing-portal && touch /var/lib/ch-filing-portal/.keep

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/ch-filing-portal /usr/local/bin/ch-filing-portal
COPY --from=dirs --chown=65532:65532 /var/lib/ch-filing-portal /var/lib/ch-filing-portal
COPY --chown=65532:65532 config/config.json /etc/ch-filing-portal/config.json

# Non-secret defaults. The config file can be replaced by mounting a new file
# over CONFIG_PATH; credentials come only from the runtime environment.
ENV CONFIG_PATH=/etc/ch-filing-portal/config.json \
    CH_AUDIT_LOG=/var/lib/ch-filing-portal/audit.log \
    BIND=:8080

USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/ch-filing-portal"]
