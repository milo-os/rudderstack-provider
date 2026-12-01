# RudderStack transformations

JavaScript that RudderStack runs on events before it sends them to one
destination. RudderStack does not read this directory: a change here is
pasted into the RudderStack dashboard by hand, under Collect →
Transformations. Keep the two the same.

| File | Attached to | Does |
|---|---|---|
| `loops-people-only.js` | Loops destination only | Sends Loops only `identify` calls and the `track` events a person caused, keyed by a numeric Milo user ID. Drops `group` calls, organization-level events, machine accounts and platform activity, which Loops rejects with `Contact not found`. |

The BigQuery destination has no transformation: the warehouse keeps every
event, and the milestone queries filter there.

## Testing

```sh
make test-transformations
```

The tests run each file's `transformEvent` against sample events with
Node.js's built-in test runner. CI runs them when this directory changes.

## Changing a transformation

1. Change the file and its tests here, and merge the pull request.
2. In the dashboard, open the transformation, paste the new code, use
   **Run Test** with a sample event, and save.
3. Watch the destination's Event Failures and Live Events for the change.
