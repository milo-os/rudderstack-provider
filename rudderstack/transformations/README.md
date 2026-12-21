# RudderStack transformations

JavaScript that RudderStack runs on events before it sends them to one
destination. RudderStack does not read this directory: a change here is
pasted into the RudderStack dashboard by hand, under Collect →
Transformations. Keep the two the same.

| File | Attached to | Does |
|---|---|---|
| `people-only.js` | The Resend webhook (to resend-provider), and Loops after its next edit | Sends only `identify` calls and the `track` events a person caused, keyed by a numeric Milo user ID. Drops `group` calls, organization-level events, machine accounts and platform activity. Same rules as `loops-people-only.js`, without the destination in its name. |
| `loops-people-only.js` | Loops destination only | The version Loops runs today. Sends Loops only `identify` calls and the `track` events a person caused, keyed by a numeric Milo user ID. Drops `group` calls, organization-level events, machine accounts and platform activity, which Loops rejects with `Contact not found`. Delete it when Loops is retired (#43). |

The BigQuery destination has no transformation: the warehouse keeps every
event, and the milestone queries filter there.

## Testing

```sh
make test-transformations
```

The tests run each file's `transformEvent` against sample events with
Node.js's built-in test runner. CI runs them when this directory changes.

## Changing a transformation

1. Change the file and its tests here, bump the version on its first line,
   and merge the pull request.
2. In the dashboard, open the transformation, paste the whole file, use
   **Run Test** with a sample event, and save.
3. Watch the destination's Event Failures and Live Events for the change.

To check which version Loops runs, compare the first line of the dashboard
copy with the first line of the file on `main`.

A test in `internal/pipeline` fails if a track rule in `config/rules` sent
under a userId neither sets `changeSource` nor matches only requests a
person made. The Loops transformation relies on that: it passes a track
event without `changeSource` as caused by a person.
