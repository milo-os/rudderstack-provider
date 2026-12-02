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
milestone queries see each customer as they are.

## Three periods

| Period | Source | What it sends |
|---|---|---|
| Before 2026-01-18 00:00 UTC | **Snapshot** of what exists today | Users, organizations, and resources created before the boundary that still exist |
| 2026-01-18 to 2026-11-25 04:00 UTC | **Replay** of the activity system's audit history | Every event the rules match, as live would have sent it |
| From 2026-11-25 04:00 UTC | Live provider | Already in BigQuery |

The boundaries:

- **2026-01-18.** The activity system's audit history in production starts
  during 2026-01-17 and nothing before it exists. 2026-01-18 is the first full
  day. From then on the history is complete: monthly user creates in it match
  Milo's users to within one or two.
- **2026-11-25 04:00 UTC.** `DRY_RUN=false` reached production in infra
  release v0.84.487, published at 03:52. Until then the provider only logged
  calls, so the replay covers the dry-run weeks too.
- Each period's messageIds are the same as the next period's for the same
  event, or never collide with them, so the edges can overlap safely (see
  below).

## Part 1: users and organizations

Read from Milo, exact for everyone:

- every User: `Signed Up` with `originalTimestamp` = `creationTimestamp`, and
  `identify` with the email
- every Organization: `group` with `name` and `displayName`

Users and organizations created from 2026-01-18 are also in the replay. Their
messageIds there are `<auditID>/<rule>`; here they are
`backfill/<uid>/<rule>`. The milestone queries take the earliest `Signed Up`
per user and the latest traits, so the duplicate is harmless. To keep the
tables clean, Part 1 sends only users and organizations created before the
boundary; the replay sends the rest.

## Part 2: replay

The activity system keeps every audit event at `RequestResponse` level in
ClickHouse. Production never deletes them: after 90 days they move to cold
storage. Its `AuditLogQuery` API serves any past window of up to 30 days, 1000
events a page, platform-wide.

The backfill command:

1. Reads one day at a time, write verbs only (`create`, `update`, `patch`,
   `delete`) on the resources the rules match, successful responses only. Busy
   months time out as a single query, so a day is the unit.
2. Turns each result into the same `audit.Event` the live consumer decodes
   from `AUDIT_EVENTS`, and runs it through the same rule evaluation,
   organization resolution and exclusions as live.
3. Sends the calls through the same RudderStack client, with the event's time
   as `originalTimestamp`.

What this gives:

- Attribution exactly as live: who acted, which organization, `changeSource`
  human, automation or system.
- The same messageId as live (`<auditID>/<rule>`). Where the replay overlaps
  live sending around 2026-11-25, RudderStack and the milestone queries drop
  the duplicate.
- Removes paired with their adds, so counts come out right.

What it leaves out:

- **Reads.** `Active` and `datumctl Used` match every request, including
  `get` and `list`, which is most of the history by volume, and the query API
  cannot filter on user agent. The replay sends only the write requests these
  rules match. Inactivity and datumctl frequency look back 14 days, which live
  data already covers. "First datumctl access" for existing users becomes
  their first datumctl write in the history, not their first read.
- **The once-per-day limiter.** It is bypassed. The messageIds for `Active`
  and `datumctl Used` are already one per rule, subject and day, so repeats
  collapse in RudderStack and in the queries.
- **Organization resolution.** The live resolver maps a project to its
  organization from today's projects. A project deleted since has no entry, so
  its events carry no `groupId`. The replay first builds the map from every
  project create in the history, then falls back to today's.

Progress is recorded per day. A rerun of a day sends the same messageIds, so
a failed run resumes without duplicates.

## Part 3: snapshot before the boundary

For resources that still exist and were created before 2026-01-18, the
command lists every project's domains, zones, proxies, tunnels, network load
balancers, workloads, record sets, service accounts and keys, and every
organization's memberships and projects. For each, it builds a create audit
event from the current object, with `requestReceivedTimestamp` set to the
object's `creationTimestamp`, and runs it through the same rules.

- **messageId** is `backfill/<object uid>/<rule>`, so it never collides with
  the replay or live.
- **Marked**: the command adds `backfill: "snapshot"` to each call's
  properties, so the queries can tell an approximate row from a real one.
- **Who acted is unknown.** No project or organization in production records
  its creator. The command credits the organization's sole member when it has
  exactly one, and otherwise sends the call with the organization as
  `anonymousId` and no `userId`. Organization-level milestones count both;
  user-level milestones count only the first. See open questions.
- **Lost**: anything created and deleted before the boundary. Today's counts
  are unaffected, but a "first X" for one of the 156 users from before the
  boundary can come out later than it was.

## Delivery

- **BigQuery only.** The backfill sends through its own RudderStack source,
  connected to BigQuery and not to Loops. Otherwise Loops would run campaigns
  on actions taken months ago.
- Its own write key, as a Secret like the provider's.
- Calls are batched and sent as live sends them, with `sentAt` stamped so
  RudderStack keeps each event's own time.
- Exclusions (`EXCLUDE_USERS`, `EXCLUDE_PROJECTS`, `EXCLUDE_ORGS`) are the
  production lists.

Live calls from 2026-11-25 to 2026-12-01 include the QA synthetics account,
which was excluded from production only on 2026-12-01. The milestone queries
filter that account and project out.

## Running it

A one-off Kubernetes Job in the core control plane, using the provider's
image with a `backfill` subcommand.

1. **Dry run**: reads everything and sends nothing. Logs, per rule and month,
   how many calls it would send. This sizes the RudderStack bill before
   anything is sent.
2. **Part 1, then Part 3, then Part 2.** The order does not matter to the
   queries; this order makes the smallest parts checkable first.
3. **Verify** (below), then switch milestones on for marketing.

## Verification

- `Signed Up` count in BigQuery = Milo users created before the latest run.
- Per organization and resource type: adds minus removes in BigQuery = what
  exists in Milo today, excluding excluded accounts. Any difference names the
  organization and resource type to look at.
- Spot checks: a few customers from each period, against their resources in
  Milo.

## Open questions

| Question | Why it matters |
|---|---|
| How to read organization memberships. A platform-wide list returns 4 for 569 organizations, so they have to be read per organization | Part 3's attribution |
| Whether crediting an organization's sole member is good enough for per-user milestones of the 156 users from before the boundary | Accuracy of their firsts |
| RudderStack event volume and cost of the replay | The dry run answers it |

## Size

About 4 to 5 days: the `backfill` subcommand with its three parts and
dry-run mode, tests against recorded audit events, the Job and Secret in
infra, and one supervised production run.
