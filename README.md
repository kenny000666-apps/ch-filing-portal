# ch-filing-portal

A small, single-binary Go web portal for reviewing and submitting a Companies
House **CS01 confirmation statement** over the XML Gateway. It is pre-filled for
**MAKEMYIDEA LIMITED (15325837)**, but every non-secret value lives in
`config/config.json` and can be changed without rebuilding.

The UI is plain HTML/CSS/JS embedded into the binary. There is no frontend build
step and no runtime dependency.

> **Status:** this portal is safe to run and preview immediately. It cannot
> transmit until the credentials in [Required credentials](#required-credentials)
> are supplied. Missing credentials fail closed: nothing is sent, and the error
> names the exact missing value.

## Contents

- [What it does](#what-it-does)
- [What it does not do](#what-it-does-not-do)
- [Quick start](#quick-start)
- [Configuration](#configuration)
- [Required credentials](#required-credentials)
- [HTTP API](#http-api)
- [How the CS01 payload is built](#how-the-cs01-payload-is-built)
- [Envelope and authentication](#envelope-and-authentication)
- [Fail-closed behaviour](#fail-closed-behaviour)
- [Audit log](#audit-log)
- [Docker and CI](#docker-and-ci)
- [Tests](#tests)
- [Known gaps and unresolved details](#known-gaps-and-unresolved-details)
- [Sources](#sources)

## What it does

- Serves a review UI at `/` with the reviewed company, confirmation date, SIC
  codes, statement of capital, shareholdings, registered email, and
  register-context data (directors/PSCs).
- Lets the operator edit the values that are actually transmitted.
- Builds the CS01 `FormSubmission` body and the surrounding GovTalk envelope.
- `POST /api/preview` returns the exact XML that would be transmitted, without
  sending anything.
- `POST /api/submit` transmits the same XML to the Companies House XML Gateway.
- `GET /api/status` polls `GetSubmissionStatus`.
- `GET /api/audit` exposes the append-only JSONL audit trail.
- `GET /healthz` (also `/api/health`) reports readiness, credential presence,
  and audit-log writability.

## What it does not do

`ConfirmationStatement-v1-3.xsd` only carries the confirmation statement, SIC
codes, statement of capital, shareholdings, registered email address, and the
two mandatory confirmations. It has **no elements for PSCs, director
appointments, or the registered office**.

Therefore:

- **PSC** and **director** data shown in the UI is register context only and is
  **not** transmitted. PSC changes and director changes use the separate,
  event-driven Companies House forms.
- The **registered office** is context only. Use **AD01** to change it.
- The newer combined `ConfirmationAndVerificationStatement-v1-0.xsd` adds a
  `VerificationStatement` that requires additional identity-verification data
  (director personal codes / dates of birth). This portal does not fabricate
  that data and does not use that schema.

The UI labels each of these blocks explicitly so nobody mistakes context for a
filing.

## Quick start

Requires Go 1.26+.

```sh
go build -o bin/ch-filing-portal .
CH_COMPANY_NUMBER=15325837 \
CH_AUTH_CODE='<company auth code>' \
./bin/ch-filing-portal
# open http://localhost:8080
```

The server refuses to start without `CH_COMPANY_NUMBER` and `CH_AUTH_CODE`.
`CH_COMPANY_NUMBER` must equal the reviewed `filing.company.number`.

Run the tests:

```sh
go test ./...
```

### Security note

The portal has no built-in user authentication. It holds company/presenter
credentials server-side and can file a statutory document, so run it behind
network access control or an authenticating reverse proxy. Do not expose it to
the public internet. Bind it to localhost or a private interface when possible.

## Configuration

`config/config.json` is embedded at build time and used by default. Set
`CONFIG_PATH` to load a different file at runtime (for example a mounted
Kubernetes ConfigMap or a bind mount), so the binary does not need rebuilding.

All supplied values are already in `config/config.json`:

| Area | Value |
| --- | --- |
| Company | MAKEMYIDEA LIMITED, 15325837 |
| Registered office (context) | Suite 213, Ruskin Avenue, Welling, England, DA16 3QQ |
| SIC codes | 18129, 62012, 77390 |
| Review date | 2026-12-03 |
| Capital | GBP, 1 issued share, 1.00 aggregate nominal, 0.00 unpaid |
| Share class | ORDINARY, 1 share, nominal 1.00, paid 1.00, unpaid 0.00 |
| Shareholder | TSE, KEI WIA KENNETH, 1 share |
| Director (context) | TSE, Kei Wia Kenneth, appointed 2023-12-04 |
| PSC (context) | Kei Wia Kenneth Tse, 3 natures of control |
| Registered email | Ken@makemyidea.co.uk |

Non-secret environment overrides:

| Variable | Effect |
| --- | --- |
| `CONFIG_PATH` | Load this JSON file instead of the embedded config. |
| `BIND` | Listen address, default `:8080`. |
| `CH_AUDIT_LOG` | Audit log path, default from config (`audit.log`). |
| `CH_GATEWAY_URL` | Override the gateway endpoint (useful for a mock/test server). |

## Required credentials

Credentials are read **only** from the environment. They are never written to
config, returned to the browser, or written to the audit log.

| Variable | Required at startup | Required to submit | Required to poll status | Notes |
| --- | --- | --- | --- | --- |
| `CH_COMPANY_NUMBER` | yes | yes | no | Must be exactly 8 digits and match `filing.company.number`. |
| `CH_AUTH_CODE` | yes | yes | no | Company authentication code, 6–8 characters. |
| `CH_PRESENTER_ID` | no | yes | yes | Software-filing presenter ID issued by Companies House. |
| `CH_PRESENTER_AUTH_CODE` | no | yes | yes | Software-filing presenter authentication code. |
| `CH_PACKAGE_REFERENCE` | no | yes | no | Software package reference allocated by Companies House. May also be set as `gateway.packageReference` in config. |

`CH_PACKAGE_REFERENCE` is deliberately empty in the shipped config because it is
environment/vendor-specific and must not be guessed. **Submission fails closed
until it is supplied.**

The portal currently lacks these five values and therefore cannot transmit:

- `CH_AUTH_CODE` — company authentication code
- `CH_COMPANY_NUMBER` — company number (if not supplied at runtime)
- `CH_PRESENTER_ID` — presenter ID
- `CH_PRESENTER_AUTH_CODE` — presenter authentication code
- `CH_PACKAGE_REFERENCE` — software package reference

Set all five to enable transmission.

## HTTP API

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/` | Review UI. |
| `GET` | `/api/config` | Filing defaults, credential presence (booleans only), warnings, validation. |
| `GET`/`POST` | `/api/preview` | Build the exact payload. `POST` accepts an edited `Filing` JSON body. Never transmits. |
| `POST` | `/api/submit` | Build and transmit the CS01. Fails closed if anything required is missing. |
| `GET` | `/api/status?submissionNumber=...` | Poll `GetSubmissionStatus`. Falls back to the last submission, then the reviewed company number. |
| `GET` | `/api/audit?limit=100` | Recent audit events (max 1000). |
| `GET` | `/healthz`, `/api/health` | Health and readiness. |

The preview response returns the generated `submissionNumber` and
`transactionId`; the UI sends them back on submit so the previewed values are
the ones transmitted.

## How the CS01 payload is built

The payload follows the published XSD sequence exactly.

`FormSubmission` (`FormSubmission-v2-11.xsd`):

```
FormHeader
  CompanyNumber
  CompanyName
  CompanyAuthenticationCode
  PackageReference
  FormIdentifier            = ConfirmationStatement
  SubmissionNumber          = 6 alphanumeric characters
DateSigned
Form
  ConfirmationStatement   (ConfirmationStatement-v1-3.xsd)
```

`ConfirmationStatement` element order:

```
TradingOnMarket
DTR5Applies
PSCExemptAsTradingOnRegulatedMarket
PSCExemptAsSharesAdmittedOnMarket
PSCExemptAsTradingOnUKRegulatedMarket
ReviewDate
SICCodes/SICCode...
StatementOfCapital/Capital
  TotalAmountUnpaid
  TotalNumberOfIssuedShares
  ShareCurrency
  TotalAggregateNominalValue
  Shares...
    ShareClass
    PrescribedParticulars
    NumShares
    AggregateNominalValue
Shareholdings...            (one element per share class)
  ShareClass
  NumberHeld
  Shareholders...           (one element per person)
    Name
      Surname
      Forename
RegisteredEmailAddress
AcceptLawfulPurposeStatement
StateConfirmation
```

All five optional market/PSC-exemption booleans are emitted explicitly (as
`false`) because Companies House business rules have been observed to require
the complete set once any of them is present. `AcceptLawfulPurposeStatement`
and `StateConfirmation` are emitted as `true` and must stay true.

Validation (`config.go`) checks element-level rules that the gateway would
otherwise reject:

- 8-digit company number; 4–5 digit SIC codes, at most 4, no duplicates.
- Review date is a real date and not in the future.
- `DateSigned` is not in the future and is on/after the review date.
- Currency is a 3-letter code.
- Issued-share total and aggregate nominal total equal the sum of the share
  classes.
- Paid + unpaid per share equals nominal per share when supplied.
- Shareholdings do not exceed the issued shares in their class.
- Mandatory confirmations are true.
- No XML 1.0 control characters.

## Envelope and authentication

The GovTalk envelope follows `Egov_ch-v2-0.xsd` and the Companies House
examples:

- Gateway: `https://xmlgw.companieshouse.gov.uk/v1-0/xmlgw/Gateway`
- Namespace: `http://www.govtalk.gov.uk/CM/envelope`
- `EnvelopeVersion` = `1.0`
- `Class` = `ConfirmationStatement`
- `Qualifier` = `request`
- `TransactionID` = 32 uppercase hex characters, unique per message
- `SenderID` = lowercase MD5 hex digest of the presenter ID
- `Authentication/Method` = `clear`
- `Authentication/Value` = lowercase MD5 hex digest of the presenter
  authentication code
- `GatewayTest` = `1` for the test gateway

`GatewayTest` is typed as `xsd:integer` in `Egov_ch-v2-0.xsd`; the TIS prose
says "true", but the published examples use `1`, which is what this portal
emits. Set `gateway.gatewayTest` to `false` only when filing for real.

The status request follows `GetSubmissionStatus-v2-9.xsd`: a choice of
`SubmissionNumber` or `CompanyNumber`, then raw `PresenterID`, wrapped in the
same authenticated envelope.

## Fail-closed behaviour

- The process exits at startup if `CH_COMPANY_NUMBER` or `CH_AUTH_CODE` is
  missing, malformed, or does not match the reviewed company.
- `POST /api/submit` returns HTTP 503 with a `missingCredentials` list naming
  every absent value and does **not** call the gateway.
- `GET /api/status` does the same when presenter credentials are absent.
- If the audit log cannot be written, preview and submit refuse to proceed,
  so no request can be sent without an audit record.
- A gateway error or non-2xx response is surfaced and audited; the UI never
  reports success for an error envelope.

## Audit log

Every preview, submit, and status attempt appends one JSON object per line to
the configured audit path. Events include:

- timestamp, action, outcome (`success`, `blocked`, `transmitting`,
  `acknowledged`, `rejected`, `error`)
- reason, transaction ID, submission number
- SHA-256 of the transmitted envelope
- gateway URL, test/live flag, HTTP status, duration
- names (never values) of missing credentials

The audit log never contains credential values, request XML, or raw gateway
responses that could echo secrets.

## Docker and CI

Build locally:

```sh
make image
# or
docker build -t ch-filing-portal:dev .
```

Run:

```sh
docker run --rm -p 8080:8080 \
  -e CH_COMPANY_NUMBER=15325837 \
  -e CH_AUTH_CODE='<company auth code>' \
  -e CH_PRESENTER_ID='<presenter id>' \
  -e CH_PRESENTER_AUTH_CODE='<presenter auth code>' \
  -e CH_PACKAGE_REFERENCE='<package reference>' \
  ghcr.io/kenny000666-apps/ch-filing-portal:latest
```

The image uses `gcr.io/distroless/static:nonroot`, writes the audit log to
`/var/lib/ch-filing-portal/audit.log`, and loads the embedded-equivalent config
from `/etc/ch-filing-portal/config.json`. Mount a replacement file over
`CONFIG_PATH` to change non-secret values.

`.github/workflows/build.yml` runs `gofmt`, `go vet`, and `go test -race`, then
builds and pushes a multi-arch (`linux/amd64`, `linux/arm64`) image to
`ghcr.io/${{ github.repository }}`. Semver tags are produced by
`docker/metadata-action` from `v*` git tags, plus `sha-*` and `latest` on the
default branch.

## Tests

`payload_test.go` covers:

- embedded config values and validation
- exact element order and namespaces
- XML escaping and control-character rejection
- MD5-based SenderID/Authentication values
- preview redaction (no secrets in the response)
- submission-number/transaction-ID round-tripping and validation
- capital/shareholding arithmetic
- register-context data is not emitted

`server_test.go` covers:

- preview redaction and audit
- submit fails closed with no gateway request when presenter credentials or the
  package reference are missing
- successful submit transmits the exact envelope and audits both start and end
- gateway rejection handling
- status parsing, status fail-closed behaviour
- health/config do not leak secrets
- validation failure is audited and not transmitted
- unwritable audit log makes health unhealthy and blocks transmission

## Known gaps and unresolved details

1. **Package reference.** `CH_PACKAGE_REFERENCE` is required by Companies House
   and is allocated per software vendor. It is intentionally blank and
   submission fails closed until supplied.
2. **PSC / director / registered office.** Not representable in CS01 v1.3; see
   [What it does not do](#what-it-does-not-do).
3. **Verification statement.** The newer
   `ConfirmationAndVerificationStatement-v1-0.xsd` requires identity-verification
   data this portal does not currently collect. The portal files the classic
   CS01 instead.
4. **Status acknowledgements.** `GetSubmissionStatus` supports an optional
   acknowledgement flow (`GetStatusAck`); this portal only performs the poll and
   does not send an acknowledgement. Polling still works for status retrieval.
5. **Submission number uniqueness.** A random 6-character submission number is
   generated per preview and reused for submit. Companies House requires
   uniqueness per presenter; a high-volume deployment should persist and
   de-duplicate across processes.
6. **No runtime XSD validation.** The payload is structurally validated and
   tested for well-formedness, but the binary does not ship an XSD validator.
   The authoritative schemas are vendored under `spec/` for provenance.

## Sources

- Companies House XML Gateway **technical interface specification (TIS) v5.3**
  and the accompanying form schemas/examples, obtained from GOV.UK.
- Vendored authoritative schemas:
  - `spec/ch/v1-0/schema/forms/ConfirmationStatement-v1-3.xsd`
  - `spec/ch/v1-0/schema/forms/FormSubmission-v2-11.xsd`
  - `spec/ch/v1-0/schema/Egov_ch-v2-0.xsd`
  - `spec/ch/v1-0/schema/forms/GetSubmissionStatus-v2-9.xsd`
  - `spec/ch/v1-0/schema/forms/GetStatusAck-v1-1.xsd`
  - `spec/ch/v1-0/schema/baseTypes-v3-6.xsd`
- Vendored official examples under `spec/ch/examples/`, including
  `ConfirmationStatementWithREA.xml` and `GetSubmissionStatus_request.xml`.
- Live Companies House register data for MAKEMYIDEA LIMITED (company 15325837)
  for the PSC natures of control, director appointment date, and capital.

Field names, element order, namespaces, authentication digests, and the gateway
URL were taken from these published sources, not invented. Where the published
material was ambiguous (for example `GatewayTest`), the schema and official
examples were preferred and the choice is documented above.
