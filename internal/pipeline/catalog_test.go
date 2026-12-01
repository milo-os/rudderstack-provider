package pipeline

import (
	"strings"
	"testing"

	analyticsv1alpha1 "go.miloapis.net/rudderstack-provider/api/v1alpha1"
)

// personOnlyByDesign are track rules that describe a person without saying
// who acted. Signing up is made by the sign-up flow's system account, so
// changeSource would read "system", but the event is about the new user,
// whose ID the rule sends as userId.
var personOnlyByDesign = map[string]bool{
	"user-signed-up": true,
}

// TestTrackRulesSayWhoActed keeps the Loops transformation's assumption true:
// it passes a track event with a person's userId and no changeSource as
// caused by a person. So every track rule sent under a userId must either set
// changeSource, or match only requests a person made.
func TestTrackRulesSayWhoActed(t *testing.T) {
	for _, rule := range catalogRules(t) {
		spec := rule.Spec
		if spec.Call != "" && spec.Call != analyticsv1alpha1.CallTrack {
			continue // identify and group calls are not judged by changeSource
		}
		if spec.AnonymousID != "" {
			continue // no person: the transformation drops calls without a userId
		}
		if hasProperty(spec.Properties, "changeSource") || personOnlyByDesign[rule.Name] || onlyPeople(spec.Match.Conditions) {
			continue
		}
		t.Errorf("rule %s sends %q under a userId without saying who acted: "+
			"add a changeSource property, or gate every condition on actor.kind == \"user\"", rule.Name, spec.Event)
	}
}

func hasProperty(props []analyticsv1alpha1.Property, name string) bool {
	for _, p := range props {
		if p.Name == name {
			return true
		}
	}
	return false
}

// onlyPeople reports whether the conditions match only requests a person
// made. Conditions are ORed, so each one must require actor.kind == "user",
// and none may offer an alternative to it with ||.
func onlyPeople(conds []analyticsv1alpha1.Condition) bool {
	if len(conds) == 0 {
		return false
	}
	for _, c := range conds {
		if !strings.Contains(c.Expression, `actor.kind == "user"`) || strings.Contains(c.Expression, "||") {
			return false
		}
	}
	return true
}

func TestOnlyPeople(t *testing.T) {
	cond := func(exprs ...string) []analyticsv1alpha1.Condition {
		cs := make([]analyticsv1alpha1.Condition, 0, len(exprs))
		for _, e := range exprs {
			cs = append(cs, analyticsv1alpha1.Condition{Name: "c", Expression: e})
		}
		return cs
	}
	for name, tc := range map[string]struct {
		conds []analyticsv1alpha1.Condition
		want  bool
	}{
		"no conditions":                   {nil, false},
		"a person":                        {cond(`actor.kind == "user"`), true},
		"a person and a user agent":       {cond(`userAgent.startsWith("datumctl/") && actor.kind == "user"`), true},
		"a person or anyone":              {cond(`actor.kind == "user" || verb == "create"`), false},
		"a second condition without it":   {cond(`actor.kind == "user"`, `verb == "create"`), false},
		"only something other than actor": {cond(`verb == "create"`), false},
	} {
		if got := onlyPeople(tc.conds); got != tc.want {
			t.Errorf("%s: onlyPeople() = %v, want %v", name, got, tc.want)
		}
	}
}
