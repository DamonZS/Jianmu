# Incremental usage feed

`internal/usage` owns the canonical request ledger and its persistent change
feed. `internal/usageapi` formats both the existing offset-based Usage response
and the feed with the same agent, provider, account and public-model names.
The Usage page's interface and layout are unchanged.

## Reading and persistence

[`FeedReadContext`](../../internal/usage/feed.go) accepts `start` to read the
current ledger, `now` to obtain a position without returning historical rows,
or the opaque cursor from an earlier response. Its limit defaults to 100 and
is capped at 500. Rows have stable IDs and increasing sequence numbers.
Changed rows are returned again under the same ID; removed rows become
tombstones. Cursors bind to the filters and gateway key that issued them.

The journal is `usage-feed.jsonl`, beside the provider settings file. Changes
are appended before a response is returned. Restarting reloads the journal;
the first ledger read after restart is complete. Tombstones are retained for
30 days. Invalid, expired, reset and differently filtered cursors return
typed `FeedError` values rather than silently omitting changes. A journal
write failure fails the read.

[`feed_window.go`](../../internal/usage/feed_window.go) compares gateway-log
snapshots, session-file fingerprints, shared days and Codex identities. It
reads from the earliest affected time, with five minutes of clock skew,
ten minutes of matching context and an additional day of gateway records.
Metadata changes, a rewritten log prefix, unknown kept-call sources and
startup require a complete read. A caught-up cursor reads no ledger while
the request-state key is unchanged. Paging uses a sequence index and a
short-lived memo rather than sorting every feed entry for each page.

This retains upstream c2e4cd52's limits: requests lasting more than a day or
gateway/session clocks differing by more than five minutes can exceed the
matching window. `callPrint` hashes every field in this checkout's
`sessions.Call` and its embedded tokens; the reflection test fails when a
new field is not covered. This checkout has no `sessions.Call.Credits`:
native Qoder-credit parsing is outside this port. Existing gateway-record
credits remain part of the row's feed version.

## API and caller boundary

[`usageapi.FeedContext`](../../internal/usageapi/feed.go) returns `rows`,
`deleted`, `next_cursor` and `has_more`. Each row includes its ID, sequence,
origin and source-provided identifiers. A native message ID comes from
`sessions.Call.Msg` through `logRecord`; it is not added to persisted records
or the existing ledger JSON. Vendor request IDs, native response IDs and
client-facing response IDs remain separate.

[`query_gate.go`](../../internal/usage/query_gate.go) bounds simultaneous
reads and waiting readers. Canceled waiters return without reading;
overflow returns `ErrQueryBusy`. Both packages expose context-aware page
functions for HTTP callers. An in-progress read completes and can be reused.

`GET /v1/jianmu/usage/requests?cursor=start` opens the feed. Pass the returned
`next_cursor` on later requests. A held key receives its own calls and
tombstones, and network responses omit client IPs. Invalid or differently
filtered cursors return HTTP 400. Expired or reset cursors return 410.
A full reader queue returns 503 with `Retry-After: 1`. Journal errors
return 500. Requests without `cursor` retain their offset response.

## Verification

- `go test ./internal/usage ./internal/usageapi`
- `go test -count=1 -run 'Feed|CallPrint|PagesPast|GonePage' ./internal/usage ./internal/usageapi`
- `go test -race -count=3 -run 'Feed|CallPrint' ./internal/usage ./internal/usageapi`
- Run feed tests with `TZ=UTC`, `Pacific/Kiritimati` and `America/Los_Angeles`.

The tests exercise restart/replay, amended and deleted rows, filter and key
binding, cursor expiry/reset, native calls superseded by gateway records,
bounded allocations after changes, agreement with complete ledger reads,
queue cancellation and the formatted API's original-ID contract.
