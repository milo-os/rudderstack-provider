# Backfill

Status: design, not built (phase 6).

## Why

Milestones are computed in BigQuery from the event history. That history
starts when production began sending, on 2026-11-25. Without a backfill, every
existing customer looks new:

- "First domain", "first project" and the other firsts fire on their next add,
  not their first.
- "More than N" counts start at zero, and a removal of anything made before
  launch has no matching add.
- The 553 existing users have no `Signed Up`.

The backfill writes the history that happened before live sending, so the
milestone queries see each customer as they are. It never reaches Loops, and
turning milestones on for marketing sends no email about the past (see
[Turning milestones on](#turning-milestones-on)).

## Three periods

| Period | Source | What it sends |
|---|---|---|
| Before 2026-01-18 00:00 UTC | **Snapshot** of what exists today | Users and organizations created before the boundary, and resources created before it that still exist |
| 2026-01-18 to 2026-11-25 04:00 UTC | **Replay** of the activity system's audit history | Every event the rules match, as live would have sent it, plus the opening state of objects that predate the boundary |
| From 2026-11-25 04:00 UTC | Live provider | Already in BigQuery |

The boundaries:

- **2026-01-18.** The activity system's audit history in production starts
  during 2026-01-17 and nothing before it exists. 2026-01-18 is the first full
  day. From then on the history is complete: monthly user creates in it match
  Milo's users to within one or two. Of today's 553 users, 156 were created
  before the boundary and 397 from it.
- **2026-11-25 04:00 UTC.** `DRY_RUN=false` reached production in infra
  release v0.84.487, published at 03:52. Until then the provider only logged
  calls, so the replay covers the dry-run weeks too.

**Duplicates.** Where two periods describe the same event they send the same
messageId, and the milestone queries keep one row per messageId. That is the
guarantee. RudderStack's own messageId deduplication covers a short window at
most and is not relied on.

## Part 1: users and organizations

Read from Milo, for users and organizations created before the boundary:

- each User: `Signed Up` with `originalTimestamp` = `creationTimestamp`, and
  `identify` with the email
- each Organization: `group` with `name` and `displayName`

messageIds are `backfill/<uid>/<rule>`. Users and organizations created from
the boundary come from the replay instead, with their live messageIds.

## Part 2: replay

The activity system keeps every audit event at `RequestResponse` level in
ClickHouse. Production never deletes them: after 90 days they move to cold
storage. Its `AuditLogQuery` API serves any past window of up to 30 days, 1000
events a page, platform-wide.

The backfill command:

1. Reads one day at a time, oldest first: write verbs only (`create`,
   `update`, `patch`, `delete`) on the resources the rules match, successful
   responses only. Busy months time out as a single query, so a day is the
   unit.
2. Turns each result into the same `audit.Event` the live consumer decodes
   from `AUDIT_EVENTS`, and runs it through the same rule evaluation,
   organization resolution and exclusions as live.
3. Sends the calls through the same RudderStack client, with the event's time
   as `originalTimestamp`.

What this gives:

- Attribution exactly as live: who acted, which organization, `changeSource`
  human, automation or system.
- The same messageId as live (`<auditID>/<rule>`), so the overlap around
  2026-11-25 collapses in the queries.
- Removes paired with their adds, including objects that predate the
  boundary (next section).

### Objects that predate the boundary

A domain created on 2026-01-10 and deleted on 2026-02-01 appears in the replay
only as a delete, and not in today's snapshot at all. Sent as it is, its
organization's count would end one low.

The replay therefore tracks, per object, whether it has seen the object's
create. When the first event it meets for an object is an update or a delete,
the object existed at the boundary. Before sending that event, the command
sends the object's add, built from the event's object:

- `originalTimestamp` is the object's `creationTimestamp` when the event
  carries it, otherwise the boundary.
- messageId is `backfill/<object uid>/<rule>`, the same key the snapshot uses.
  An object that predates the boundary and still exists is found by both, and
  the shared messageId keeps one add. The UID is found in this order:
  1. the event's object, or `objectRef.uid`;
  2. otherwise, today's object with the same project, resource, namespace and
     name, if it was created before the boundary. The snapshot already lists
     today's objects, so this is a lookup, not another read. An object of the
     same name created after the boundary is a different object and is not
     used;
  3. otherwise the object is gone, and the snapshot never sees it, so the key
     is the project, resource, namespace and name.
- Marked `backfill: "boundary"`, and counted for the organization only, like
  the snapshot.

The set of objects seen is saved with the per-day progress, so a resumed run
makes the same decisions.

### What the replay leaves out

- **Reads.** `Active` and `datumctl Used` match every request, including
  `get` and `list`, which is most of the history by volume, and the query API
  cannot filter on user agent. The replay sends only the write requests these
  two rules match, marked `backfill: "replay-writes-only"`. "First datumctl
  access" for existing users therefore means their first datumctl write in the
  history. Milestones that need reads are gated on live data (see below).
- **The once-per-day limiter.** It is bypassed. The messageIds for `Active`
  and `datumctl Used` are already one per rule, subject and day, so repeats
  collapse in the queries.
- **Organization resolution.** The live resolver maps a project to its
  organization from today's projects. A project deleted since has no entry, so
  its events carry no `groupId`. The replay first builds the map from every
  project create in the history, then falls back to today's.

Every other replayed call is marked `backfill: "replay"`.

### Load on the activity store

About ten months of history, most of it past 90 days and in cold storage, is
a large read on a production service. The command:

- runs one query at a time with a configurable rate limit,
- runs outside working hours, agreed with the activity system's owners,
- reports in the dry run how long each day took to read, which estimates the
  real run and shows whether the rate limit needs to change.

Progress is recorded per day. A rerun of a day sends the same messageIds, so a
failed run resumes without duplicates.

## Part 3: snapshot before the boundary

For resources that still exist and were created before 2026-01-18, the
command lists every project's domains, zones, proxies, tunnels, network load
balancers, workloads, record sets, service accounts and keys, and every
organization's projects and memberships. For each, it builds a create audit
event from the current object, with `requestReceivedTimestamp` set to the
object's `creationTimestamp`, and runs it through the same rules.

- **messageId** is `backfill/<object uid>/<rule>`, shared with the boundary
  adds above.
- **Marked** `backfill: "snapshot"`.
- **Counted for the organization only.** No project or organization in
  production records its creator, and today's members of an organization are
  not necessarily who created something a year ago. Snapshot and boundary
  calls are sent with the organization as `anonymousId` and no `userId`. They
  count towards organization milestones and never towards a person's.
- **Lost**: anything created and deleted before the boundary. Today's counts
  are unaffected.

## Delivery

- **BigQuery only.** The backfill sends through its own RudderStack source,
  connected to BigQuery and not to Loops.
- Its own write key, as a Secret like the provider's.
- Calls are batched and sent as live sends them, with `sentAt` stamped so
  RudderStack keeps each event's own time.
- Exclusions (`EXCLUDE_USERS`, `EXCLUDE_PROJECTS`, `EXCLUDE_ORGS`) are the
  production lists.

Live calls from 2026-11-25 to 2026-12-01 include the QA synthetics account,
which was excluded from production only on 2026-12-01. The milestone queries
filter that account and project out.

## Turning milestones on

The backfill keeps history out of Loops, but the milestone tables it feeds
will show thousands of milestones reached in the past. The first sync from
those tables to Loops must not treat them as new.

- **Activation time.** One recorded timestamp, set when marketing turns
  milestones on. Milestones reached before it are history; from it, they are
  news.
- **History is recorded, never sent.** The sync writes every milestone to the
  contact as a property, for segments. Campaigns trigger only on Loops events,
  and the sync sends an event only for a milestone reached at or after the
  activation time.
- **Sent once.** The sync records each (person, milestone) event it sends in
  a ledger table, and sends it with that pair as its idempotency key. A retry
  or a rerun finds the pair recorded and sends nothing.
- **No personal "first" from inferred history.** The 156 users from before the
  boundary may have no person-attributed history: their early resources count
  for their organization only. A personal "first X" counts as already reached
  at activation when any organization the person belongs to already had X
  then.
- **Milestones that need reads wait for live data.** Inactivity over 14 days
  and datumctl frequency need 14 days of live `Active` and `datumctl Used`.
  They switch on no earlier than 2026-12-09 04:00 UTC, and later if live
  delivery had a gap in that window.

## Acceptance tests

Each test runs against recorded data in the tests of the part it covers, and
again on production data before marketing is turned on.

1. **A deletion across the boundary leaves the right count** (backfill). A
   domain created on 2026-01-10 and deleted on 2026-02-01: the replay sends a
   boundary add, then the remove. The domain contributes 0 to its
   organization's final count, not -1. Two variants cover the UID lookup: a
   surviving object whose first replayed event has no UID gets one add, shared
   with the snapshot; and a same-named object created after the boundary does
   not lend its UID.
2. **Turning marketing on sends no historical email** (Loops sync, phase 7).
   Customer A's first domain was added before the activation time; customer
   B's first domain is added after it. On activation, A gets 0 events and B
   gets exactly 1. A retry of the same sync sends 0 more to either.

## Running it

A one-off Kubernetes Job in the core control plane, using the provider's
image with a `backfill` subcommand.

1. **Dry run**: reads everything and sends nothing. Logs, per rule and month,
   how many calls it would send and how long each day took to read. This
   sizes the RudderStack bill and the real run before anything is sent.
2. **Part 1, then Part 3, then Part 2.** Part 3 comes before the replay
   because the replay looks up its list of today's objects for UIDs. The order
   does not matter to the queries, and it makes the smallest parts checkable
   first.
3. **Verify** (below), then turn milestones on.

## Verification

- `Signed Up` count in BigQuery = Milo users created before the latest run.
- Per organization and resource type: adds minus removes in BigQuery = what
  exists in Milo today, excluding excluded accounts. Any difference names the
  organization and resource type to look at.
- The two acceptance tests, on production data.
- Spot checks: a few customers from each period, against their resources in
  Milo.

## Open questions

| Question | Why it matters |
|---|---|
| RudderStack event volume and cost of the replay | The dry run answers it |
| A run window and rate limit the activity system's owners accept | Load on production |
| Who sets the activation time, and whether Loops campaigns can be limited to event triggers | Turning milestones on |

## Size

About 5 to 6 days: the `backfill` subcommand with its three parts, boundary
handling and dry-run mode; tests against recorded audit events, including the
first acceptance test; the Job and Secret in infra; and one supervised
production run. The activation rules belong to the Loops sync (phase 7) and
are sized with it.
