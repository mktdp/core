# JavaScript SDK Handoff for `mktdp` Backend

This document is for another Codex instance that will implement the JavaScript SDK for this backend.

## 1) Current Backend Snapshot

- Language/runtime: Go HTTP server.
- Entry point: `cmd/mktdp/main.go`.
- Core API: `internal/api/server.go`.
- Data contracts: `internal/models/types.go`.
- Biometric implementation (Linux): `internal/biometric/linux.go` (fprintd via DBus).
- Default bind: `127.0.0.1:8080` (local-only by default).

Important runtime characteristics:
- Only one biometric operation at a time (enroll or verify). Concurrent operations return an error.
- Enrollment and verification are streamed (SSE over HTTP POST, or WebSocket).
- `identify` endpoint exists but Linux provider returns not supported.

## 2) API Surface (Authoritative)

Base URL default: `http://127.0.0.1:8080`

### Non-stream endpoints

- `GET /health`
  - Response: `{ "status": "ok" }`

- `GET /api/v1/status`
  - Response shape (`StatusResponse`):
    - `device_available: boolean`
    - `device_path?: string`
    - `scan_type?: string`
    - `num_enroll_stages?: number`
    - `in_progress: boolean`
    - `current_op?: string`

- `POST /api/v1/enroll/stop`
  - Success: `{ "stopped": true }`

- `POST /api/v1/verify/stop`
  - Success: `{ "stopped": true }`

- `POST /api/v1/identify`
  - On Linux today: HTTP 501 with `{ "error": "identify operation not supported on Linux/fprintd" }`
  - If implemented later: `IdentifyResponse` fields are `success`, `username`, `finger`, `message`.

- `GET /api/v1/fingers/{username}`
  - Success: `{ "username": "alice", "fingers": ["right-index-finger"] }`

- `DELETE /api/v1/fingers/{username}/{finger}`
  - Success: `{ "deleted": true }`

- `GET /api/v1/device/info`
  - Dynamic object. Typical keys:
    - `device_path`, `name`, `scan-type`, `num-enroll-stages`, `finger-present`, `finger-needed`

### Streaming endpoints (SSE over HTTP POST)

- `POST /api/v1/enroll`
  - Request JSON: `{ "username": string, "finger": Finger }`
  - Response content type: `text/event-stream`
  - Emits `data: <json>` frames where JSON is usually `EnrollProgress`:
    - `username`, `finger`, `stage`, `total`, `status`, `done`, `timestamp`
  - Stream ends when `done === true` or error/cancel occurs.

- `POST /api/v1/verify`
  - Request JSON: `{ "username": string }`
  - Emits frames with `VerifyProgress`:
    - `username`, `status`, `verified`, `done`, `timestamp`

SSE error behavior:
- On operation error or timeout, server still writes `data: {"error":"..."}` then closes stream.
- So SSE frames are a union of progress payloads and error payloads.

### WebSocket endpoints

- `WS /api/v1/ws/enroll`
  - First client message: `{ "username": string, "finger": Finger }`
  - Server messages: `EnrollProgress` JSON or `{ "error": "..." }`.

- `WS /api/v1/ws/verify`
  - First client message: `{ "username": string }`
  - Server messages: `VerifyProgress` JSON or `{ "error": "..." }`.

## 3) Validation Rules Enforced by Backend

From `internal/api/server.go`:

- Max JSON body size (HTTP and initial WS message): 4096 bytes.
- Unknown fields are rejected for HTTP JSON bodies.
- Username regex: `^[a-zA-Z0-9._-]{1,64}$`
- Allowed fingers:
  - `left-thumb`, `left-index-finger`, `left-middle-finger`, `left-ring-finger`, `left-little-finger`
  - `right-thumb`, `right-index-finger`, `right-middle-finger`, `right-ring-finger`, `right-little-finger`

Recommendation for SDK:
- Mirror these validations client-side for fast feedback.
- Keep server-side validation as source of truth.

## 4) Timing and Operation Semantics

- Enroll timeout: ~60s.
- Verify timeout: ~30s.
- On timeout/cancel, stream sends error payload `{"error":"timeout or cancelled"}`.
- Operation lock is global in provider: if another op is running, caller gets error like `operation already in progress`.

SDK should provide:
- Cancellation (AbortController for HTTP; close() for WS).
- Friendly mapping for `operation already in progress` into a typed/convenient error.

## 5) Security-Relevant Behavior That Affects SDK

- WebSocket origin checks are restricted:
  - Default browser origin allowlist: localhost (`localhost`, `127.0.0.1`, `::1`).
  - Optional env override: `FP_ADAPTER_ALLOWED_ORIGINS` (comma-separated full origins like `http://app.local:5173`).
- No auth layer yet (planned future roadmap item).

For browser SDK docs, mention:
- Backend and app should typically run on local machine.
- If app origin is non-localhost, backend must set `FP_ADAPTER_ALLOWED_ORIGINS`.

## 6) Known Backend Quirks / Compatibility Notes

- `POST /api/v1/identify` is routed but not implemented on Linux (expected 501).
- Stop endpoints return HTTP 500 when there is no active operation (`no enrollment in progress`, `no verification in progress`), not 409/400.
- `GET /api/v1/device/info` returns provider-specific keys and value types; SDK should treat as loosely typed object.
- README may mention old path/name in some places; rely on current code under `cmd/mktdp`.

## 7) Suggested JavaScript SDK API (v1)

Proposed ergonomic surface:

```ts
class MktdpClient {
  constructor(options?: { baseUrl?: string; transport?: 'sse' | 'ws' })

  health(): Promise<{ status: 'ok' | string }>
  status(): Promise<StatusResponse>
  deviceInfo(): Promise<Record<string, unknown>>

  listFingers(username: string): Promise<{ username: string; fingers: string[] }>
  deleteFinger(username: string, finger: Finger): Promise<{ deleted: boolean }>

  stopEnroll(): Promise<{ stopped: boolean }>
  stopVerify(): Promise<{ stopped: boolean }>

  enrollSSE(username: string, finger: Finger, onProgress: (p: EnrollProgress) => void, opts?: { signal?: AbortSignal }): Promise<EnrollProgress>
  verifySSE(username: string, onProgress: (p: VerifyProgress) => void, opts?: { signal?: AbortSignal }): Promise<VerifyProgress>

  enrollWS(username: string, finger: Finger, onProgress: (p: EnrollProgress) => void): Promise<EnrollProgress>
  verifyWS(username: string, onProgress: (p: VerifyProgress) => void): Promise<VerifyProgress>
}
```

Types to include:
- `Finger` union literal of all allowed strings.
- `StatusResponse`, `EnrollProgress`, `VerifyProgress`, `ApiErrorShape`.
- `SDKError` with `code`, `message`, `status?`, `cause?`, `raw?`.

## 8) Streaming Parser Guidance (Important)

For SSE (`fetch` + `ReadableStream`):
- Parse by frame delimiter `\n\n`.
- Handle chunk boundaries (buffer incomplete frame between reads).
- Parse lines beginning with `data:`.
- JSON parse payload; if object has `error`, reject/throw typed error immediately.
- Resolve final promise on first progress where `done === true`.

For WebSocket:
- First send init payload.
- Parse each message as JSON.
- If payload has `error`, close and reject.
- Resolve on `done === true`.

## 9) Initial SDK Milestones

1. Scaffold package (`src/index.ts`, `src/types.ts`, `src/errors.ts`, `src/validators.ts`, `src/transports/{http,sse,ws}.ts`).
2. Implement non-stream REST methods.
3. Implement SSE enroll/verify with cancellation and robust frame parsing.
4. Implement WS enroll/verify.
5. Add runtime validation and typed errors.
6. Add tests with mocked fetch/WS.
7. Add minimal browser + Node examples.

## 10) Test Matrix for SDK

Happy paths:
- health/status/device info
- enroll SSE complete
- verify SSE complete (verified true/false)
- enroll WS complete
- verify WS complete

Error paths:
- invalid username/finger rejected client-side
- server returns HTTP error JSON
- stream emits `{"error":"..."}` mid-stream
- operation already in progress
- timeout/cancel
- malformed JSON chunk/message

## 11) Backend References

- API server: `internal/api/server.go`
- Models: `internal/models/types.go`
- Linux provider behavior/status strings: `internal/biometric/linux.go`
- Entrypoint/default bind: `cmd/mktdp/main.go`

