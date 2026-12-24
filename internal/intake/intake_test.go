package intake_test

import (
	"testing"

	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
)

func TestMemoryStoreContract(t *testing.T) {
	intaketest.Run(t, func(*testing.T) intake.Store { return intake.NewMemory() })
}
