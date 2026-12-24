package pipeline

import (
	"maps"
	"slices"
	"testing"
)

// billingEvent is the audit event for billing or stripe-provider recording a
// timeline Event with reason on an object of kind in globex's namespace. Like
// stripeEvent, the controller acts outside any organization scope and the
// Event carries its organization as an annotation.
func billingEvent(t *testing.T, auditID, reason, kind, message string) *fakeMsg {
	t.Helper()
	return auditMsg(t, map[string]any{
		"auditID":   auditID,
		"user":      map[string]any{"username": "system:serviceaccount:billing-system:billing-controller-manager", "uid": "billing-sa"},
		"userAgent": "billing/v0.40.0",
		"objectRef": map[string]any{"apiGroup": "", "resource": "events", "namespace": "organization-globex", "name": "inv-2026-11.18a2b3c4d5e6f7a8"},
		"responseObject": map[string]any{
			"metadata": map[string]any{
				"name": "inv-2026-11.18a2b3c4d5e6f7a8",
				"annotations": map[string]any{
					"platform.miloapis.com/scope.type":      "Organization",
					"platform.miloapis.com/scope.name":      "globex",
					"event.billing.miloapis.com/currency":   "USD",
					"event.billing.miloapis.com/amount":     "482.19",
					"event.billing.miloapis.com/card-last4": "4242",
				},
			},
			"reason":         reason,
			"message":        message,
			"type":           "Normal",
			"involvedObject": map[string]any{"kind": kind, "namespace": "organization-globex", "name": "inv-2026-11"},
		},
		"annotations": map[string]any{"platform.miloapis.com/scope.type": "global"},
	})
}

func TestSampleBillingEvents(t *testing.T) {
	// Each billing timeline Event is an organization event. The detail
	// annotations (amounts, card digits) are never sent.
	for _, tc := range []struct {
		reason, kind, message, event string
	}{
		{"InvoiceIssued", "Invoice", "Invoice issued.", "Invoice Issued"},
		{"InvoicePaymentSucceeded", "Invoice", "Invoice paid.", "Invoice Payment Succeeded"},
		{"InvoicePaymentFailed", "Invoice", "Payment attempt 2 failed.", "Invoice Payment Failed"},
		{"InvoicePastDue", "Invoice", "Invoice is past due: it was due 2026-12-01T00:00:00Z.", "Invoice Past Due"},
		{"InvoiceVoided", "Invoice", "Invoice voided.", "Invoice Voided"},
		{"InvoiceMarkedUncollectible", "Invoice", "Invoice marked uncollectible.", "Invoice Marked Uncollectible"},
		{"InvoiceSent", "BillingAccount", "Invoice emailed to the customer.", "Invoice Sent"},
		{"PaymentMethodFailed", "PaymentMethod", "Payment method could not be added.", "Payment Method Failed"},
		{"PaymentMethodExpiringSoon", "PaymentMethod", "Card expires at the end of this month.", "Payment Method Expiring Soon"},
		{"PaymentMethodExpired", "PaymentMethod", "Card has expired.", "Payment Method Expired"},
		{"InvoicingPastDue", "BillingAccount", `Invoice "inv-2026-11" is past due.`, "Invoicing Past Due"},
		{"InvoicingCurrent", "BillingAccount", "Billing account has no past-due invoices.", "Invoicing Current"},
		{"PaymentTermsEnded", "BillingArrangement", "Arrangement ended at 2026-12-31T00:00:00Z.", "Payment Terms Ended"},
	} {
		t.Run(tc.event, func(t *testing.T) {
			p, sub := sampleProcessor(t)
			p.Handle(billingEvent(t, "a1", tc.reason, tc.kind, tc.message))

			if got := events(sub); !slices.Equal(got, []string{tc.event}) {
				t.Fatalf("events = %v, want only %q", got, tc.event)
			}
			c := callFor(t, sub, tc.event)
			want := map[string]any{"name": "inv-2026-11", "namespace": "organization-globex", "summary": tc.message}
			if c.UserID != "" || c.AnonymousID != "globex" || c.Context["groupId"] != "globex" || !maps.Equal(c.Properties, want) {
				t.Fatalf("call = %+v, want properties %v", c, want)
			}
		})
	}
}

func TestSampleBillingEventsIgnoreOtherReasonsAndKinds(t *testing.T) {
	// Staff-only reasons, a matching reason on the wrong kind, and unrelated
	// Events neither send nor count as rule errors.
	rulesChecked := []string{"invoice-issued", "invoice-sent", "payment-method-failed", "invoicing-past-due", "payment-terms-ended"}
	before := map[string]float64{}
	for _, r := range rulesChecked {
		before[r] = ruleErrors(t, r)
	}
	p, sub := sampleProcessor(t)
	p.Handle(billingEvent(t, "a1", "InvoiceLineAdded", "BillingAccount", "Line added."))
	p.Handle(billingEvent(t, "a2", "InvoiceIssued", "PaymentMethod", "Invoice issued."))
	p.Handle(auditMsg(t, map[string]any{
		"auditID":        "a3",
		"objectRef":      map[string]any{"apiGroup": "", "resource": "events", "namespace": "default", "name": "e1"},
		"responseObject": map[string]any{"metadata": map[string]any{"name": "e1"}},
	}))

	if len(sub.calls) != 0 {
		// The default test user is a person using datumctl, so a3 also
		// sends Active and datumctl Used; anything else is a billing rule.
		for _, c := range sub.calls {
			if c.Event != "Active" && c.Event != "datumctl Used" {
				t.Fatalf("unexpected call %+v", c)
			}
		}
	}
	for _, r := range rulesChecked {
		if after := ruleErrors(t, r); after != before[r] {
			t.Fatalf("%s: rule errors went from %v to %v", r, before[r], after)
		}
	}
}

func TestSampleBillingEventForExcludedOrganization(t *testing.T) {
	p, sub := sampleProcessor(t)
	p.Exclude = NewExclusions(nil, nil, []string{"globex"})
	p.Handle(billingEvent(t, "a1", "InvoiceIssued", "Invoice", "Invoice issued."))
	if len(sub.calls) != 0 {
		t.Fatalf("calls = %+v, want none for an excluded organization", sub.calls)
	}
}

// billingRequest is a request on a billing resource in acme's namespace.
func billingRequest(verb, resource, name string, user, object map[string]any) map[string]any {
	return map[string]any{
		"verb":           verb,
		"user":           user,
		"userAgent":      "Mozilla/5.0",
		"objectRef":      map[string]any{"apiGroup": "billing.miloapis.com", "resource": resource, "namespace": "organization-acme", "name": name},
		"responseObject": object,
	}
}

var staff = map[string]any{"username": "jo@datum.net", "uid": "staff-1"}

func TestSampleInvoiceTermsApplied(t *testing.T) {
	// Only the payment option leaves the platform: not the legal name,
	// website, situation or applicant.
	p, sub := sampleProcessor(t)
	p.Handle(auditMsg(t, billingRequest("create", "billingarrangementapplications", "acme-apply",
		map[string]any{"username": "alice@example.com", "uid": "u1"},
		map[string]any{
			"metadata": map[string]any{"name": "acme-apply", "namespace": "organization-acme"},
			"spec": map[string]any{
				"billingAccountRef": map[string]any{"name": "acme"},
				"paymentOption":     "Invoice",
				"organization":      map[string]any{"legalName": "Acme Corp", "type": "Company", "website": "https://acme.example"},
				"situation":         "Our finance team pays by wire.",
				"authorized":        true,
				"applicant":         map[string]any{"name": "Alice", "email": "alice@example.com"},
			},
		})))

	c := callFor(t, sub, "Invoice Terms Applied")
	want := map[string]any{"name": "acme-apply", "namespace": "organization-acme", "paymentOption": "Invoice", "changeSource": "human"}
	if c.UserID != "u1" || c.Context["groupId"] != "acme" || !maps.Equal(c.Properties, want) {
		t.Fatalf("call = %+v, want properties %v", c, want)
	}
}

func TestSampleInvoiceTermsDecidedByStaff(t *testing.T) {
	// Staff decide in the organization's control plane. The call is about
	// the organization and never names the staff member, and the decline's
	// message and internal notes stay in the platform.
	for _, tc := range []struct {
		resource, event string
		object          map[string]any
		want            map[string]any
	}{
		{
			"billingarrangements", "Invoice Terms Approved",
			map[string]any{"spec": map[string]any{
				"billingAccountRef": map[string]any{"name": "acme"},
				"type":              "Invoice",
				"applicationRef":    map[string]any{"name": "acme-apply"},
				"invoice":           map[string]any{"netDays": 30, "creditLimit": "10000"},
				"reason":            "Known customer.",
			}},
			map[string]any{"name": "r1", "namespace": "organization-acme", "type": "Invoice", "application": "acme-apply"},
		},
		{
			"billingarrangements", "Invoice Terms Approved",
			map[string]any{"spec": map[string]any{"billingAccountRef": map[string]any{"name": "acme"}, "type": "Invoice"}},
			map[string]any{"name": "r1", "namespace": "organization-acme", "type": "Invoice", "application": ""},
		},
		{
			"billingarrangementdeclines", "Invoice Terms Declined",
			map[string]any{"spec": map[string]any{
				"applicationRef": map[string]any{"name": "acme-apply"},
				"message":        "Add a card to continue.",
				"internalNotes":  "No registration number.",
			}},
			map[string]any{"name": "r1", "namespace": "organization-acme", "application": "acme-apply"},
		},
	} {
		t.Run(tc.event, func(t *testing.T) {
			p, sub := sampleProcessor(t)
			p.Handle(auditMsg(t, billingRequest("create", tc.resource, "r1", staff, tc.object)))

			c := callFor(t, sub, tc.event)
			if c.UserID != "" || c.AnonymousID != "acme" || c.Context["groupId"] != "acme" || !maps.Equal(c.Properties, tc.want) {
				t.Fatalf("call = %+v, want properties %v", c, tc.want)
			}
		})
	}
}

func TestSampleInvoiceTermsByPlatformAreSkipped(t *testing.T) {
	for _, resource := range []string{"billingarrangements", "billingarrangementdeclines"} {
		p, sub := sampleProcessor(t)
		p.Handle(auditMsg(t, billingRequest("create", resource, "r1",
			map[string]any{"username": "system:serviceaccount:billing-system:billing-controller-manager", "uid": "billing-sa"},
			map[string]any{"spec": map[string]any{"applicationRef": map[string]any{"name": "acme-apply"}}})))
		if len(sub.calls) != 0 {
			t.Fatalf("%s: calls = %+v, want none for a platform actor", resource, sub.calls)
		}
	}
}

func TestSampleBillingAccountCreatedByPerson(t *testing.T) {
	p, sub := sampleProcessor(t)
	p.Handle(auditMsg(t, billingRequest("create", "billingaccounts", "acme-eu",
		map[string]any{"username": "alice@example.com", "uid": "u1"},
		map[string]any{"metadata": map[string]any{"name": "acme-eu"}, "spec": map[string]any{"currencyCode": "EUR"}})))

	c := callFor(t, sub, "Billing Account Created")
	want := map[string]any{"name": "acme-eu", "namespace": "organization-acme", "autoCreated": false, "changeSource": "human"}
	if c.UserID != "u1" || c.Context["groupId"] != "acme" || !maps.Equal(c.Properties, want) {
		t.Fatalf("call = %+v, want properties %v", c, want)
	}
}

func TestSampleBillingAccountCreatedByBilling(t *testing.T) {
	// Billing creates the organization's account itself, outside any
	// organization scope. It still counts, and the namespace gives the
	// organization.
	p, sub := sampleProcessor(t)
	ev := billingRequest("create", "billingaccounts", "globex",
		map[string]any{"username": "system:serviceaccount:billing-system:billing-controller-manager", "uid": "billing-sa"},
		map[string]any{"metadata": map[string]any{
			"name":        "globex",
			"annotations": map[string]any{"billing.miloapis.com/auto-created": "true"},
		}})
	ev["objectRef"].(map[string]any)["namespace"] = "organization-globex"
	ev["annotations"] = nil
	p.Handle(auditMsg(t, ev))

	c := callFor(t, sub, "Billing Account Created")
	if c.Context["groupId"] != "globex" || c.Properties["autoCreated"] != true || c.Properties["changeSource"] != "system" {
		t.Fatalf("call = %+v", c)
	}
}

func TestSampleBillingAccountDeleted(t *testing.T) {
	p, sub := sampleProcessor(t)
	p.Handle(auditMsg(t, billingRequest("delete", "billingaccounts", "acme-eu",
		map[string]any{"username": "system:serviceaccount:kube-system:generic-garbage-collector", "uid": "gc"},
		map[string]any{"kind": "Status", "status": "Success"})))

	c := callFor(t, sub, "Billing Account Deleted")
	if c.Context["groupId"] != "acme" || c.Properties["name"] != "acme-eu" || c.Properties["changeSource"] != "system" {
		t.Fatalf("call = %+v", c)
	}
}

// billingAccountPatch is user's merge patch of acme's billing account, with
// spec as the patch's spec. The account already has a default card and holds
// contact details that must not leave the platform.
func billingAccountPatch(user, spec map[string]any) map[string]any {
	ev := billingRequest("patch", "billingaccounts", "acme", user, map[string]any{
		"metadata": map[string]any{"name": "acme"},
		"spec": map[string]any{
			"defaultPaymentMethodRef": map[string]any{"name": "pm1"},
			"contactInfo":             map[string]any{"email": "alice@example.com", "name": "Alice"},
		},
	})
	ev["requestObject"] = map[string]any{"spec": spec}
	return ev
}

func TestSampleDefaultPaymentMethodSaved(t *testing.T) {
	p, sub := sampleProcessor(t)
	p.Handle(auditMsg(t, billingAccountPatch(
		map[string]any{"username": "alice@example.com", "uid": "u1"},
		map[string]any{"defaultPaymentMethodRef": map[string]any{"name": "pm1"}})))

	c := callFor(t, sub, "Default Payment Method Saved")
	if c.UserID != "u1" || c.AnonymousID != "" || c.Context["groupId"] != "acme" || len(c.Properties) != 0 {
		t.Fatalf("call = %+v, want u1 in acme and no properties", c)
	}
}

func TestSampleDefaultPaymentMethodNotSaved(t *testing.T) {
	alice := map[string]any{"username": "alice@example.com", "uid": "u1"}
	card := map[string]any{"defaultPaymentMethodRef": map[string]any{"name": "pm1"}}
	for name, ev := range map[string]map[string]any{
		// Billing refuses this change from the staff role, so the failed
		// request is what keeps staff out. Nothing in the event marks them.
		"staff set the card, billing refuses": func() map[string]any {
			ev := billingAccountPatch(staff, card)
			ev["responseStatus"] = map[string]any{"code": 422}
			return ev
		}(),
		"staff edit the contact":     billingAccountPatch(staff, map[string]any{"contactInfo": map[string]any{"name": "Al"}}),
		"default card cleared":       billingAccountPatch(alice, map[string]any{"defaultPaymentMethodRef": nil}),
		"billing's controller":       billingAccountPatch(map[string]any{"username": "system:serviceaccount:billing-system:billing-controller-manager", "uid": "billing-sa"}, card),
		"customer's service account": billingAccountPatch(map[string]any{"username": "ci-p8emii@project-zdhcz.iam.datumapis.com", "uid": "sa-1"}, card),
		"patch billing refused": func() map[string]any {
			ev := billingAccountPatch(alice, card)
			ev["responseStatus"] = map[string]any{"code": 422}
			return ev
		}(),
		"update carrying the whole account": func() map[string]any {
			ev := billingAccountPatch(alice, card)
			ev["verb"] = "update"
			return ev
		}(),
		"JSON Patch body": func() map[string]any {
			ev := billingAccountPatch(alice, nil)
			ev["requestObject"] = []any{map[string]any{"op": "replace", "path": "/spec/contactInfo/name", "value": "Al"}}
			return ev
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			p, sub := sampleProcessor(t)
			p.Settings.ServiceAccountEmailSuffix = "iam.datumapis.com"
			before := ruleErrors(t, "default-payment-method-saved")
			p.Handle(auditMsg(t, ev))

			if got := events(sub); slices.Contains(got, "Default Payment Method Saved") {
				t.Fatalf("events = %v, want no Default Payment Method Saved", got)
			}
			if after := ruleErrors(t, "default-payment-method-saved"); after != before {
				t.Fatalf("rule errors went from %v to %v", before, after)
			}
		})
	}
}

// invitationPatch is the console's merge patch of an invitation's state, made
// by user in their own user scope. conditions is the invitation's status.
func invitationPatch(user map[string]any, state string, conditions []any) map[string]any {
	return map[string]any{
		"verb":          "patch",
		"user":          user,
		"userAgent":     "Mozilla/5.0",
		"objectRef":     map[string]any{"apiGroup": "iam.miloapis.com", "resource": "userinvitations", "namespace": "organization-globex", "name": "inv-1"},
		"requestObject": map[string]any{"spec": map[string]any{"state": state}},
		"responseObject": map[string]any{
			"metadata": map[string]any{"name": "inv-1", "namespace": "organization-globex"},
			"spec": map[string]any{
				"organizationRef": map[string]any{"name": "globex"},
				"email":           "bob@example.com",
				"state":           state,
				"roles":           []any{map[string]any{"name": "editor", "namespace": "milo-system"}},
			},
			"status": map[string]any{"conditions": conditions},
		},
		"annotations": map[string]any{
			"platform.miloapis.com/scope.type": "User",
			"platform.miloapis.com/scope.name": "u2",
		},
	}
}

var (
	invitee           = map[string]any{"username": "bob@example.com", "uid": "u2"}
	invitationPending = []any{map[string]any{"type": "Ready", "status": "False", "reason": "Pending"}}
)

func TestSampleInvitationAnswered(t *testing.T) {
	for state, event := range map[string]string{"Accepted": "Invitation Accepted", "Declined": "Invitation Declined"} {
		t.Run(event, func(t *testing.T) {
			p, sub := sampleProcessor(t)
			p.Handle(auditMsg(t, invitationPatch(invitee, state, invitationPending)))

			c := callFor(t, sub, event)
			want := map[string]any{"name": "inv-1", "namespace": "organization-globex"}
			if c.UserID != "u2" || c.Context["groupId"] != "globex" || !maps.Equal(c.Properties, want) {
				t.Fatalf("call = %+v, want properties %v", c, want)
			}
		})
	}
}

func TestSampleInvitationNotAnswered(t *testing.T) {
	declined := []any{map[string]any{"type": "Ready", "status": "False", "reason": "Declined"}}
	milo := map[string]any{"username": "system:serviceaccount:milo-system:milo-controller-manager", "uid": "milo-sa"}
	for name, ev := range map[string]map[string]any{
		// A write that leaves the invitation pending.
		"still pending": invitationPatch(invitee, "Pending", invitationPending),
		// Milo adding its finalizer to an accepted invitation.
		"Milo's write": invitationPatch(milo, "Accepted", invitationPending),
		// A later write to an invitation Milo already recorded as declined.
		"already declined": invitationPatch(invitee, "Declined", declined),
	} {
		t.Run(name, func(t *testing.T) {
			p, sub := sampleProcessor(t)
			p.Handle(auditMsg(t, ev))
			for _, e := range events(sub) {
				if e == "Invitation Accepted" || e == "Invitation Declined" {
					t.Fatalf("events = %v, want no answer", events(sub))
				}
			}
		})
	}
}

func TestSampleCLIPluginUsedIsLimited(t *testing.T) {
	// A person's requests through a datumctl plugin send CLI Plugin Used and
	// Active once a day, and not datumctl Used.
	p, sub := sampleProcessor(t)
	for _, id := range []string{"a1", "a2"} {
		p.Handle(auditMsg(t, map[string]any{
			"auditID":   id,
			"verb":      "list",
			"objectRef": nil,
			"userAgent": "datumctl-milo-billing/v0.3.0 (darwin/arm64)",
		}))
	}

	if got := events(sub); !slices.Equal(got, []string{"Active", "CLI Plugin Used"}) {
		t.Fatalf("events = %v, want Active and CLI Plugin Used once each", got)
	}
	if c := callFor(t, sub, "CLI Plugin Used"); c.UserID != "u1" || c.Properties["plugin"] != "milo-billing" {
		t.Fatalf("call = %+v, want plugin milo-billing for u1", c)
	}
}

func TestSampleCLIPluginByMachineAccount(t *testing.T) {
	p, sub := sampleProcessor(t)
	p.Settings.ServiceAccountEmailSuffix = "iam.datumapis.com"
	p.Handle(auditMsg(t, map[string]any{
		"verb":      "list",
		"objectRef": nil,
		"user":      map[string]any{"username": "ci-p8emii@project-zdhcz.iam.datumapis.com", "uid": "sa-1"},
		"userAgent": "datumctl-dns/v0.1.0 (linux/amd64)",
	}))
	if got := events(sub); len(got) != 0 {
		t.Fatalf("events = %v, want none for a machine account", got)
	}
}

// policyBinding is a PolicyBinding granting role on an organization.
var policyBinding = map[string]any{
	"metadata": map[string]any{"name": "pb-1", "namespace": "organization-acme"},
	"spec": map[string]any{
		"roleRef":  map[string]any{"name": "resourcemanager.miloapis.com-organizationadmin", "namespace": "milo-system"},
		"subjects": []any{map[string]any{"kind": "User", "name": "bob@example.com", "uid": "u2"}},
		"resourceSelector": map[string]any{"resourceRef": map[string]any{
			"apiGroup": "resourcemanager.miloapis.com", "kind": "Organization", "name": "acme", "uid": "org-uid",
		}},
	},
}

func roleRequest(verb string, user, object map[string]any) map[string]any {
	return map[string]any{
		"verb":           verb,
		"user":           user,
		"userAgent":      "Mozilla/5.0",
		"objectRef":      map[string]any{"apiGroup": "iam.miloapis.com", "resource": "policybindings", "namespace": "organization-acme", "name": "pb-1"},
		"responseObject": object,
	}
}

func TestSampleRoleGrantedAndRemoved(t *testing.T) {
	// The subjects, which name people, are not sent.
	for _, tc := range []struct {
		verb, event string
		object      map[string]any
		want        map[string]any
	}{
		{"create", "Role Granted", policyBinding, map[string]any{
			"name": "pb-1", "namespace": "organization-acme", "project": "", "changeSource": "human",
			"role": "resourcemanager.miloapis.com-organizationadmin", "resourceKind": "Organization",
		}},
		{"create", "Role Granted", map[string]any{"spec": map[string]any{
			"roleRef":          map[string]any{"name": "viewer"},
			"resourceSelector": map[string]any{"resourceKind": map[string]any{"apiGroup": "networking.datumapis.com", "kind": "Domain"}},
		}}, map[string]any{
			"name": "pb-1", "namespace": "organization-acme", "project": "", "changeSource": "human",
			"role": "viewer", "resourceKind": "Domain",
		}},
		{"delete", "Role Removed", policyBinding, map[string]any{
			"name": "pb-1", "namespace": "organization-acme", "project": "", "changeSource": "human",
			"role": "resourcemanager.miloapis.com-organizationadmin", "resourceKind": "Organization",
		}},
		// A delete answered with a Status still pairs by name.
		{"delete", "Role Removed", map[string]any{"kind": "Status", "status": "Success"}, map[string]any{
			"name": "pb-1", "namespace": "organization-acme", "project": "", "changeSource": "human",
			"role": "", "resourceKind": "",
		}},
	} {
		t.Run(tc.event, func(t *testing.T) {
			p, sub := sampleProcessor(t)
			p.Handle(auditMsg(t, roleRequest(tc.verb, map[string]any{"username": "alice@example.com", "uid": "u1"}, tc.object)))

			c := callFor(t, sub, tc.event)
			if c.UserID != "u1" || c.Context["groupId"] != "acme" || !maps.Equal(c.Properties, tc.want) {
				t.Fatalf("call = %+v, want properties %v", c, tc.want)
			}
		})
	}
}

func TestSampleRolesByPlatformAreSkipped(t *testing.T) {
	// Milo binds an organization's owner and an accepted invitation's roles
	// itself, and the garbage collector removes bindings with their parent.
	for _, verb := range []string{"create", "delete"} {
		p, sub := sampleProcessor(t)
		p.Handle(auditMsg(t, roleRequest(verb,
			map[string]any{"username": "system:serviceaccount:milo-system:milo-controller-manager", "uid": "milo-sa"}, policyBinding)))
		if got := events(sub); slices.Contains(got, "Role Granted") || slices.Contains(got, "Role Removed") {
			t.Fatalf("%s: events = %v, want none for a platform actor", verb, got)
		}
	}
}
