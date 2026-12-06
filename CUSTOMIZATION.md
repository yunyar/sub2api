# Community QR Code Customization

This branch adds user-facing community QR codes and an admin editor while keeping the customization isolated from upstream Sub2API.

## Routes

- User page: `/community`
- Admin page: `/admin/community-qrcodes`
- User API: `GET /api/v1/community-qrcodes`
- Admin API: `GET|PUT /api/v1/admin/community-qrcodes`

The configuration is stored under the `community_qr_codes` setting key. Images are restricted to PNG, JPEG, or WebP Data URLs with a decoded size of at most 300 KB.

## Playground and image billing

The Playground shares the normal authenticated gateway, audit, usage logging, and balance billing. Chat and images use one conversation layout. Text history is account-scoped in Redis, expires seven days after creation, and supports optimistic revision checks across devices. Enable durable Redis persistence and retain its data volume. Each user can keep 30 conversations, with up to 200 messages and 256 KiB per conversation. Image previews currently remain in page memory for ten minutes and can be downloaded; leaving or refreshing clears them sooner.

Successful image generation is always billed per image, even if the channel or group has token pricing:

`user charge = per-image price × image count × group image_rate_multiplier`

The image multiplier applies even when the legacy `image_rate_independent` flag is false. Zero deliberately means free images. Text discounts and peak-hour text multipliers do not apply. Batch jobs also use this multiplier, retaining their existing batch discounts and reservation rules. Per-image price precedence remains group model image/request price, group size price, channel image/request price, then model defaults. Configure the 1K/2K/4K prices and multiplier before activation.

Account cost statistics retain their separate upstream pricing rules. A selling price below cost can still produce account costs above user charges. Historical usage is not recalculated; the new behavior takes effect after activating the updated service. Local regression checks include token-channel overrides, image counts, zero/fractional multipliers, text discount and peak-rate isolation, group pricing, batch jobs, and persisted charges.

## Playground attachments and downloadable files

The standard conversation accepts UTF-8 text/code files as reference context
and PNG/JPEG/WebP images as multimodal inputs. Binary office documents and PDFs
are not parsed: export their relevant text first. Text references travel inside
the ordinary user message, so existing group content review and usage
attribution apply. Image understanding depends on the selected model.
Reference image bytes are request-local, not persisted in seven-day history;
reselect images after refreshing or switching devices.

Files can be selected together or dragged into the Playground from either the
standard conversation or workflow view. Attachments are snapshotted per
submission, so files added while another response is streaming remain queued
for the next request. Standard chat and workflow steps can continue while a
previous response is generating; each request uses the context available when
it starts, including partial completed text and image results from workflow
steps. Concurrent workflow runs are isolated per step.

With image mode explicitly selected, reference images use the authenticated
`/api/v1/playground/images/edits` endpoint, reusing the existing image gateway,
content audit, balance holds, per-image pricing, and usage records. Unsupported
platforms return an error instead of silently generating without the reference.

Assistant text files use fenced blocks with `artifact:filename.ext` as the
language label. Download buttons produce local files from the returned content;
they do not execute code, fetch arbitrary URLs, or imply an upstream sandbox.
These textual artifacts inherit the conversation's seven-day retention.

## Stream billing protection and upstream billing audit

Downstream users are not charged when a streaming request does not finish
normally:

- the upstream ends the stream without a terminal event, errors mid-stream, or
  stalls past the data interval timeout; or
- the client disconnects before any `content_block` event was delivered (for
  example while waiting for the first token). The gateway then stops reading
  the upstream instead of draining it for billing.

A client that cancels after receiving content is still billed for the observed
usage. `gateway.bill_incomplete_stream_without_content: true` restores the
previous behaviour for the "client gone before content" case only. Waived
requests are still written to `usage_logs` with `actual_cost = 0` and their
standard cost, and are recorded in `upstream_billing_anomalies`.

`gateway.failover_max_elapsed_seconds` (default 60, 0 disables) caps how long a
single request may spend on same-account retries, account switches and backoff.
Explicit upstream balance / quota exhaustion (for example "withholding failed")
is never retried on the same account.

The admin page `/admin/upstream-billing` shows:

- the anomaly ledger: requests the upstream likely metered but downstream was
  not charged, with estimated upstream cost, CSV export and dispute status;
- daily reconciliation for sub2api-compatible upstreams whose upstream billing
  probe succeeds: upstream `/v1/usage` daily requests, standard cost, charged
  amount and observed rate versus local records and the agreed rate. Mismatches
  and a claimable estimate are flagged; it runs hourly and on demand;
- accounts currently auto-paused.

## Account auto pause and probe

Opt-in per account (account edit dialog). When the upstream returns "no
available accounts" or quota / balance limits (402, 429, insufficient quota,
withholding failed, ...) the configured number of times in a row, the account is
temporarily unschedulable and probed with the account test at the configured
interval (10-86400 s, optional probe model). A successful probe resumes it; a
successful request resets the counter. This works for pool-mode accounts too.
Disabling the feature or clearing the pause manually stops probing.

## Synchronizing upstream

Use the `sub2api-sync-upstream` skill for publication: preserve published custom
history with a merge, validate locally, push the custom branch, and verify CI,
Security Scan, and Custom image for the exact commit. Production activation
requires separate authorization. The legacy helper below rebases and must not
be used for that merge-based publication workflow.

Run from a clean `custom/community-qrcode` branch:

```bash
./tools/sync-official.sh
```

The script fetches `upstream/main`, creates a rollback tag, rebases the customization, runs focused verification, and builds a versioned `linux/amd64` image when Docker is available. It never restarts production.

Set `GO_BIN` or `PNPM_BIN` when those tools are not on `PATH`. Pushing the synchronized branch to the fork automatically builds `ghcr.io/<fork-owner>/sub2api:community-latest` and an immutable `community-<commit>` tag. The workflow only publishes an image; it never connects to or restarts production.
