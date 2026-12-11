package processhost_test

import (
	"encoding/json"
	"testing"

	"github.com/crevissepartners/projmux/internal/integrations/processhost"
)

func TestTurnOriginHostLiteral(t *testing.T) {
	if got, want := string(processhost.TurnOriginHost), "host"; got != want {
		t.Errorf("TurnOriginHost = %q, want %q", got, want)
	}
}

func TestErrResumeRefusedLiteral(t *testing.T) {
	if got, want := processhost.ErrResumeRefused.Error(), "recorded provider session resume refused"; got != want {
		t.Errorf("ErrResumeRefused.Error() = %q, want %q", got, want)
	}
}

func TestUserTurnDeliveryWriteAttemptedJSON(t *testing.T) {
	encode := func(t *testing.T, attempted bool) map[string]json.RawMessage {
		t.Helper()
		data, err := json.Marshal(processhost.UserTurnDelivery{WriteAttempted: attempted})
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		return fields
	}

	t.Run("true", func(t *testing.T) {
		fields := encode(t, true)
		if got := string(fields["WriteAttempted"]); got != "true" {
			t.Errorf("JSON field WriteAttempted = %q, want literal true", got)
		}
	})
	t.Run("false-omitted", func(t *testing.T) {
		fields := encode(t, false)
		if got, present := fields["WriteAttempted"]; present {
			t.Errorf("JSON field WriteAttempted = %s, want field omitted", got)
		}
	})
}
