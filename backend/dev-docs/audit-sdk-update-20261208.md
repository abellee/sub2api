# Audit SDK update — 2026-12-08

- Pin private release `sdk-2026.12.08.3`, commit `8c13f1564b5d7321a081411fef0b301605604b59`, replacing `sdk-2026.12.07.2`. Gitlink, module version and build-input manifest agree. SDK production sources are unchanged from the release.
- Existing `CaptureRequest` / `ObserveUpstream` / `Part` / `Complete` integration already matches the recommended API. Host regression assertions now check both client Final markers, scoped extracted identities and generated identity provenance.
- Host build and 12 related tests pass using a disposable local PostgreSQL database; none skipped. SDK vet passes.
- Unmodified SDK full race run: 595 test/subtest passes, one failed test, three conditional skips (Redis snapshot, sustained PostgreSQL soak and real-sample replay). No production samples were borrowed.
- The failing `TestConcurrentChannelRetirementAndShutdownLoseNoAcceptedFrames` assumes at least 48 admitted frames after 24 Begin + small Part calls. New small-write coalescing can leave only the 24 Begin frames admitted when shutdown wins. The observed admitted/persisted counts match and pending is zero. Original targeted rerun: one pass, two failures.
- A temporary Go test overlay changes only the initial small Part to the SDK's existing `rawPart` test helper, ensuring its minimum admitted-frame premise. Three targeted race runs pass. This diagnoses the stale fixture; it does not turn the unmodified full suite into a passing run. The overlay is outside the SDK checkout and is not committed.
- The versioned private CI source bundle fits the existing ten-part loader. No SDK source is added to the public repository.

This source update does not deploy the main site, modify live settings, open production queues or update Relay/Vault. Production adoption requires a separate main-site build and deployment. Conversation anchors can miss or ambiguously match histories; generated session IDs are not proof of a real conversation.
