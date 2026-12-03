# ch-filing-portal

A small, single-binary Go web portal for reviewing and submitting a Companies
House **CS01 confirmation statement** for **MAKEMYIDEA LIMITED** (company number
**15325837**) through the Companies House XML Gateway.

The portal holds all company values in one embedded configuration file and reads
the three Companies House credentials from the server environment only. The
server renders the exact GovTalk/CS01 XML document, can preview it without
transmitting, and can submit it to the published Companies House gateway.

This repository contains the application, its Dockerfile, and the GitHub Actions
workflow that builds the image. It does not contain Kubernetes manifests.

## Security model

* Credentials are read **only** from the environment:
  `CH_AUTH_CODE`, `CH_PRESENTER_ID`, `CH_PRESENTER_AUTH_CODE`.
* Credential values are never written to the audit log, never echoed in an HTTP
  response, never rendered into the review page, and never included in an error
  message. A missing credential is reported by **name** only.
* `POST /api/submit` fails closed **before reading the request body** if any
  required credential is missing. The response names the exact missing
  environment variable.
* Presenter credentials are converted to the lower-case MD5 values required by
  the Companies House technical interface specification before they are placed
  in the envelope. The raw values do not appear in the generated document.
* `POST /api/preview` returns the exact document **including** the company
  authentication code (it is part of the FormSubmission). The browser never calls
  that variant; it calls `POST /api/preview?redact=1`, which replaces credential
  values with `[redacted]`. Treat the unredacted preview as sensitive.
* The audit log records one line per preview and per submission attempt:
  timestamp, action, outcome, and reason. It never records a credential.

## Requirements

* Go 1.23 or newer.
* No third-party Go modules. The standard library only.
* No frontend build step. The HTML/CSS/JS is embedded with `embed.FS`.

## Environment variables

### Required for submission

| Variable | Required | Purpose |
| --- | --- | --- |
| `CH_AUTH_CODE` | Yes, to submit | The company's Companies House authentication code (6–8 characters per the published FormSubmission schema). |
| `CH_PRESENTER_ID` | Yes, to submit | The Software Filing presenter ID. The TIS requires it to be lower-case MD5-hashed for `SenderID`. |
| `CH_PRESENTER_AUTH_CODE` | Yes, to submit | The presenter authentication code. The TIS requires it to be lower-case MD5-hashed for `Authentication/Value`. |

Submission fails closed with HTTP `503` and a message naming the first missing
variable, in the order `CH_AUTH_CODE`, `CH_PRESENTER_ID`,
`CH_PRESENTER_AUTH_CODE`.

Preview works **without** any credentials configured; missing values are shown as
clearly marked placeholders.

### Optional

| Variable | Default | Purpose |
| --- | --- | --- |
| `CH_PACKAGE_REFERENCE` | embedded placeholder `__CH_PACKAGE_REFERENCE__` | Software package reference issued to the software vendor by Companies House. Required by the FormSubmission schema. Submission is refused while this is unset or still a placeholder. |
| `CH_GATEWAY_URL` | `https://xmlgw.companieshouse.gov.uk/v1-0/xmlgw/Gateway` | Override the gateway endpoint. Intended for a local fake or the test service. |
| `CH_GATEWAY_TEST` | unset | When `1`/`true`/`yes`/`on`, emits `<GatewayTest>1</GatewayTest>` in the GovTalk header. |
| `CH_PORTAL_ADDR` | `:8080` | HTTP listen address for the portal. |

## Run

```sh
# Review only; submission will fail closed until credentials are supplied.
go run .

# Or build a single binary.
go build -o ch-filing-portal .
./ch-filing-portal
```

Then open <http://localhost:8080/>.

To submit:

```sh
CH_AUTH_CODE='…' \
CH_PRESENTER_ID='…' \
CH_PRESENTER_AUTH_CODE='…' \
CH_PACKAGE_REFERENCE='…' \
./ch-filing-portal
```

## Container image

Release images are published to GitHub Container Registry as
`ghcr.io/kenny000666-apps/ch-filing-portal`. CI runs `go vet`, `go build`, and
`go test` for pushes to `main` and pull requests. Pushing a semver git tag such
as `v0.1.0` builds a multi-arch (`linux/amd64`, `linux/arm64`) image and pushes
semver-only tags: `vX.Y.Z` and `X.Y` (plus `X` for releases from v1 onward). No
SHA or branch tags are published for releases.

The image is based on distroless static, runs as the non-root `nonroot` user,
listens on port `8080`, and contains only the compiled binary. The web assets
and `config/company.json` are embedded in the binary. Credentials are never
baked into the image; pass them at runtime.

### Run the container

```sh
docker run --rm -p 8080:8080 \
  -e CH_AUTH_CODE='…' \
  -e CH_PRESENTER_ID='…' \
  -e CH_PRESENTER_AUTH_CODE='…' \
  -e CH_PACKAGE_REFERENCE='…' \
  ghcr.io/kenny000666-apps/ch-filing-portal:v0.1.0
```

Then open <http://localhost:8080/>. Omit the three credential variables (and
`CH_PACKAGE_REFERENCE`) to run in preview-only mode; submission will fail closed
with HTTP `503`.

The remaining optional variables work the same way as for the binary:
`CH_GATEWAY_URL`, `CH_GATEWAY_TEST`, and `CH_PORTAL_ADDR`. If you change the
listen address, publish the matching port:

```sh
docker run --rm -p 9090:9090 -e CH_PORTAL_ADDR=:9090 \
  ghcr.io/kenny000666-apps/ch-filing-portal:v0.1.0
```

Audit records are written to stderr, so the container is stateless and can run
with a read-only root filesystem. Build the image locally with:

```sh
docker build -t ch-filing-portal:local .
```

## Endpoints

| Method | Path | Behaviour |
| --- | --- | --- |
| `GET` | `/` | Editable review UI. Values are loaded from `GET /api/cs01`; no credential is ever embedded in the HTML. |
| `GET` | `/api/cs01` | The editable filing payload as JSON, built from the embedded config. |
| `POST` | `/api/preview` | Renders and returns the exact submission document **without transmitting it**. Add `?redact=1` to replace credential values with `[redacted]`. |
| `POST` | `/api/submit` | Renders the document and transmits it to the XML Gateway. Fails closed, naming the missing environment variable, when a required credential is absent. |
| `GET` | `/healthz` | Returns `ok`. |

`POST /api/preview` and `POST /api/submit` accept the same JSON shape returned by
`GET /api/cs01`. An empty body means "use the embedded configuration".

## Configuration

All company and filing values live in [`config/company.json`](config/company.json),
which is embedded into the binary with `go:embed`. Editing that file and
rebuilding changes the portal without touching Go code.

The file is decoded with `DisallowUnknownFields`, so a misspelled key fails at
startup instead of being silently ignored.

The payload contains:

* company name, number, confirmation date, registered office, SIC codes, and
  registered email;
* statement of capital (currency, totals, and share classes);
* shareholders;
* review-only PSC and director details;
* CS01 declarations.

`company.registeredOffice`, `psc`, and `directors` are shown for review but are
**not** part of a CS01 XML submission (see the specification gaps below).

Values of the form `__NAME__` are treated as unresolved placeholders. A preview
may contain them; submission refuses until every submitted placeholder is
replaced.

## Tests

```sh
go vet ./...
go build ./...
go test ./...
```

The test suite includes table-driven tests for payload construction from the
embedded config, table-driven fail-closed submission for each missing
credential, and an explicit test that submission refuses when
`CH_PRESENTER_ID` is unset. Gateway interaction is exercised with
`net/http/httptest`; no test contacts Companies House.

## Published specification used

The document shape follows the official Companies House XML Gateway schemas and
examples:

* Gateway: `https://xmlgw.companieshouse.gov.uk/v1-0/xmlgw/Gateway`
* GovTalk envelope: `http://xmlgw.companieshouse.gov.uk/v1-0/schema/Egov_ch.xsd`
* FormSubmission: `FormSubmission-v2-11.xsd`
* ConfirmationStatement: `ConfirmationStatement-v1-3.xsd`
* Base types: `baseTypes-v3-6.xsd`
* Technical interface specification (TIS) v5.3 for presenter MD5 authentication,
  `Class`/`Qualifier`, and gateway behaviour.
* Official examples, including `ConfirmationStatementSICAndShareholderChange.xml`
  and `ConfirmationStatementWithREA.xml`.

Verified element order for CS01 v1-3:
`TradingOnMarket?`, `DTR5Applies?`, PSC exemption booleans?, `ReviewDate`,
`SICCodes?`, `StatementOfCapital?`, repeated `Shareholdings`,
`RegisteredEmailAddress?`, `AcceptLawfulPurposeStatement`, `StateConfirmation`.

## Unresolved specification gaps and decisions

These are deliberately called out rather than guessed.

1. **`PackageReference` is unknown.** The FormSubmission schema requires a
   software package reference issued to the vendor by Companies House. The brief
   does not supply one. It is a clearly marked placeholder in the config and can
   be overridden with `CH_PACKAGE_REFERENCE`. Submission is refused until it is
   set.
2. **`PrescribedParticulars` is unknown.** `StatementOfCapitalType` requires a
   description of each share class's rights, but the brief does not supply one.
   The config contains `__PRESCRIBED_PARTICULARS__`; submission is refused until
   it is replaced.
3. **PSC natures of control are unknown.** The three nature-of-control values are
   placeholders because the brief does not name them. They are review-only and
   never submitted in a CS01.
4. **PSC, director, and registered-office data are not part of CS01 v1-3.** The
   current schema has no PSC or officer elements, and no registered-office
   element. These details are shown for review only. PSC and officer changes are
   filed with the separate PSC and officer forms.
5. **Per-share nominal, paid, and unpaid amounts are not represented in
   `StatementOfCapitalType`.** The schema carries aggregate totals and per-class
   `NumShares`/`AggregateNominalValue` only. The per-share values from the brief
   are retained in the config for review but are not submitted.
6. **The unredacted preview contains the company authentication code.** It is
   part of the FormSubmission document. The browser uses `?redact=1`; any other
   client calling `POST /api/preview` receives the exact document and must treat
   it as sensitive.
7. **No live submission was attempted.** The code targets the published gateway
   URL and the exact envelope shape, but the repository's tests use a fake
   gateway. Real end-to-end behaviour (presenter account, IP allow-listing, live
   acknowledgement) is unverified. Success is only reported when a 2xx reply
   parses as a GovTalk envelope with an `acknowledgement` or `response`
   qualifier and no `GovTalkErrors`; anything else fails closed.
8. **`GatewayTest` type conflict.** The TIS prose says to set `<GatewayTest>` to
   `true`, while `Egov_ch.xsd` declares it as `xs:integer`. This portal emits
   `1` when `CH_GATEWAY_TEST` is enabled. The correct value for the test service
   should be confirmed against Companies House.
9. **`SubmissionNumber` uniqueness.** The TIS requires a per-presenter unique
   6-character value and Companies House rejects duplicates. This single-binary
   portal generates a random 6-character upper-case hex number per render and
   keeps no persistent allocator, so a deployment that files repeatedly should
   add durable sequence storage. A collision is improbable but possible.
10. **`TransactionID` monotonicity.** The TIS asks for a unique value that is
    greater than the previous one. The portal uses the UTC Unix-nanosecond
    timestamp in the high 64 bits plus random low bits, giving a 32-character
    upper-case hex ID that increases with time. Strict global ordering across
    multiple instances or clock changes is not guaranteed.
11. **`SubmissionNumber` length in the official example.** The v2-11
    FormSubmission schema requires exactly 6 characters, but the official
    `ConfirmationStatementSICAndShareholderChange.xml` example contains a
    10-character hyphenated value (`000-033764`). This portal follows the schema
    (exactly 6).
12. **No local XSD validation.** Go's standard library has no XSD validator, and
    the project intentionally uses only the standard library. The document
    structure is taken from the published schemas and examples and is covered by
    tests, but it is not validated against `.xsd` files at build or run time.
13. **Credential format is only checked for presence.** The portal treats the
    three credentials as opaque non-empty secrets. It does not validate the
    company authentication code length or character set locally, so it cannot
    reject a malformed-but-present credential before transmission.
14. **Registered email and presenter email.** The company `RegisteredEmailAddress`
    is sent in the CS01. The presenter `EmailAddress` is optional in the envelope
    but is included from config; it is validated against the published
    `SenderDetails` pattern at startup.
