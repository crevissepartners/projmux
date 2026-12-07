package projmux_test

import (
	"strings"
	"testing"

	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/pkg/projmux"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// The public judgement is the Registry rule, not a copy: every boundary of the
// four conditions reads the same as metadata.ProcessIdentity.Valid, and the
// expected answers are pinned so that a change of the rule is seen here.
func TestProcessIdentityValidEqualsInternal(t *testing.T) {
	for _, tc := range []struct {
		name  string
		id    core.ProcessIdentity
		valid bool
	}{
		{name: "typical", id: core.ProcessIdentity{PID: 42, OwnerUID: 1000, Start: "linux:boot-1:12345"}, valid: true},
		{name: "owner uid is not judged", id: core.ProcessIdentity{PID: 1, Start: "x"}, valid: true},
		{name: "pid zero", id: core.ProcessIdentity{PID: 0, Start: "x"}},
		{name: "pid negative", id: core.ProcessIdentity{PID: -1, Start: "x"}},
		{name: "start empty", id: core.ProcessIdentity{PID: 1}},
		{name: "start 160 bytes", id: core.ProcessIdentity{PID: 1, Start: strings.Repeat("s", 160)}, valid: true},
		{name: "start 161 bytes", id: core.ProcessIdentity{PID: 1, Start: strings.Repeat("s", 161)}},
		{name: "start 160 bytes of multibyte text", id: core.ProcessIdentity{PID: 1, Start: strings.Repeat("é", 80)}, valid: true},
		{name: "start 162 bytes of multibyte text", id: core.ProcessIdentity{PID: 1, Start: strings.Repeat("é", 81)}},
		{name: "start carriage return", id: core.ProcessIdentity{PID: 1, Start: "a\rb"}},
		{name: "start line feed", id: core.ProcessIdentity{PID: 1, Start: "a\nb"}},
		{name: "start nul", id: core.ProcessIdentity{PID: 1, Start: "a\x00b"}},
		{name: "start tab and space are allowed", id: core.ProcessIdentity{PID: 1, Start: "a b\tc"}, valid: true},
		{name: "zero value", id: core.ProcessIdentity{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := metadata.ProcessIdentity(tc.id).Valid()
			got := projmux.ProcessIdentityValid(tc.id)
			if got != want || got != tc.valid {
				t.Fatalf("ProcessIdentityValid(%+v) = %v, internal Valid = %v, want %v", tc.id, got, want, tc.valid)
			}
		})
	}
}
