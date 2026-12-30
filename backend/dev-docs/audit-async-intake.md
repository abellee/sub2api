# Audit SDK ordered asynchronous handoff

The main-site source pins SDK `2026.12.29.1`, commit
`27f27537af2f1c745509d705c2be68a245eadeb5`. This updates the source dependency;
running services adopt it only after rebuilding and deploying the main site.
The SDK reuses existing Relay connection settings and collection policies.
Upgrading the main-site image does not update Relay or Console.

A durable Relay acknowledgement can arrive before the local write window closes.
Frames still awaiting confirmation use the SDK's dedicated PostgreSQL queue.
Payloads, ordering indexes and per-frame retry counts live on disk, rather
than retaining a Go index for every pending frame. The Relay's `sdk_intake_bytes` sets an upper bound (default 68 MiB).
On Linux the SDK also limits intake based on host and cgroup memory headroom.
Lowering the limit preserves accepted data and rejects new frames while over
the limit. Legacy `allow` settings do not bypass this protection. Upload
payload budgets remain independently bounded.

Storage is PostgreSQL-only, as in the previously pinned `2026.12.07.2`.
Existing PostgreSQL spools and pending frames are preserved. Legacy SQLite/qlog
spools are rejected, not imported or deleted. The SDK never uses the main-site
business database implicitly. See the [storage release notes](../audit-sdk/docs/releases/sdk-2026.12.07.2.md).
Ten actual delivery failures for a frame still retire and clean the whole
request's remaining local data. Relay HTTP 423 pauses delivery without counting
toward that limit. Disabling collection retains requests that Relay has not
started; already-started requests keep draining. Re-enabling resumes the backlog.
See [paused delivery](../audit-sdk/docs/releases/sdk-2026.12.09.1.md).

New writes also check physical spool usage and filesystem free space. Background
maintenance reclaims dead files and compacts fragmented payloads every five
seconds within bounded work budgets, preserving unconfirmed data. See
[disk admission and reclamation](../audit-sdk/docs/releases/sdk-2026.12.11.1.md).

The [current SDK](../audit-sdk/docs/releases/sdk-2026.12.29.1.md) can temporarily
raise its Linux intake budget under low memory pressure. The Relay and cgroup
limits still apply. Relay can also enable [gzip for batch uploads](../audit-sdk/docs/releases/sdk-2026.12.27.1.md)
without restarting the gateway.

**Rollback to 2026.12.24.1** requires planning before the first start. The SDK
reads V1 and V2 queues and switches to V3 before reusing matching data within
one request. Set `AUDIT_SDK_DISABLE_FRAME_DEDUP=true` before starting the new
binary if the old binary must be able to reopen the queue immediately.
Once V3 is in use, run the new SDK with `AUDIT_SDK_DISABLE_PAYLOAD_COMPRESSION=true`,
drain compressed and referenced frames, then restart the new SDK with the same
flag. Verify that `.queue-journal-v1` reads `AUDIT-SDK-POSTGRES-1` before
downgrading. Never edit the marker or delete the queue. See the
[queue format and rollback guide](../audit-sdk/docs/releases/sdk-2026.12.28.1.md).

The gateway calls `CaptureRequest`, `Part`, `ObserveUpstream` and `Complete`.
Those calls copy mutable bytes/headers, establish context and assign request
sequence numbers synchronously. SDK channels and their receiver goroutines
then own ordering, storage, sending, retries and confirmations. No gateway
payload queue, disk spool or retry worker is added. A full SDK channel expands
within the shared memory admission budget; frames over the limit are rejected
without blocking business requests. Existing collection policy, credentials
and connection settings are unchanged.
The compatible `/responses` handler refreshes its saved context after capture
starts, so account selection and forwarding retain the newly created session.

The gateway already uses the direct capture API recommended by `2026.12.08.3`;
no adapter rewrite is required. The SDK now emits a body-free Final marker for
each client direction. Client-provided session IDs are scoped by user and API
key. Missing identities use the user-message anchor chain, then a generated ID;
generated IDs do not prove conversation continuity. Only fully captured
successful requests claim anchors. The bounded memory index expires after 48
hours and persists links to the SDK's own `sdk_session_links` table for warm-up.
Planning runs off the business path without database reads. See the
[SDK release notes](../audit-sdk/docs/releases/sdk-2026.12.08.3.md) for matching limits.

`Complete` defers final response metadata and end until already-started body
reads/closes have submitted their last observations. It returns without waiting
for those operations. Gin writers, contexts and live headers are never accessed
by SDK background workers. Upstream I/O and business errors remain synchronous
at the same transport seam; capture failures cannot replace their result.
Body close frames also wait behind already-started reads, so Relay's assembler
cannot discard a late final fragment after it has processed close.

SDK initialization happens before accepting HTTP traffic. Shutdown first drains
HTTP requests and then calls SDK `Shutdown` using the **same existing five-second
deadline**. SDK stops accepting new capture operations, joins registered reads,
drains its channels and waits for accepted data to be persisted or confirmed.
It need not wait for Relay to confirm data already safely journaled. A timeout
returns a logged error; SDK cleanup continues in the background while the host
finishes its existing cleanup. A stuck filesystem cannot indefinitely hold this
call. Forced exit or expiration can lose memory-only frames, pending response
metadata/end and observations from unfinished requests. Persisted, unconfirmed
frames resume on restart; they must not be deleted or have a second process open
the spool while the first SDK is still closing.

The gitlink and `audit-sdk.lock.json` pin a committed SDK. The build verifier
checks every production Go source plus module files, rejects modified/missing
or extra Go files, and checks the gitlink when building from Git. Both Docker
source builds and GoReleaser verify these inputs; SDK revision is injected into
the executable and shown by `sub2api -version`. The release workflow verifies
the linked SDK revision in the built executable before publishing its image.

This is asynchronous handoff, not a zero-cost promise. Copies, short sequencing
locks, channel allocation, scheduling and garbage collection still share the
host process. Continued backlog can exhaust its memory. The integration tests
exercise controlled stalls and concurrency, not an arbitrary production load.
