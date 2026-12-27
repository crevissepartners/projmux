package app

import (
	"reflect"
	"testing"
)

// An owner keeps a processAsleep for as long as its Agent sleeps, after a
// clean stop or a forced one. Nothing in it may reach the retired Handle.
func TestProcessAsleepCannotReachTheRetiredHandle(t *testing.T) {
	handle := reflect.TypeFor[processIdleHandle]()
	asleep := reflect.TypeFor[processAsleep]()
	for i := range asleep.NumField() {
		switch field := asleep.Field(i); field.Type {
		case handle, reflect.TypeFor[*processIdleWatch](), reflect.TypeFor[*processOwnedWait](), reflect.TypeFor[processOwnedWait](), reflect.TypeFor[*processAgentCreateResult]():
			t.Errorf("processAsleep.%s keeps the retired generation: %s", field.Name, field.Type)
		}
	}
}
