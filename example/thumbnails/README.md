# thumbnails

The thumbnails service makes small copies of images. A caller uploads a PNG or JPEG image with the size of a box, and gets the image back shrunk to fit the box, in the same format. The service keeps nothing: no database, no files, no cache. Each answer depends only on its request, so any replica can serve any request and every retry is safe.

The service is small, so this one page is all of its documentation. [api/openapi.yaml](api/openapi.yaml) is the HTTP contract. `go test ./...` replays the [examples](#examples) against the service and compares the tables below with the code.

## Boundaries

- **Owns:** the rules of a thumbnail: which box sizes and images it accepts, how an image fits a box, what a thumbnail keeps (the format) and what it drops (metadata such as EXIF).
- **Does not own:** storing images or thumbnails (callers keep what they need), authenticating callers and limiting their rate (the API gateway), formats other than PNG and JPEG.
- **Callers:** other services and clients, through the API gateway.

**Trust boundary.** The service checks no credentials, so every route is open to anything that can reach it. That is only safe because the network policy lets nothing but the API gateway reach the service, and the gateway authenticates callers and limits their rate. *Assumption:* this repository holds neither the network policy nor the gateway's configuration, so check both where the service is deployed. If anything else must call the service, add a token verifier first, as the orders example does.

## Glossary

One term per concept. The code and the contract use these names.

| Term | Meaning | In code | In the contract |
|---|---|---|---|
| Make a thumbnail | The one operation. Not "resize", "scale" or "create": the service only shrinks, and keeps nothing. | `MakeThumbnail` | operation `makeThumbnail`, `POST /v1/thumbnails` |
| Upload | The image a caller sends as the request body. The service recognizes PNG and JPEG from the bytes and ignores the `Content-Type` header. | `commands.MakeThumbnailCommand.Image` | the request body |
| Box | The width and height a thumbnail must fit in, each a whole number of pixels from 1 to 1024. | `domain.Box`, `domain.NewBox` | query parameters `width` and `height` |
| Fit | The largest size with the upload's aspect ratio that fits in the box. Fitting never enlarges: an image that already fits keeps its size. No side is shorter than one pixel. | `domain.Box.Fit` | |
| Thumbnail | The answer: the upload shrunk to fit the box and encoded afresh in the upload's format, so none of the upload's metadata survives. JPEG thumbnails are encoded at quality 85. | `commands.MakeThumbnailResult` | the `200` response body |
| Format | PNG or JPEG. A thumbnail keeps its upload's format. | `domain.Format` | media types `image/png` and `image/jpeg` |
| Job | The work for one upload: read it, decode it, shrink it, encode the thumbnail. | `service.ThumbnailService.MakeThumbnail` | |
| Job slot | Permission to run a job. A replica has `WORK_MAX_JOBS` slots, and a request waits at most `WORK_MAX_WAIT` for a free one. | `ThumbnailService.acquire` | reason `BUSY` when none frees up |

## Run it locally

You need Go 1.26 or later. Nothing is required: every setting has a [default](#configuration).

```sh
go run ./cmd/thumbnails
```

It listens on `:8080`. Make a thumbnail of `photo.png` that fits in 160 x 160 pixels:

```sh
curl -sS --data-binary @photo.png -H 'Content-Type: image/png' -o thumb.png 'http://localhost:8080/v1/thumbnails?width=160&height=160'
```

## Test it

```sh
go test ./...
golangci-lint run
npx @redocly/cli lint api/openapi.yaml
```

The tests include the documentation checks: they replay the examples on this page and compare its tables with the routes, error reasons, limits and settings in the code.

## Use the API

One operation, `POST /v1/thumbnails?width=W&height=H`, with the image as the body. The answer is the thumbnail with status `200`, `Content-Type` `image/png` or `image/jpeg`, `Content-Length` and `X-Content-Type-Options: nosniff`. A failure is JSON: `{"error": {"reason": "INVALID_SIZE", "message": "..."}}`. Branch on the reason, never on the message, which is for people and may change. `GET /livez` and `GET /readyz` are probes for the platform.

The API takes no credential of its own: the gateway authenticates callers (see the [trust boundary](#boundaries)).

## Limits

| Limit | Value | Constant |
|---|---|---|
| Box width and height | 1 to 1024 pixels each | `MaxEdge` |
| Image size | at most 16,000,000 pixels, width times height | `MaxPixels` |
| Upload size | 8 MiB by default, set by `HTTP_MAX_BODY_BYTES` | |
| Time per request | 15 s by default, set by `HTTP_REQUEST_TIMEOUT` | |

The service checks the image size from the image's header, before it decodes any pixel, so a small file that declares a huge image costs almost nothing.

## Errors

| Reason | HTTP | Meaning | What to do |
|---|---|---|---|
| `INVALID_SIZE` | 400 | `width` or `height` is missing, not a whole number, or outside 1 to 1024. | Send both, from 1 to 1024. |
| `IMAGE_TOO_LARGE` | 400 | The image has more than 16,000,000 pixels. | Send a smaller image. |
| `UNSUPPORTED_IMAGE` | 400 | The upload is not a PNG or JPEG image. GIF and WebP are refused, and so are rare JPEG variants such as lossless JPEG. | Convert it to PNG or JPEG first. |
| `CORRUPT_IMAGE` | 400 | The image is damaged or cut short. | Check how the file was made. Sending the same bytes again fails again. |
| `INCOMPLETE_BODY` | 400 | The upload stopped before its end: the connection broke, or the upload took longer than the server allows. | Retry. If it keeps happening, check the network path and the upload speed. |
| `REQUEST_TOO_LARGE` | 413 | The upload is larger than the upload limit. | Compress or shrink the image first. |
| `BUSY` | 503 | Every job slot stayed taken while the request waited. | Retry with exponential backoff and jitter. |

### Failures without a reason

| HTTP | Message | What to do |
|---|---|---|
| 504 | `deadline exceeded` | The job did not finish in time. Retry with backoff. If it repeats, send a smaller image. |
| 500 | `internal error` | An unexpected failure. Retry a few times with backoff, then report it with the time of the request. |

## Retries and deadlines

Every request is safe to retry and needs no idempotency key: the service keeps nothing, so a retry cannot do anything twice. Retry `BUSY`, `INCOMPLETE_BODY`, 504 and 500 with exponential backoff and jitter. Sending another 4xx request again unchanged gets the same answer.

The server works on a request for at most 15 s and then answers 504. Give your own timeout a little more than that, plus the time your upload takes, to see the server's answer. If you give up sooner, the service notices the closed connection and stops the job at its next check: before decoding, or between rows of the thumbnail.

## Compatibility

- The path, the parameters, the accepted formats and the reasons are the contract. Reasons are never renamed or reused. A new reason may appear, so treat an unknown one by its status code.
- Limits may be relaxed. Tightening one needs a new API version.
- More formats may be accepted later: an upload refused today with `UNSUPPORTED_IMAGE` may succeed then.
- A thumbnail keeps its upload's format. Changing that would break callers and needs a new API version.

## Examples

A test replays these exchanges against the service. A body in angle brackets stands for an image: the test generates `<PNG 640x480>` and checks that the answer decodes as a PNG of 160 x 120 pixels.

### Make a thumbnail

A 640 x 480 PNG in a 160 x 160 box keeps its aspect ratio: width is the tighter limit.

```http
POST /v1/thumbnails?width=160&height=160 HTTP/1.1
Content-Type: image/png

<PNG 640x480>
```

```http
HTTP/1.1 200 OK
Content-Type: image/png
X-Content-Type-Options: nosniff

<PNG 160x120>
```

### A JPEG stays a JPEG

```http
POST /v1/thumbnails?width=300&height=300 HTTP/1.1
Content-Type: image/jpeg

<JPEG 1200x1600>
```

```http
HTTP/1.1 200 OK
Content-Type: image/jpeg

<JPEG 225x300>
```

### A small image is not enlarged

```http
POST /v1/thumbnails?width=160&height=160 HTTP/1.1
Content-Type: image/png

<PNG 100x80>
```

```http
HTTP/1.1 200 OK
Content-Type: image/png

<PNG 100x80>
```

### Leave out a size

```http
POST /v1/thumbnails?width=160 HTTP/1.1
Content-Type: image/png

<PNG 640x480>
```

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error": {"reason": "INVALID_SIZE", "message": "width and height must be whole numbers from 1 to 1024"}}
```

### Send something that is not an image

```http
POST /v1/thumbnails?width=160&height=160 HTTP/1.1
Content-Type: text/plain

hello
```

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error": {"reason": "UNSUPPORTED_IMAGE", "message": "the image must be a PNG or JPEG file"}}
```

### Send an image with too many pixels

5000 x 4000 is 20,000,000 pixels. The service refuses it after reading the header, without decoding it.

```http
POST /v1/thumbnails?width=160&height=160 HTTP/1.1
Content-Type: image/png

<PNG 5000x4000>
```

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error": {"reason": "IMAGE_TOO_LARGE", "message": "the image may have at most 16000000 pixels"}}
```

### Send a damaged image

The test sends the first half of a PNG.

```http
POST /v1/thumbnails?width=160&height=160 HTTP/1.1
Content-Type: image/png

<PNG 640x480, truncated>
```

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error": {"reason": "CORRUPT_IMAGE", "message": "the image data is damaged or incomplete"}}
```

## Flow

### MakeThumbnail

```mermaid
sequenceDiagram
    participant C as Caller
    participant G as API gateway
    participant H as httpapi
    participant S as ThumbnailService
    participant D as domain
    C->>G: POST /v1/thumbnails with the image
    G->>H: the authenticated request
    H->>S: MakeThumbnail with the body reader, width and height
    S->>D: NewBox(width, height)
    D-->>S: the box, or INVALID_SIZE
    S->>S: take a job slot, or BUSY after WORK_MAX_WAIT
    S->>H: read the upload through the body reader
    H-->>S: the bytes, or REQUEST_TOO_LARGE or INCOMPLETE_BODY
    S->>D: ParseFormat and CheckImageSize, from the header only
    D-->>S: the format, or UNSUPPORTED_IMAGE, IMAGE_TOO_LARGE or CORRUPT_IMAGE
    S->>S: decode, fit, shrink and encode in the same format
    S-->>H: the thumbnail and its media type
    H-->>G: 200 with the thumbnail, or the error as JSON
    G-->>C: the response
```

1. The gateway forwards an authenticated request (an assumption, see the [trust boundary](#boundaries)). The HTTP adapter gives it a deadline of `HTTP_REQUEST_TIMEOUT` and reads `width` and `height` from the query. A missing or non-numeric size becomes 0, which the domain refuses. It wraps the body in a reader limited to `HTTP_MAX_BODY_BYTES`.
2. The service checks the box before it reads anything: `INVALID_SIZE`.
3. It takes a job slot. A free slot is taken at once. Otherwise the request waits up to `WORK_MAX_WAIT`, then fails with `BUSY`, so an overloaded replica sheds load instead of queueing until every caller times out.
4. It reads the whole upload into memory. The reader turns an upload that is too long into `REQUEST_TOO_LARGE`, and one that stops early into `INCOMPLETE_BODY`.
5. It reads the header only: the format (`UNSUPPORTED_IMAGE` unless PNG or JPEG) and the dimensions (`IMAGE_TOO_LARGE` above 16,000,000 pixels, `CORRUPT_IMAGE` for a zero dimension or a damaged header).
6. It decodes the pixels (`CORRUPT_IMAGE` if they are damaged), fits the image in the box and shrinks it. Each thumbnail pixel is the average of the upload pixels under it. The deadline and a closed connection are checked before decoding and between rows of the thumbnail. Decoding itself cannot be interrupted.
7. It encodes the thumbnail in the upload's format, and the adapter writes it with status `200`.

Each step bounds the cost of the next one: nothing is read before the size is valid and a slot is taken, and nothing is decoded before the image's dimensions are within the limit. Any error is written as JSON and logged once as `request failed`.

A thumbnail has no lifecycle: the service makes it and forgets it, so there is no state diagram.

## Architecture

```mermaid
flowchart LR
    cmd[cmd/thumbnails] --> app[internal/application]
    app --> configs[configs]
    app --> httpapi[internal/adapter/inbound/httpapi]
    app --> service[internal/service]
    httpapi --> commands[internal/port/inbound/commands]
    httpapi --> upload[pkg/upload]
    service --> commands
    service --> imaging[pkg/imaging]
    service --> domain[internal/domain]
```

- `internal/domain` holds the rules: the box, the limits, fit, the formats and the business errors.
- `pkg/imaging` scales pixels and `pkg/upload` reads a request body with errors that say what went wrong. Neither knows anything about thumbnails, so neither imports `internal`. The service may import `pkg/imaging` because it does no I/O. The HTTP server itself is in the shared `common` module.
- `internal/service` runs a job: slots, decoding, shrinking and encoding, with Go's standard image packages. Decoding and encoding are computation, not a dependency that could change, so there are no outbound ports.
- `internal/adapter/inbound/httpapi` translates HTTP to the command and back, limits the body and maps errors to status codes.
- `internal/application` wires them together, and `configs` loads the settings.

### Use cases from entry point to outcome

| Business action | Use case | HTTP | Flow | Tests |
|---|---|---|---|---|
| Make a thumbnail | `MakeThumbnail` | `POST /v1/thumbnails` | [MakeThumbnail](#makethumbnail) | `service/test/thumbnail_test.go`, `domain/test/thumbnail_test.go`, `httpapi/test/server_test.go`, `application/test/docs_test.go` |

## Operations

The service stores nothing, so it has no data to back up, migrate or restore.

### Configuration

All settings are environment variables, and none is required or secret. An empty variable counts as unset.

| Variable | Default | Meaning |
|---|---|---|
| `HTTP_ADDR` | `:8080` | The address to listen on. |
| `HTTP_REQUEST_TIMEOUT` | `15s` | How long one request may take, from the end of its headers. Must be shorter than `HTTP_WRITE_TIMEOUT`. |
| `HTTP_READ_HEADER_TIMEOUT` | `5s` | How long a client may take to send the request headers. |
| `HTTP_READ_TIMEOUT` | `15s` | How long a client may take to send the whole request, upload included. |
| `HTTP_WRITE_TIMEOUT` | `20s` | The backstop for writing the response. |
| `HTTP_IDLE_TIMEOUT` | `60s` | How long a kept-alive connection may stay idle. |
| `HTTP_MAX_HEADER_BYTES` | `16384` | The largest request header. |
| `HTTP_MAX_BODY_BYTES` | `8388608` (8 MiB) | The largest upload. A larger one gets `REQUEST_TOO_LARGE`. |
| `WORK_MAX_JOBS` | the number of CPUs the process may use, which Go reads from the container's CPU limit | The job slots of a replica. |
| `WORK_MAX_WAIT` | `2s` | How long a request waits for a job slot before `BUSY`. Must be shorter than `HTTP_REQUEST_TIMEOUT`. |
| `SHUTDOWN_DRAIN_DELAY` | `5s` | How long the server keeps serving after `/readyz` starts failing, so load balancers stop sending requests. |
| `SHUTDOWN_TIMEOUT` | `20s` | How long requests in flight may take to finish after the drain delay. At least `HTTP_REQUEST_TIMEOUT`. |

`SHUTDOWN_DRAIN_DELAY` plus `SHUTDOWN_TIMEOUT` must fit in the platform's termination grace period (30 s by default in Kubernetes), or the process is killed mid-drain.

### Startup, readiness and shutdown

- **Startup** loads and validates the configuration, then listens. There is nothing to connect to. A bad setting stops the process with exit code 1 and the log line `thumbnails stopped`, whose `error` starts with `load config:` or `invalid config:` and names every bad setting.
- **Readiness:** `GET /readyz` answers 204 while the server serves and 503 from the moment a drain starts. `GET /livez` answers 204 as long as the process runs, during a drain too.
- **Shutdown** starts at SIGTERM or SIGINT: `/readyz` fails, the server keeps serving for `SHUTDOWN_DRAIN_DELAY`, then stops accepting and waits up to `SHUTDOWN_TIMEOUT` for requests in flight. A clean stop logs nothing and exits 0. A second signal kills the process at once.

### Capacity and memory

*Estimate from the code, not measured.* A job holds the upload (up to 8 MiB), the decoded image (up to 8 bytes a pixel for a 16-bit PNG: 128 MB at the pixel limit), one band of upload rows converted to 4 bytes a pixel (at most the whole image, for a thumbnail only a few pixels high) and the thumbnail. Allow about 200 MB a job slot in the worst case. `WORK_MAX_JOBS` times that must fit in the container's memory limit. More slots than CPUs only make each job slower.

### Logs

JSON lines on standard output, one per failed request. A successful request is not logged.

| Message | Level | Fields | When |
|---|---|---|---|
| `request failed` | INFO for 4xx, WARN for 504, ERROR for other 5xx | `route`, `status`, `duration`, `reason` when there is one, `error` at ERROR | a request failed. Status 499 means the caller gave up first. |
| `handler panic` | ERROR | `route`, `panic_type`, `stack`, and `panic` for runtime errors | a handler panicked; the caller got 500 |
| `thumbnails stopped` | ERROR | `error` | startup or shutdown failed; the process exits 1 |

The HTTP server's own problems, such as failed accepts, are logged at WARN with the server's text as the message.

*Limitation:* there are no metrics and no traces. *Proposed improvement:* count requests by route and status, measure job duration and slot wait, and count `BUSY` answers, which would show when to add replicas.

### Troubleshooting

| Symptom | Likely cause | What to do |
|---|---|---|
| Many `BUSY` answers | More work than the replicas have CPUs for. | Add replicas. Raising `WORK_MAX_JOBS` above the CPU count makes each job slower and needs more memory. |
| Many 504 answers | Large images, CPU throttling, or `HTTP_REQUEST_TIMEOUT` too short for the uploads. | Check CPU throttling first. Raise `HTTP_REQUEST_TIMEOUT` together with `HTTP_WRITE_TIMEOUT` and `SHUTDOWN_TIMEOUT`. |
| The container is killed for memory | `WORK_MAX_JOBS` jobs need more memory than the limit (see [capacity](#capacity-and-memory)). | Lower `WORK_MAX_JOBS` or raise the memory limit. |
| Many `INCOMPLETE_BODY` answers | Uploads slower than `HTTP_READ_TIMEOUT`, or connections cut between the gateway and the service. | Compare the gateway's timeouts with `HTTP_READ_TIMEOUT`. |
| Many 499 entries in the logs | Callers give up before the answer. | Compare the callers' timeouts with `HTTP_REQUEST_TIMEOUT`. |
| The process exits at startup | A setting fails validation. | The `error` field of `thumbnails stopped` names it. |

### Deployment and rollback

Any replica can serve any request, so the service scales by adding replicas and needs no sticky sessions. Point the liveness probe at `/livez` and the readiness probe at `/readyz`. A rollback is a redeploy of the previous version: there is no schema or stored data to migrate back. *Assumption:* this repository holds no deployment manifests, so the probes and grace period above must be set where the service is deployed.

## Maintenance

### Where a change goes

| Change | Package | Also update |
|---|---|---|
| A rule about box sizes, images or fitting | `internal/domain` | [Limits](#limits) and [Errors](#errors) here, `api/openapi.yaml` |
| A step of the job, or a format | `internal/service` | the [flow](#makethumbnail) |
| How pixels are scaled or how an upload is read | `pkg/imaging`, `pkg/upload`, with tests in their `test/` folders | nothing else, unless a reason or a limit changes |
| A route, parameter or status code | `internal/adapter/inbound/httpapi` | `api/openapi.yaml`, [Use the API](#use-the-api), the [examples](#examples) |
| A setting | `configs` | [Configuration](#configuration) |
| A new dependency, such as a store or another service | an outbound port and adapter, wired in `internal/application` | [Boundaries](#boundaries), the depguard rules in `.golangci.yml`, operations |

The tests name the documentation to update when the two disagree: a new route, reason, limit or setting fails a test until this page and the contract show it.

### Worked example: accept WebP uploads

Callers ask for WebP uploads. Go's standard library has no WebP decoder, and `golang.org/x/image/webp` decodes but cannot encode, which forces a decision first. The simplest option: answer a WebP upload with a PNG thumbnail. That changes the rule that a thumbnail keeps its upload's format, so it is a new, documented behavior for WebP only. A cgo encoder such as libwebp would keep the rule but adds a C toolchain to every build. Pick the PNG answer unless callers need WebP output; a cgo encoder becomes worth it if they do.

With the PNG answer, the change touches:

1. `internal/domain`: a `WebP` format, `ParseFormat("webp")`, and the output format of each input format, with tests in `domain/test/thumbnail_test.go`. The message of `ErrUnsupportedImage` names the new format.
2. `internal/service`: a blank import of `golang.org/x/image/webp` so that `image.Decode` reads WebP, the output format from the domain, and a test with a small WebP file. The service's depguard allow list in `.golangci.yml` gains the module, which makes the new dependency a reviewed decision.
3. `api/openapi.yaml`: `image/webp` as a request body type.
4. This page: the glossary's format row, the `UNSUPPORTED_IMAGE` row and its example, whose message changes, and an example of a WebP upload.

It does not touch `httpapi`, which copies the media type that the service returns, nor `configs`, `application` or `cmd`. Run `go test ./...` first: the replayed `UNSUPPORTED_IMAGE` example fails until its message here is updated.

### Decisions

**Shrink only, in the same format, without metadata.** Problem: callers need small previews, and uploads may carry private metadata such as an EXIF location. The simplest option: one operation that fits the image in a box. It never enlarges, crops or changes the format, and a fresh encoding drops every metadata block. Trade-off: no cropping to a fixed shape and no format conversion. What would change it: callers asking for exact-size tiles or for WebP output.

**Bounded job slots with a short wait, not a queue.** Problem: a job holds a decoded image in memory and keeps a CPU busy, so unbounded concurrency ends in an out-of-memory kill. The simplest option: a counting semaphore of `WORK_MAX_JOBS` slots and a wait of `WORK_MAX_WAIT`, then `BUSY`. Trade-off: callers must retry under load. What would change it: jobs that take much longer than a request may last, which would call for an asynchronous API with a job store.

**Go's standard image packages, not an image library.** Problem: decoding, shrinking and encoding. The simplest option: `image/png`, `image/jpeg` and a box average written here, with no cgo and no third-party code. Trade-off: slower and plainer than libvips, and limited to the formats Go decodes. What would change it: throughput or quality needs that measurements show the standard packages cannot meet.
