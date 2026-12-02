# Audit SDK ordered asynchronous handoff

The main-site source pins SDK `2026.12.02.3`, commit
`8b971cef013992f07bd9d4b5562aa1e28a873bc1`. This updates the source dependency;
running services adopt it only after rebuilding and deploying the main site.
The SDK reuses existing Relay connection settings and collection policies.
Upgrading the main-site image does not update Relay or Console.

Accepted capture frames now enter a local SQLite WAL queue before delivery.
Payloads, ordering indexes and per-frame retry counts live on disk, rather
than retaining a Go index for every pending frame. Memory intake follows the
Relay's `sdk_intake_bytes` exactly, including values above 256 MiB; the default
is 68 MiB only when neither the live nor cached policy supplies a value.
Lowering the limit preserves accepted data and rejects new frames while over
the limit. Legacy `allow` settings do not bypass this protection. SQLite page
cache and upload payload budgets remain independently bounded. The main site's
SQLite dependency is also upgraded to the SDK's required version.

First startup migrates existing qlog data before sending queued events. Back up
the entire spool after a clean shutdown and allow extra disk space and time
for migration. Once migrated, the old SDK refuses to open the new queue; do
not roll back by deleting the new database or restoring stale data over it.
`pending/sdk-queue-v2.sqlite`, `-wal` and `-shm` belong together. Never copy or
delete just one of these files while running. `sdk_index_persistence` remains
syntactically compatible, but new indexes are local disk indexes reported as
`index_backend=disk-bounded`; Redis snapshots no longer back the new queue.

Queue retention and WAL checkpoints run on separate background connections.
The 16 MiB WAL maintenance target is not a hard disk cap; blocked readers may
delay reclamation. Ten actual delivery failures for a frame still retire and
clean the whole request's remaining local data. See the SDK's release notes
for [storage migration](../audit-sdk/docs/releases/sdk-2026.12.02.1.md),
[maintenance](../audit-sdk/docs/releases/sdk-2026.12.02.2.md) and
[Relay memory limits](../audit-sdk/docs/releases/sdk-2026.12.02.3.md).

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
