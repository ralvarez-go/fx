package memory_test

import (
	"testing"

	"go.ralva.dev/fx"
	"go.ralva.dev/fx/fxtest"
	"go.ralva.dev/fx/memory"
)

func TestStoreConformance(t *testing.T) {
	fxtest.RunStoreConformance(t, func(_ *testing.T) fx.Store {
		return memory.New()
	})
}
