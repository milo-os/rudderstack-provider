// loops-people-only, version 1
// Source: https://github.com/milo-os/rudderstack-provider/blob/main/rudderstack/transformations/loops-people-only.js
// Bump the version on every change. The copy in the RudderStack dashboard
// should carry the same first line.
//
// Loops keeps one contact per person, keyed by their Milo user ID, and
// rejects any call it cannot match to a contact with "Contact not found".
// Send it only calls about a person: their identify calls, and the track
// events they caused. Group calls, organization-level events (anonymousId),
// machine accounts and platform activity stay in the warehouse.
const MILO_USER_ID = /^[0-9]+$/;

export function transformEvent(event) {
  if (!MILO_USER_ID.test(String(event.userId ?? ""))) {
    return null;
  }
  if (event.type === "identify") {
    return event;
  }
  if (event.type !== "track") {
    return null;
  }
  // Rules on resources say who acted; rules without it (Signed Up, Active,
  // datumctl Used) only ever describe a person.
  const changeSource = event.properties?.changeSource;
  if (changeSource !== undefined && changeSource !== "human") {
    return null;
  }
  return event;
}
