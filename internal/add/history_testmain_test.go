package add

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("RDT_TEST_HISTORY_CRASH") != "" {
		os.Exit(m.Run())
	}
	state, err := os.MkdirTemp("", "rdt-test-state-")
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("XDG_STATE_HOME", state); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(state)
	os.Exit(code)
}
